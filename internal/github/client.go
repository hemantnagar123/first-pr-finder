// Package github reads issues from GitHub's GraphQL API.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	apiURL = "https://api.github.com/graphql"

	// maxPerCall is the most issues GitHub lets us look up by ID in one call.
	maxPerCall = 100
)

type Repo struct {
	ID              string
	NameWithOwner   string
	StargazerCount  int
	PushedAt        *time.Time
	PrimaryLanguage *struct{ Name string }
}

type Issue struct {
	ID         string
	Number     int
	Title      string
	URL        string
	State      string // OPEN or CLOSED
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Labels     struct{ Nodes []struct{ Name string } }
	Assignees  struct{ TotalCount int }
	LinkedPRs  struct{ Nodes []IssuePull }
	Repository Repo
}

// OpenPullAt says when the open pull requests that will close this issue last
// got new code. It returns nil if there are none.
func (i Issue) OpenPullAt() *time.Time {
	var open []IssuePull
	for _, pull := range i.LinkedPRs.Nodes {
		if pull.State == "OPEN" {
			open = append(open, pull)
		}
	}
	return lastCode(open)
}

// IssuePull is a pull request that may solve an issue.
type IssuePull struct {
	State     string // OPEN, CLOSED or MERGED
	Title     string
	Body      string
	CreatedAt time.Time
	HeadRef   *struct { // nil if the branch was deleted, so no new code can come
		Target struct{ CommittedDate time.Time }
	}
}

// lastCode says when any of the pull requests last got new code. Opening one
// counts too. It returns nil if there are none.
func lastCode(pulls []IssuePull) *time.Time {
	var last *time.Time
	for _, pull := range pulls {
		at := pull.CreatedAt
		if pull.HeadRef != nil && pull.HeadRef.Target.CommittedDate.After(at) {
			at = pull.HeadRef.Target.CommittedDate
		}
		if last == nil || at.After(*last) {
			last = &at
		}
	}
	return last
}

type Client struct {
	URL   string
	token string
	http  *http.Client
}

func New(token string) *Client {
	return &Client{
		URL:   apiURL,
		token: token,
		http:  &http.Client{Timeout: 30 * time.Second},
	}
}

// These list everything we read about a project and an issue. Both queries
// below share them.
const (
	repoFields  = `id nameWithOwner stargazerCount pushedAt primaryLanguage { name }`
	issueFields = `id number title url state createdAt updatedAt
          labels(first: 20) { nodes { name } }
          assignees(first: 1) { totalCount }
          linkedPRs: closedByPullRequestsReferences(first: 10) { nodes { state ` + issuePullFields + ` } }`

	// We read the last commit through the branch, because asking for a list of
	// commits makes the search use over four times as much of our hourly limit.
	issuePullFields = `createdAt headRef { target { ... on Commit { committedDate } } }`
)

// reposPerCall is kept low because every project brings its issues along,
// and GitHub gives up on answers that take too long to build.
const reposPerCall = 10

const searchQuery = `
query($q: String!, $first: Int!, $after: String) {
  search(type: REPOSITORY, query: $q, first: $first, after: $after) {
    pageInfo { hasNextPage endCursor }
    nodes {
      ... on Repository {
        ` + repoFields + `
        issues(
          first: 100, states: OPEN,
          labels: ["good first issue", "good-first-issue"],
          orderBy: {field: CREATED_AT, direction: DESC}
        ) {
          nodes { ` + issueFields + ` }
        }
      }
    }
  }
}`

// SearchRepoIssues finds up to limit projects that match a GitHub search, and
// returns the open good first issues of each one (the newest 100 at most).
func (c *Client) SearchRepoIssues(ctx context.Context, search string, limit int) ([]Issue, error) {
	var issues []Issue
	var after *string // nil asks for the first page
	for seen := 0; seen < limit; {
		var data struct {
			Search struct {
				PageInfo struct {
					HasNextPage bool
					EndCursor   string
				}
				Nodes []struct {
					Repo
					Issues struct{ Nodes []Issue }
				}
			}
		}
		_, err := c.do(ctx, searchQuery, map[string]any{
			"q":     search,
			"first": min(limit-seen, reposPerCall),
			"after": after,
		}, &data)
		if err != nil {
			return nil, fmt.Errorf("search projects: %w", err)
		}

		for _, repo := range data.Search.Nodes {
			for _, issue := range repo.Issues.Nodes {
				issue.Repository = repo.Repo
				issues = append(issues, issue)
			}
		}

		seen += len(data.Search.Nodes)
		if !data.Search.PageInfo.HasNextPage || len(data.Search.Nodes) == 0 {
			break
		}
		after = &data.Search.PageInfo.EndCursor
	}
	return issues, nil
}

const lookupQuery = `
query($ids: [ID!]!) {
  nodes(ids: $ids) {
    ... on Issue { ` + issueFields + ` repository { ` + repoFields + ` } }
  }
}`

// IssuesByID looks up issues by their GitHub IDs, 100 per call. It also
// returns the IDs GitHub no longer shows, such as deleted issues.
func (c *Client) IssuesByID(ctx context.Context, ids []string) (found []Issue, missing []string, err error) {
	for len(ids) > 0 {
		batch := ids[:min(len(ids), maxPerCall)]
		ids = ids[len(batch):]

		var data struct{ Nodes []*Issue }
		notFound, err := c.do(ctx, lookupQuery, map[string]any{"ids": batch}, &data)
		if err != nil {
			return nil, nil, fmt.Errorf("look up issues: %w", err)
		}
		if len(data.Nodes) != len(batch) {
			return nil, nil, fmt.Errorf("look up issues: asked for %d, got %d", len(batch), len(data.Nodes))
		}

		// Answers come back in the order we asked. An empty one counts as
		// missing only if GitHub also said "not found".
		for i, issue := range data.Nodes {
			switch {
			case issue != nil && issue.ID != "":
				found = append(found, *issue)
			case notFound:
				missing = append(missing, batch[i])
			default:
				return nil, nil, fmt.Errorf("look up issues: empty answer for %s", batch[i])
			}
		}
	}
	return found, missing, nil
}

// do sends one query and fills data with the answer. notFound reports that
// GitHub could not find some of the requested items; the rest are still valid.
func (c *Client) do(ctx context.Context, query string, vars map[string]any, data any) (notFound bool, err error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return false, err
	}
	res, err := c.send(ctx, body)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return false, fmt.Errorf("GitHub answered %s: %s", res.Status, msg)
	}

	var answer struct {
		Data   json.RawMessage
		Errors []struct{ Type, Message string }
	}
	if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
		return false, fmt.Errorf("read GitHub's answer: %w", err)
	}

	// GraphQL reports most errors with a 200 status, so check the body too.
	for _, e := range answer.Errors {
		if e.Type != "NOT_FOUND" {
			return false, fmt.Errorf("GitHub error %s: %s", e.Type, e.Message)
		}
		notFound = true
	}
	if err := json.Unmarshal(answer.Data, data); err != nil {
		return false, fmt.Errorf("read GitHub's data: %w", err)
	}
	return notFound, nil
}

// send posts a query. GitHub sometimes answers 502, 503 or 504 when it is busy
// or a query took too long, so those get two more tries.
func (c *Client) send(ctx context.Context, body []byte) (*http.Response, error) {
	for try := 1; ; try++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "first-pr-finder")

		res, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		busy := res.StatusCode >= 502 && res.StatusCode <= 504
		if !busy || try == 3 {
			return res, nil
		}
		res.Body.Close()

		select {
		case <-time.After(time.Duration(try) * 3 * time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
