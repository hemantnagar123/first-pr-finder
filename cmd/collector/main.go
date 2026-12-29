// Command collector keeps the issues of every active project on GitHub up to
// date. Once a day it finds the projects. Each run checks as many of them as it can
// in two hours, starting with the ones that waited longest, and the next run carries
// on from there.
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
	"github.com/jackc/pgx/v5/pgxpool"
)

// The rule for which projects we follow, in every language. A language that is
// new to the site is tested before it goes into the menu in web/index.html.
const (
	minStars     = 50
	maxDaysQuiet = 30 // days since the last push
)

const (
	// maxRun keeps four runs a day within the free plan of our database, which
	// is on for about 400 hours a month.
	maxRun = 2 * time.Hour

	// Finding all projects takes about 12 minutes, so not every run does it.
	searchEvery = 20 * time.Hour

	reposPerTurn = 50

	// After this many projects fail one after another, something is wrong with
	// more than the projects.
	maxFailures = 5
)

// The model that reads what the word rules do not understand. Its instructions
// were tested with this one.
const modelName = "gemma4:e4b"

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

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	// Without an address, only the word rules read the comments.
	var model *claim.Model
	if url := config.Optional("OLLAMA_URL"); url != "" {
		model = &claim.Model{URL: url, Name: modelName}
	}
	c := &collector{db: pool, gh: github.New(token), model: model}
	return c.collect(ctx)
}

type collector struct {
	db    db.DB
	gh    *github.Client
	model *claim.Model // nil if there is none
}

func (c *collector) collect(ctx context.Context) error {
	started := now()
	work, cancel := context.WithTimeout(ctx, maxRun)
	defer cancel()

	// If the search fails, the projects from the last one still get their turn.
	workErr := errors.Join(c.findRepos(work, started), c.checkRepos(work, started))
	if errors.Is(work.Err(), context.DeadlineExceeded) {
		fmt.Println("time is up, the next run carries on from here")
		workErr = nil
	}

	// Some answers change only because time passes, such as an old claim that
	// runs out. If the work stopped halfway, the site shows what it saved, so
	// this must run too.
	changed, err := db.SaveHistory(ctx, c.db, nil)
	if err != nil {
		return errors.Join(workErr, fmt.Errorf("save history: %w", err))
	}
	fmt.Printf("history: %d more answers are new or changed\n", changed)
	return workErr
}

// findRepos saves every project that passes our rule, about once a day.
func (c *collector) findRepos(ctx context.Context, started time.Time) error {
	last, err := db.LastSearch(ctx, c.db)
	if err != nil {
		return fmt.Errorf("look up the last search: %w", err)
	}
	if last != nil && started.Sub(*last) < searchEvery {
		return nil
	}

	since := started.UTC().AddDate(0, 0, -maxDaysQuiet).Format(time.DateOnly)
	repos, err := c.gh.FindRepos(ctx, "good-first-issues:>0 archived:false pushed:>="+since, minStars)
	if err != nil {
		return err
	}
	if err := db.SaveFound(ctx, c.db, repos, started); err != nil {
		return fmt.Errorf("save projects: %w", err)
	}
	fmt.Printf("search: found %d projects\n", len(repos))
	return nil
}

// checkRepos gives projects their turn until every one had it, or until ctx ends.
func (c *collector) checkRepos(ctx context.Context, started time.Time) error {
	done, failures := 0, 0
	for {
		repos, err := db.NextRepos(ctx, c.db, started, reposPerTurn)
		if err != nil {
			return fmt.Errorf("get the next projects: %w", err)
		}
		if len(repos) == 0 {
			return nil
		}

		if err := c.checkTogether(ctx, repos); err != nil {
			if ctx.Err() != nil {
				return err
			}
			// Try them one by one, so that one odd project does not hold up the
			// others.
			fmt.Printf("%v\ntrying these %d projects one by one\n", err, len(repos))
			for _, repo := range repos {
				err := c.checkTogether(ctx, []db.QueuedRepo{repo})
				if err == nil {
					failures = 0
					continue
				}
				if ctx.Err() != nil {
					return err
				}
				if failures++; failures == maxFailures {
					return fmt.Errorf("%d projects failed one after another: %w", failures, err)
				}
				fmt.Printf("skipped %s: %v\n", repo.FullName, err)
				if err := db.SkipTurn(ctx, c.db, repo.ID, now()); err != nil {
					return fmt.Errorf("skip %s: %w", repo.FullName, err)
				}
			}
		}
		done += len(repos)
		fmt.Printf("%s: %d projects had their turn\n", time.Since(started).Round(time.Second), done)
	}
}

// checkTogether brings a few projects up to date, from their issues to our
// answers. It saves as it goes, so if it stops, the next try carries on.
func (c *collector) checkTogether(ctx context.Context, repos []db.QueuedRepo) error {
	looked := now()
	var ids []int64
	var githubIDs []string
	for _, repo := range repos {
		ids = append(ids, repo.ID)
		githubIDs = append(githubIDs, repo.GitHubID)
	}

	for batch := range slices.Chunk(githubIDs, github.ReposPerIssueCall) {
		issues, err := c.gh.RepoIssues(ctx, batch)
		if err != nil {
			return err
		}
		if err := db.SaveIssues(ctx, c.db, issues, looked); err != nil {
			return err
		}
	}
	if err := c.recheck(ctx, ids, looked); err != nil {
		return err
	}
	if err := c.findPulls(ctx, ids); err != nil {
		return err
	}
	if err := c.readComments(ctx, ids); err != nil {
		return err
	}
	if _, err := db.SaveHistory(ctx, c.db, ids); err != nil {
		return fmt.Errorf("save history: %w", err)
	}
	if err := db.EndTurn(ctx, c.db, ids, looked); err != nil {
		return fmt.Errorf("end the turn: %w", err)
	}
	return nil
}

