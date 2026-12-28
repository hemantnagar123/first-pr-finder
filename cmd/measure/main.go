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
	err = measure(work, pool, github.New(token))
	if errors.Is(work.Err(), context.DeadlineExceeded) {
		fmt.Println("time is up, the next run carries on from here")
		return nil
	}
	return err
}

func measure(ctx context.Context, pool *pgxpool.Pool, gh *github.Client) error {
	now := time.Now()
	repos, err := db.ReposToMeasure(ctx, pool, now.Add(-measureEvery))
	if err != nil {
		return fmt.Errorf("find projects to measure: %w", err)
	}

	done := 0
	for batch := range slices.Chunk(repos, github.ReposPerPullCall) {
		if done > 0 {
			time.Sleep(pause)
		}

		var names []string
		for _, repo := range batch {
			names = append(names, repo.FullName)
		}
		pulls, err := gh.PullRequests(ctx, names, now.Add(-minPullAge))
		if err != nil {
			return err
		}
		for i, repo := range batch {
			if err := db.SaveStats(ctx, pool, repo.ID, rating.Measure(pulls[i])); err != nil {
				return fmt.Errorf("save numbers for %s: %w", repo.FullName, err)
			}
		}

		done += len(batch)
		fmt.Printf("measured %d of %d projects\n", done, len(repos))
	}
	if len(repos) == 0 {
		fmt.Println("nothing to measure, all projects are up to date")
	}
	return nil
}
