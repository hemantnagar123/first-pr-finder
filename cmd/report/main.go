// Command report prints how far the collector is with each language, and how
// often we were wrong to call an issue free. GitHub shows it on the run's page.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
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
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	languages, err := db.Report(ctx, conn)
	if err != nil {
		return fmt.Errorf("make the report: %w", err)
	}

	total := db.LanguageReport{Language: "**All**"}
	for _, l := range languages {
		total.Projects += l.Projects
		total.Checked += l.Checked
		total.FreeNow += l.FreeNow
		total.Free += l.Free
		total.TakenLater += l.TakenLater
		total.Wrong += l.Wrong
	}

	fmt.Println("| Language | Projects | Checked at least once | Free now | Ever called free | Taken later | Wrong |")
	fmt.Println("|---|--:|--:|--:|--:|--:|--:|")
	for _, l := range append([]db.LanguageReport{total}, languages...) {
		fmt.Printf("| %s | %d | %d | %d | %d | %d | %s |\n",
			l.Language, l.Projects, l.Checked, l.FreeNow, l.Free, l.TakenLater, share(l.Wrong, l.Free))
	}
	fmt.Println("\nWrong: someone had claimed the issue, or opened a pull request for it, before we said free. " +
		"These are only the mistakes we noticed later, so the real number is higher.")
	return nil
}

// share writes a count with its percentage, such as "3 (1.5%)".
func share(part, whole int) string {
	if whole == 0 {
		return "0"
	}
	return fmt.Sprintf("%d (%.1f%%)", part, float64(part)*100/float64(whole))
}