// recheck asks GitHub about saved open issues that did not come with their
// project. That does not mean they are closed: some only lost their label.
func (c *collector) recheck(ctx context.Context, repoIDs []int64, looked time.Time) error {
	ids, err := db.UncheckedOpenIssues(ctx, c.db, repoIDs, looked)
	if err != nil {
		return fmt.Errorf("find issues to recheck: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	found, missing, err := c.gh.IssuesByID(ctx, ids)
	if err != nil {
		return err
	}
	if err := db.SaveIssues(ctx, c.db, found, looked); err != nil {
		return err
	}
	if err := db.MarkGone(ctx, c.db, missing, looked); err != nil {
		return fmt.Errorf("mark missing issues: %w", err)
	}
	return nil
}

// now cuts the time to what Postgres can keep, so that a saved time and this one
// compare as equal.
func now() time.Time { return time.Now().Truncate(time.Microsecond) }

// findPulls looks for pull requests that say they solve an issue but that GitHub
// did not link to it, or that were merged while the issue stayed open.
func (c *collector) findPulls(ctx context.Context, repoIDs []int64) error {
	issues, err := db.UnlinkedIssues(ctx, c.db, repoIDs)
	if err != nil {
		return fmt.Errorf("find issues without a pull request: %w", err)
	}

	for batch := range slices.Chunk(issues, github.IssuesPerPullSearch) {
		var refs []github.IssueRef
		for _, issue := range batch {
			refs = append(refs, issue.Ref())
		}
		pulls, err := c.gh.PromisedPulls(ctx, refs)
		if err != nil {
			return err
		}
		if err := db.SavePromisedPulls(ctx, c.db, batch, pulls); err != nil {
			return fmt.Errorf("save pull requests: %w", err)
		}
	}
	return nil
}

// readComments saves as it goes, so if it stops, the next run carries on.
func (c *collector) readComments(ctx context.Context, repoIDs []int64) error {
	reader := claim.Reader(c.model)
	unread, err := db.UnreadIssues(ctx, c.db, repoIDs, reader)
	if err != nil {
		return fmt.Errorf("find issues to read: %w", err)
	}

	for batch := range slices.Chunk(unread, github.IssuesPerCommentCall) {
		var ids []string
		for _, issue := range batch {
			ids = append(ids, issue.GitHubID)
		}
		comments, err := c.gh.Comments(ctx, ids)
		if err != nil {
			return err
		}
		answers, err := c.askModel(ctx, comments)
		if err != nil {
			return err
		}

		var read []db.UnreadIssue
		var claims []claim.Claims
		for _, issue := range batch {
			// If it is not there, it was deleted a moment ago, and the next
			// recheck will notice.
			if thread, found := comments[issue.GitHubID]; found {
				read = append(read, issue)
				claims = append(claims, claim.Replay(thread, answers))
			}
		}
		if err := db.SaveClaims(ctx, c.db, read, claims, reader); err != nil {
			return fmt.Errorf("save claims: %w", err)
		}
	}
	return nil
}

// askModel returns the model's labels by comment ID, for the comments that need
// it. It saves each answer at once, so if it stops, the next run carries on.
func (c *collector) askModel(ctx context.Context, threads map[string][]github.Comment) (map[string]string, error) {
	if c.model == nil {
		return nil, nil
	}
	now := time.Now()
	var need []github.Comment
	hashes := map[string]string{}
	for _, thread := range threads {
		for _, comment := range thread {
			if claim.NeedsModel(comment, now) {
				need = append(need, comment)
				hashes[comment.ID] = c.model.Hash(comment.Body, github.OnTeam(comment.AuthorAssociation))
			}
		}
	}
	answers, err := db.Answers(ctx, c.db, hashes)
	if err != nil {
		return nil, fmt.Errorf("get saved answers: %w", err)
	}

	for _, comment := range need {
		if _, saved := answers[comment.ID]; saved {
			continue
		}
		label, err := c.readOne(ctx, comment)
		if errors.Is(err, claim.ErrUnreadable) {
			// One odd answer must not stop everything, so the word rules decide.
			fmt.Printf("comment %s: %v\n", comment.ID, err)
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := db.SaveAnswer(ctx, c.db, comment.ID, label, hashes[comment.ID]); err != nil {
			return nil, fmt.Errorf("save answer for %s: %w", comment.ID, err)
		}
		answers[comment.ID] = label
	}
	return answers, nil
}

// readOne allows five minutes, because the first question also loads the model.
func (c *collector) readOne(ctx context.Context, comment github.Comment) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return c.model.Read(ctx, comment.Body, github.OnTeam(comment.AuthorAssociation))
}
