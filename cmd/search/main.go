// Command search shows which sections of a project's docs fit a question best:
//
//	go run ./cmd/search -repo pipe-cd/pipecd "how do I run the tests?"
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/cloudflare"
	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/search"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	log.SetFlags(0)
	repo := flag.String("repo", "", "project, such as pipe-cd/pipecd")
	flag.Parse()
	if err := run(*repo, strings.Join(flag.Args(), " ")); err != nil {
		log.Fatal("error: ", err)
	}
}

func run(repo, question string) error {
	if repo == "" || question == "" {
		return errors.New(`write it like this: go run ./cmd/search -repo pipe-cd/pipecd "how do I run the tests?"`)
	}
	if err := config.Load(); err != nil {
		return err
	}
	dbURL, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	var id int64
	var commit *string
	err = pool.QueryRow(ctx, `SELECT id, docs_commit FROM repos WHERE full_name = $1`, repo).Scan(&id, &commit)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && commit == nil {
		return fmt.Errorf("we have no docs of %s", repo)
	}
	if err != nil {
		return err
	}

	var ai search.Embedder
	account, token := config.Optional("CLOUDFLARE_ACCOUNT_ID"), config.Optional("CLOUDFLARE_API_TOKEN")
	if account != "" && token != "" {
		ai = cloudflare.New(account, token)
	}
	found, err := search.Find(ctx, pool, ai, id, question)
	if err != nil {
		return err
	}
	if found.ByMeaning {
		fmt.Printf("searched by meaning, best similarity %.2f\n", found.Best)
	} else {
		fmt.Println("searched by words")
	}
	if len(found.Sections) == 0 {
		fmt.Println("nothing found")
	}
	for i, s := range found.Sections {
		fmt.Printf("%d. %s\n   https://github.com/%s/blob/%s/%s#%s\n", i+1, s.Heading, repo, *commit, s.Path, s.Anchor)
	}
	return nil
}
