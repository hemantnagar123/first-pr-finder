package github

import (
	"context"
	"fmt"
	"time"
)

// IssuesPerCommentCall is how many issues to read comments for in one call.
const IssuesPerCommentCall = 25

type Comment struct {
	ID                string
	CreatedAt         time.Time
	Author            *User // nil if the account was deleted
	AuthorAssociation string
	Body              string
}

const commentsQuery = `
query($ids: [ID!]!) {
  nodes(ids: $ids) {
    ... on Issue {
      id
      comments(last: 50) {
        nodes { id createdAt authorAssociation body author { login type: __typename } }
      }
    }
  }
}`

// Comments returns the newest 50 comments of each issue, oldest first, by the
// issue's GitHub ID. Issues that GitHub no longer shows are left out.
func (c *Client) Comments(ctx context.Context, ids []string) (map[string][]Comment, error) {
	var data struct {
		Nodes []*struct {
			ID       string
			Comments struct{ Nodes []Comment }
		}
	}
	if _, err := c.do(ctx, commentsQuery, map[string]any{"ids": ids}, &data); err != nil {
		return nil, fmt.Errorf("get comments: %w", err)
	}

	comments := map[string][]Comment{}
	for _, issue := range data.Nodes {
		if issue != nil && issue.ID != "" {
			comments[issue.ID] = issue.Comments.Nodes
		}
	}
	return comments, nil
}
