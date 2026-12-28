package github

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ReposPerPullCall is how many projects to ask about in one call. GitHub
// refuses the query if it has to gather much more than this.
const ReposPerPullCall = 5

// Reply is a comment or a review.
type Reply struct {
	CreatedAt         time.Time
	Author            *User // nil if the account was deleted
	AuthorAssociation string

	// GitHub tells us this only for reviews.
	AuthorCanPushToRepository bool
}

type PullRequest struct {
	CreatedAt         time.Time
	MergedAt          *time.Time // nil if it was not merged
	MergedBy          *User
	Author            *User // nil if the account was deleted
	AuthorAssociation string
	Comments          struct{ Nodes []Reply }
	Reviews           struct{ Nodes []Reply }
}

const pullFields = `
fragment pulls on SearchResultItemConnection {
  nodes {
    ... on PullRequest {
      createdAt mergedAt authorAssociation
      author { login type: __typename }
      mergedBy { login type: __typename }
      comments(first: 6) { nodes { createdAt authorAssociation author { login type: __typename } } }
      reviews(first: 6) { nodes { createdAt authorAssociation authorCanPushToRepository author { login type: __typename } } }
    }
  }
}`

// PullRequests returns the newest 40 pull requests of each project that were
// opened on or before the given day. Answers are in the order of repos, which
// may hold at most ReposPerPullCall names such as "gin-gonic/gin".
func (c *Client) PullRequests(ctx context.Context, repos []string, day time.Time) ([][]PullRequest, error) {
	// One query holds a separate search for each project: r0, r1, r2...
	var query strings.Builder
	query.WriteString("query {\n")
	for i, repo := range repos {
		search := fmt.Sprintf(
			"repo:%s is:pr created:<=%s -author:app/dependabot -author:app/renovate sort:created-desc",
			repo, day.UTC().Format(time.DateOnly))
		fmt.Fprintf(&query, "  r%d: search(type: ISSUE, first: 40, query: %q) { ...pulls }\n", i, search)
	}
	query.WriteString("}" + pullFields)

	var data map[string]struct{ Nodes []PullRequest }
	if _, err := c.do(ctx, query.String(), nil, &data); err != nil {
		return nil, fmt.Errorf("get pull requests: %w", err)
	}

	pulls := make([][]PullRequest, len(repos))
	for i := range repos {
		pulls[i] = data[fmt.Sprintf("r%d", i)].Nodes
	}
	return pulls, nil
}
