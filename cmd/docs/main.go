// Command docs reads the important docs of good projects and saves them in
// sections, so that visitors can ask questions about them later. It reads each
// project once a week and saves as it goes, so if it stops, the next run carries on.
// Then it makes the embeddings that the search by meaning needs.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/cloudflare"
	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/internal/docs"
	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/hemantnagar123/first-pr-finder/internal/search"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// A project needs about 0.46 MB, and our database is free up to 1 GB.
	maxRepos    = 400
	readEvery   = 7 * 24 * time.Hour
	maxRun      = 15 * time.Minute // see cmd/collector for why
	maxFailures = 5                // one after another

	// Cloudflare gives us 10,000 neurons a day, and the answers for visitors need
	// about 2,400. This many letters are about 500 neurons, and four runs fit in a
	// day: 3 letters are about a token, and a million tokens cost 1,075 neurons.
	maxLetters = 1_400_000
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
	// If reading fails, the sections we already have still get their embeddings.
	err = errors.Join(readAll(work, pool, github.New(token)), embed(work, pool))
	if errors.Is(work.Err(), context.DeadlineExceeded) {
		fmt.Println("time is up, the next run carries on from here")
		return nil
	}
	return err
}

func readAll(ctx context.Context, pool *pgxpool.Pool, gh *github.Client) error {
	repos, err := db.ReposWithDocs(ctx, pool, db.Languages, maxRepos)
	if err != nil {
		return fmt.Errorf("find projects: %w", err)
	}
	if len(repos) == 0 {
		// Something is wrong, so do not drop everything we have.
		fmt.Println("no good projects with open issues")
		return nil
	}
	var ids []int64
	for _, repo := range repos {
		ids = append(ids, repo.ID)
	}
	dropped, err := db.DropDocs(ctx, pool, ids)
	if err != nil {
		return fmt.Errorf("drop old docs: %w", err)
	}

	if err := db.DropOldAnswers(ctx, pool); err != nil {
		return fmt.Errorf("drop old answers: %w", err)
	}

	read, changed, failures := 0, 0, 0
	for _, repo := range repos {
		if repo.ReadAt != nil && time.Since(*repo.ReadAt) < readEvery {
			continue
		}
		files, err := readOne(ctx, pool, gh, repo)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			if errors.Is(err, github.ErrGone) || errors.Is(err, github.ErrTooManyFiles) {
				// Only this project has a problem, and it will not go away.
				fmt.Printf("skipped %s: %v\n", repo.FullName, err)
				continue
			}
			if failures++; failures == maxFailures {
				return fmt.Errorf("%d projects failed one after another: %w", failures, err)
			}
			fmt.Printf("skipped %s: %v\n", repo.FullName, err)
			continue
		}
		failures = 0
		read++
		changed += files
	}
	fmt.Printf("docs: read %d of %d projects, %d files were new or changed, dropped %d projects\n",
		read, len(repos), changed, dropped)
	return nil
}

// readOne brings the docs of one project up to date, and returns how many files
// were new or changed.
func readOne(ctx context.Context, pool *pgxpool.Pool, gh *github.Client, repo db.DocsRepo) (int, error) {
	commit, all, err := gh.DocFiles(ctx, repo.GitHubID)
	if err != nil {
		return 0, err
	}
	saved, err := db.DocHashes(ctx, pool, repo.ID)
	if err != nil {
		return 0, fmt.Errorf("get saved files: %w", err)
	}

	var keep, need []github.File
	for _, file := range docs.Choose(all) {
		if saved[file.Path] == docs.FileHash(file) {
			keep = append(keep, file)
		} else {
			need = append(need, file)
		}
	}
	texts, err := gh.Texts(ctx, repo.GitHubID, need)
	if err != nil {
		return 0, err
	}
	changed := map[string][]docs.Section{}
	for _, file := range need {
		text, ok := texts[file.Hash]
		if !ok {
			fmt.Printf("%s: cannot read %s\n", repo.FullName, file.Path)
			continue
		}
		keep = append(keep, file)
		changed[file.Path] = docs.Split(file.Path, text)
	}
	if err := db.SaveDocs(ctx, pool, repo.ID, commit, keep, changed); err != nil {
		return 0, fmt.Errorf("save docs: %w", err)
	}
	return len(changed), nil
}

func embed(ctx context.Context, pool *pgxpool.Pool) error {
	account, token := config.Optional("CLOUDFLARE_ACCOUNT_ID"), config.Optional("CLOUDFLARE_API_TOKEN")
	if account == "" || token == "" {
		fmt.Println("no embeddings: the Cloudflare settings are missing")
		return nil
	}
	made, err := search.EmbedSections(ctx, pool, cloudflare.New(account, token), maxLetters)
	fmt.Printf("made %d embeddings\n", made)
	if errors.Is(err, cloudflare.ErrUsedUp) || errors.Is(err, cloudflare.ErrBusy) {
		fmt.Printf("%v, the next run carries on from here\n", err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("make embeddings: %w", err)
	}
	return nil
}
