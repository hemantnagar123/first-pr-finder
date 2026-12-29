// Package search finds the sections of a project's docs that fit a question.
package search

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/cloudflare"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

const (
	maxSections = 5
	maxWait     = 5 * time.Second // for the question's embedding; a visitor is waiting
)

// Embedder turns texts into vectors. It is a cloudflare.Client, except in tests.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// EmbeddingText is what we embed of a section. The heading names the topic, and
// the text alone often does not.
func EmbeddingText(section db.Section) string { return section.Heading + "\n" + section.Text }

// Result holds the sections that fit a question, the best one first.
type Result struct {
	Sections  []db.Section
	ByMeaning bool
	Best      float64 // how similar the first section is, if we searched by meaning
}

// Find returns the best sections. It searches by meaning,
// and by words if that is not possible: when the AI limit is used up, Cloudflare
// has a problem, ai is nil, or the project's embeddings are not complete.
func Find(ctx context.Context, conn db.DB, ai Embedder, repoID int64, question string) (Result, error) {
	if ai != nil {
		vector, err := embed(ctx, conn, ai, repoID, question)
		if err != nil {
			return Result{}, err
		}
		if vector != nil {
			sections, best, err := db.SearchByMeaning(ctx, conn, repoID, cloudflare.EmbeddingModel, vector, maxSections)
			if err != nil {
				return Result{}, fmt.Errorf("search by meaning: %w", err)
			}
			return Result{Sections: sections, ByMeaning: true, Best: best}, nil
		}
	}
	sections, err := db.SearchByWords(ctx, conn, repoID, question, maxSections)
	if err != nil {
		return Result{}, fmt.Errorf("search by words: %w", err)
	}
	return Result{Sections: sections}, nil
}

// embed returns the question's vector, or nil if we have to search by words.
func embed(ctx context.Context, conn db.DB, ai Embedder, repoID int64, question string) ([]float32, error) {
	// First, so that we do not use AI for nothing.
	ready, err := db.HasEmbeddings(ctx, conn, repoID, cloudflare.EmbeddingModel)
	if err != nil {
		return nil, fmt.Errorf("check embeddings: %w", err)
	}
	if !ready {
		return nil, nil
	}
	short, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()
	vectors, err := ai.Embed(short, []string{question})
	if ctx.Err() != nil {
		return nil, ctx.Err() // the visitor left
	}
	if err != nil {
		if !errors.Is(err, cloudflare.ErrUsedUp) {
			log.Print("searching by words instead: ", err)
		}
		return nil, nil
	}
	return vectors[0], nil
}
