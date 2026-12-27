// Command migrate brings the database in DATABASE_URL up to date.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/migrations"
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
	url, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	ran, err := db.Migrate(ctx, conn, migrations.Files)
	for _, name := range ran {
		fmt.Println("ran", name)
	}
	if err != nil {
		return err
	}
	if len(ran) == 0 {
		fmt.Println("nothing to run, database is up to date")
	}
	return nil
}
