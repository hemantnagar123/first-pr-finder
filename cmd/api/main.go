// Command api serves the website and its data over HTTP.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/api"
	"github.com/hemantnagar123/first-pr-finder/internal/config"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/web"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal("error: ", err)
	}
}

func run() error {
	if err := config.Load(); err != nil {
		return err
	}
	dbURL, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}

	// Ctrl+C, or the host replacing us with a new version, ends this context.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Requests arrive at the same time, so they share a few connections.
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	list := func(ctx context.Context, filter db.Filter) ([]db.ListedIssue, error) {
		return db.ListIssues(ctx, pool, filter)
	}
	server := &http.Server{
		Addr:              address(),
		Handler:           api.Handler(list, web.Files),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       time.Minute,
	}

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("listening on %s", server.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	// Let the requests we already accepted finish.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// address uses the port the host gives us. On the laptop, only the laptop
// itself can connect.
func address() string {
	if port := config.Optional("PORT"); port != "" {
		return ":" + port
	}
	return "localhost:8080"
}
