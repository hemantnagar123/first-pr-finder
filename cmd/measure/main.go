// Command measure works out how each saved project treats pull requests from
// outsiders. It saves as it goes, so if it stops, the next run carries on.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/hemantnagar123/first-pr-finder/internal/rating"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	measureEvery = 7 * 24 * time.Hour      // these numbers change slowly
	minPullAge   = 14 * 24 * time.Hour     // gives projects a fair chance to reply
	pause        = 1500 * time.Millisecond // keeps GitHub from blocking us
	maxRun       = 20 * time.Minute        // see cmd/collector for why

	// A project that fails gets its next turn after a day, so that it does not
	// hold up the others.
	skipFor = 24 * time.Hour

	// After this many projects fail one after another, something is wrong with
	// more than the projects.
	maxFailures = 5
)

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

	work, cancel := context.WithTimeout(ctx, maxRun)
	defer cancel()
	m := measurer{
		pulls: github.New(token).PullRequests,
		save: func(ctx context.Context, id int64, stats rating.Stats) error {
			return db.SaveStats(ctx, pool, id, stats)
		},
		skip: func(ctx context.Context, id int64) error {
			return db.SkipStats(ctx, pool, id, time.Now().Add(skipFor-measureEvery))
		},
		pause: pause,
	}
	now := time.Now()
	repos, err := db.ReposToMeasure(work, pool, now.Add(-measureEvery))
	if err != nil {
		return fmt.Errorf("find projects to measure: %w", err)
	}
	err = m.measure(work, repos, now.Add(-minPullAge))
	if errors.Is(work.Err(), context.DeadlineExceeded) {
		fmt.Println("time is up, the next run carries on from here")
		return nil
	}
	return err
}

// measurer has what measure needs from GitHub and from our database.
type measurer struct {
	pulls func(ctx context.Context, repos []string, day time.Time) ([][]github.PullRequest, error)
	save  func(ctx context.Context, repoID int64, stats rating.Stats) error
	skip  func(ctx context.Context, repoID int64) error
	pause time.Duration
}

// measure looks at the pull requests that were opened up to the given day.
func (m measurer) measure(ctx context.Context, repos []db.RepoName, day time.Time) error {
	done, failures := 0, 0
	for batch := range slices.Chunk(repos, github.ReposPerPullCall) {
		if err := m.together(ctx, batch, day); err != nil {
			if ctx.Err() != nil {
				return err
			}
			// One project can be too much for GitHub, so try them one by one.
			fmt.Printf("%v\ntrying these %d projects one by one\n", err, len(batch))
			for _, repo := range batch {
				err := m.together(ctx, []db.RepoName{repo}, day)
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
				if err := m.skip(ctx, repo.ID); err != nil {
					return fmt.Errorf("skip %s: %w", repo.FullName, err)
				}
			}
		} else {
			failures = 0
		}
		done += len(batch)
		fmt.Printf("%d of %d projects had their turn\n", done, len(repos))
	}
	if len(repos) == 0 {
		fmt.Println("nothing to measure, all projects are up to date")
	}
	return nil
}

// together measures a few projects with one call to GitHub.
func (m measurer) together(ctx context.Context, repos []db.RepoName, day time.Time) error {
	time.Sleep(m.pause)
	var names []string
	for _, repo := range repos {
		names = append(names, repo.FullName)
	}
	pulls, err := m.pulls(ctx, names, day)
	if err != nil {
		return err
	}
	for i, repo := range repos {
		if err := m.save(ctx, repo.ID, rating.Measure(pulls[i])); err != nil {
			return fmt.Errorf("save numbers for %s: %w", repo.FullName, err)
		}
	}
	return nil
}
