// Command collector finds active projects on GitHub, saves their open "good
// first issues", rechecks saved issues that the search did not return, looks for
// pull requests that solve them, and reads the comments of issues that changed.
package main

import (
	"context"
	"errors"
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

// The model that reads what the word rules do not understand. Its instructions
// were tested with this one.
const modelName = "gemma4:e4b"

// A new language is tested before visitors can choose it. Once it passes, add
// it to the menu in web/index.html.
var languages = []string{"Go", "Python"}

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

	// Without an address, only the word rules read the comments.
	var model *claim.Model
	if url := config.Optional("OLLAMA_URL"); url != "" {
		model = &claim.Model{URL: url, Name: modelName}
	}
	return collect(ctx, conn, github.New(token), model)
}

func collect(ctx context.Context, conn *pgx.Conn, gh *github.Client, model *claim.Model) error {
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

	// Steps 3 and 4: work out who is working on each issue. The comments do not
	// depend on the pull requests, so one may fail without stopping the other.
	workErr := errors.Join(findPulls(ctx, conn, gh), readComments(ctx, conn, gh, model))

	// Step 5: remember what the site says now. If a step above stopped halfway,
	// the site still shows what it saved, so this must run too.
	changed, err := db.SaveHistory(ctx, conn)
	if err != nil {
		return errors.Join(workErr, fmt.Errorf("save history: %w", err))
	}
	fmt.Printf("history: %d answers are new or changed\n", changed)
	return workErr
}

// findPulls looks for open pull requests that promise to solve an issue but
// that GitHub did not link to it.
func findPulls(ctx context.Context, conn *pgx.Conn, gh *github.Client) error {
	issues, err := db.UnlinkedIssues(ctx, conn)
	if err != nil {
		return fmt.Errorf("find issues without a pull request: %w", err)
	}

	found := 0
	for batch := range slices.Chunk(issues, github.IssuesPerPullSearch) {
		var refs []github.IssueRef
		for _, issue := range batch {
			refs = append(refs, issue.Ref())
		}
		pullsAt, err := gh.PromisedPullsAt(ctx, refs)
		if err != nil {
			return err
		}
		if err := db.SavePromisedPulls(ctx, conn, batch, pullsAt); err != nil {
			return fmt.Errorf("save pull requests: %w", err)
		}
		for _, at := range pullsAt {
			if at != nil {
				found++
			}
		}
	}
	fmt.Printf("pull requests: found %d more for %d issues\n", found, len(issues))
	return nil
}

// readComments saves as it goes, so if it stops, the next run carries on.
func readComments(ctx context.Context, conn *pgx.Conn, gh *github.Client, model *claim.Model) error {
	reader := claim.Reader(model)
	unread, err := db.UnreadIssues(ctx, conn, reader)
	if err != nil {
		return fmt.Errorf("find issues to read: %w", err)
	}

	done, asked := 0, 0
	for batch := range slices.Chunk(unread, github.IssuesPerCommentCall) {
		var ids []string
		for _, issue := range batch {
			ids = append(ids, issue.GitHubID)
		}
		comments, err := gh.Comments(ctx, ids)
		if err != nil {
			return err
		}
		answers, n, err := askModel(ctx, conn, model, comments)
		asked += n
		if err != nil {
			return err
		}
		for _, issue := range batch {
			thread, found := comments[issue.GitHubID]
			if !found {
				continue // deleted a moment ago; the next recheck will notice
			}
			if err := db.SaveClaims(ctx, conn, issue, claim.Replay(thread, answers), reader); err != nil {
				return fmt.Errorf("save claims of %s: %w", issue.GitHubID, err)
			}
			done++
		}
	}
	fmt.Printf("comments: read %d of %d issues, asked the model about %d comments\n", done, len(unread), asked)
	return nil
}

// askModel returns the model's labels by comment ID, for the comments that need
// it, and how many it had to ask for. It saves each answer at once, so if it
// stops, the next run carries on.
func askModel(ctx context.Context, conn *pgx.Conn, model *claim.Model, threads map[string][]github.Comment) (map[string]string, int, error) {
	if model == nil {
		return nil, 0, nil
	}
	now := time.Now()
	var need []github.Comment
	hashes := map[string]string{}
	for _, thread := range threads {
		for _, comment := range thread {
			if claim.NeedsModel(comment, now) {
				need = append(need, comment)
				hashes[comment.ID] = model.Hash(comment.Body, github.OnTeam(comment.AuthorAssociation))
			}
		}
	}
	answers, err := db.Answers(ctx, conn, hashes)
	if err != nil {
		return nil, 0, fmt.Errorf("get saved answers: %w", err)
	}

	asked := 0
	for _, comment := range need {
		if _, saved := answers[comment.ID]; saved {
			continue
		}
		asked++
		label, err := readOne(ctx, model, comment)
		if errors.Is(err, claim.ErrUnreadable) {
			// One odd answer must not stop everything, so the word rules decide.
			fmt.Printf("comment %s: %v\n", comment.ID, err)
			continue
		}
		if err != nil {
			return nil, asked, err
		}
		if err := db.SaveAnswer(ctx, conn, comment.ID, label, hashes[comment.ID]); err != nil {
			return nil, asked, fmt.Errorf("save answer for %s: %w", comment.ID, err)
		}
		answers[comment.ID] = label
	}
	return answers, asked, nil
}

// readOne allows five minutes, because the first question also loads the model.
func readOne(ctx context.Context, model *claim.Model, comment github.Comment) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return model.Read(ctx, comment.Body, github.OnTeam(comment.AuthorAssociation))
}

// projectSearch writes our rule in GitHub's search language.
func projectSearch(language, stars string, now time.Time) string {
	since := now.UTC().AddDate(0, 0, -maxDaysQuiet).Format(time.DateOnly)
	return fmt.Sprintf(
		"language:%s stars:%s pushed:>=%s good-first-issues:>0 archived:false sort:updated-desc",
		language, stars, since)
}
