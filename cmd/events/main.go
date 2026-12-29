// Command events saves who took part in Google Summer of Code and in LFX
// Mentorship, so that the website can show it.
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
	"github.com/hemantnagar123/first-pr-finder/internal/gsoc"
	"github.com/jackc/pgx/v5"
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
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	// One list that fails must not stop the other. The saved years stay.
	return errors.Join(saveGSoC(ctx, conn), saveLFX(ctx, conn, github.New(token)))
}

func saveGSoC(ctx context.Context, conn *pgx.Conn) error {
	saved, err := db.EventYears(ctx, conn, db.GSoC)
	if err != nil {
		return fmt.Errorf("find saved years: %w", err)
	}
	thisYear := time.Now().Year()
	for year := gsoc.FirstYear; year <= thisYear; year++ {
		if year < thisYear && slices.Contains(saved, year) {
			continue // an old list does not change
		}
		names, err := gsoc.Members(ctx, year)
		if err != nil {
			return fmt.Errorf("Google Summer of Code %d: %w", year, err)
		}
		if err := save(ctx, conn, db.GSoC, year, names); err != nil {
			return err
		}
	}
	return nil
}

func saveLFX(ctx context.Context, conn *pgx.Conn, gh *github.Client) error {
	projects, err := gh.LFXProjects(ctx)
	if err != nil {
		return err
	}
	for year, names := range projects {
		if err := save(ctx, conn, db.LFX, year, names); err != nil {
			return err
		}
	}
	return nil
}

func save(ctx context.Context, conn *pgx.Conn, event string, year int, names []string) error {
	if len(names) == 0 {
		return nil // not announced yet
	}
	if err := db.SaveEvent(ctx, conn, event, year, names); err != nil {
		return fmt.Errorf("save %s %d: %w", event, year, err)
	}
	fmt.Printf("%s %d: %d names\n", event, year, len(names))
	return nil
}
