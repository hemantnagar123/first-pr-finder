package search

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/hemantnagar123/first-pr-finder/internal/cloudflare"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

// EmbedSections makes the missing embeddings, and stops before it has sent more
// than maxLetters. It saves as it goes, and returns how many it made.
func EmbedSections(ctx context.Context, conn db.DB, ai Embedder, maxLetters int) (made int, err error) {
	for {
		sections, err := db.SectionsToEmbed(ctx, conn, cloudflare.EmbeddingModel, cloudflare.MaxTexts)
		if err != nil {
			return made, fmt.Errorf("find sections: %w", err)
		}
		var texts []string
		for _, section := range sections {
			text := EmbeddingText(section)
			maxLetters -= utf8.RuneCountInString(text)
			texts = append(texts, text)
		}
		if len(texts) == 0 || maxLetters < 0 {
			return made, nil
		}
		vectors, err := ai.Embed(ctx, texts)
		if err != nil {
			return made, err
		}
		if err := db.SaveEmbeddings(ctx, conn, cloudflare.EmbeddingModel, sections, vectors); err != nil {
			return made, fmt.Errorf("save embeddings: %w", err)
		}
		made += len(sections)
	}
}
