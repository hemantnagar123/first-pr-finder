// Command collector finds active projects on GitHub, saves their open "good
// first issues", rechecks saved issues that the search did not return, and reads
// the comments of issues that changed.
package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/claim"
	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/jackc/pgx/v5"
)

// The rule for which projects we follow.
const (
	maxDaysQuiet  = 30  // days since the last push
	reposPerGroup = 100 // for each language
)

var languages = []string{"Go"}

// starGroups splits projects by size. Without this, big projects fill the
// list, because they are pushed to all day.
var starGroups = []struct{ name, stars string }{
	{"small", "50..499"},
	{"medium", "500..4999"},
	{"large", ">=5000"},
}

func main() {
	log.SetFlags(0)
	if err := run(context.Background()); err != nil {
		log.Fatal("error: ", err)
	}
}

func run(ctx context.Context) error {
	if err := config.Load(); err != nil {
		return err
	}
	dbURL, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}
	token, err := config.Require("GITHUB_TOKEN")
	if err != nil {
		return err
	}

	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	return collect(ctx, conn, github.New(token))
}

func collect(ctx context.Context, conn *pgx.Conn, gh *github.Client) error {
	// Postgres keeps microseconds. Go's clock can be finer, so cut it down to
	// make the saved time and this one compare as equal.
	started := time.Now().Truncate(time.Microsecond)

	// Step 1: find projects that pass our rule, and save their issues.
	for _, language := range languages {
		for _, group := range starGroups {
			search := projectSearch(language, group.stars, started)
			issues, err := gh.SearchRepoIssues(ctx, search, reposPerGroup)
			if err != nil {
				return err
			}
			if err := db.SaveIssues(ctx, conn, issues, started); err != nil {
				return err
			}
			fmt.Printf("search: saved %d open issues from %s %s projects\n", len(issues), group.name, language)
		}
	}

	// Step 2: missing from the search does not mean closed, so ask GitHub
	// about every open issue that step 1 did not touch.
	ids, err := db.UncheckedOpenIssues(ctx, conn, started)
	if err != nil {
		return fmt.Errorf("find issues to recheck: %w", err)
	}
	found, missing, err := gh.IssuesByID(ctx, ids)
	if err != nil {
		return err
	}
	if err := db.SaveIssues(ctx, conn, found, started); err != nil {
		return err
	}
	if err := db.MarkGone(ctx, conn, missing, started); err != nil {
		return fmt.Errorf("mark missing issues: %w", err)
	}

	closed := 0
	for _, issue := range found {
		if issue.State != "OPEN" {
			closed++
		}
	}
	fmt.Printf("recheck: asked about %d, now closed %d, gone %d\n", len(ids), closed, len(missing))

	// Step 3: work out who is working on each issue.
	return readComments(ctx, conn, gh)
}

// readComments saves as it goes, so if it stops, the next run carries on.
func readComments(ctx context.Context, conn *pgx.Conn, gh *github.Client) error {
	unread, err := db.UnreadIssues(ctx, conn)
	if err != nil {
		return fmt.Errorf("find issues to read: %w", err)
	}

	done := 0
	for batch := range slices.Chunk(unread, github.IssuesPerCommentCall) {
		var ids []string
		for _, issue := range batch {
			ids = append(ids, issue.GitHubID)
		}
		comments, err := gh.Comments(ctx, ids)
		if err != nil {
			return err
		}
		for _, issue := range batch {
			thread, found := comments[issue.GitHubID]
			if !found {
				continue // deleted a moment ago; the next recheck will notice
			}
			if err := db.SaveClaims(ctx, conn, issue, claim.Replay(thread)); err != nil {
				return fmt.Errorf("save claims of %s: %w", issue.GitHubID, err)
			}
			done++
		}
	}
	fmt.Printf("comments: read %d of %d changed issues\n", done, len(unread))
	return nil
}

// projectSearch writes our rule in GitHub's search language.
func projectSearch(language, stars string, now time.Time) string {
	since := now.UTC().AddDate(0, 0, -maxDaysQuiet).Format(time.DateOnly)
	return fmt.Sprintf(
		"language:%s stars:%s pushed:>=%s good-first-issues:>0 archived:false sort:updated-desc",
		language, stars, since)
}
