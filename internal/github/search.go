package github

import (
	"context"
	"fmt"
	"math"
)

const (
	// GitHub's search shows only the first 1,000 results.
	maxResults = 1000

	mostStars = 10_000_000 // more than any project has
)

type pageInfo struct {
	HasNextPage bool
	EndCursor   string
}

const searchQuery = `
query($q: String!, $after: String) {
  search(type: REPOSITORY, query: $q, first: 100, after: $after) {
    repositoryCount
    pageInfo { hasNextPage endCursor }
    nodes { ... on Repository { ` + repoFields + ` } }
  }
}`

// FindRepos returns every project with at least minStars stars that matches a
// GitHub search. A project may come twice if its stars change meanwhile.
func (c *Client) FindRepos(ctx context.Context, search string, minStars int) ([]Repo, error) {
	return c.findRepos(ctx, search, minStars, mostStars)
}

// findRepos splits the star range in two until each part has few enough
// projects for GitHub to show all of them.
func (c *Client) findRepos(ctx context.Context, search string, low, high int) ([]Repo, error) {
	var repos []Repo
	var after *string // nil asks for the first page
	for {
		var data struct {
			Search struct {
				RepositoryCount int
				PageInfo        pageInfo
				Nodes           []Repo
			}
		}
		q := fmt.Sprintf("%s stars:%d..%d", search, low, high)
		if _, err := c.do(ctx, searchQuery, map[string]any{"q": q, "after": after}, &data); err != nil {
			return nil, fmt.Errorf("search projects: %w", err)
		}

		if data.Search.RepositoryCount > maxResults && low < high {
			// Most projects have few stars, so the middle is not halfway.
			middle := int(math.Sqrt(float64(low) * float64(high)))
			less, err := c.findRepos(ctx, search, low, middle)
			if err != nil {
				return nil, err
			}
			more, err := c.findRepos(ctx, search, middle+1, high)
			return append(less, more...), err
		}

		repos = append(repos, data.Search.Nodes...)
		if !data.Search.PageInfo.HasNextPage {
			return repos, nil
		}
		after = &data.Search.PageInfo.EndCursor
	}
}
