// Package github reads issues from GitHub's GraphQL API.
package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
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

// OpenPulls returns the dates of the open pull requests that will close this
// issue.
func (i Issue) OpenPulls() PullDates {
	var open []IssuePull
	for _, pull := range i.LinkedPRs.Nodes {
		if pull.State == "OPEN" {
			open = append(open, pull)
		}
	}
	return datesOf(open)
}

// IssuePull is a pull request that may solve an issue.
type IssuePull struct {
	State     string // OPEN, CLOSED or MERGED
	Title     string
	Body      string
	CreatedAt time.Time
	MergedAt  *time.Time // nil if it is not merged
	HeadRef   *struct {  // nil if the branch was deleted, so no new code can come
		Target struct{ CommittedDate time.Time }
	}
}

// PullDates sums up the open pull requests of one issue. Both dates are nil if
// there are none.
type PullDates struct {
	Opened   *time.Time // the oldest one
	LastCode *time.Time // the newest code in any of them; opening one counts too
}

// Open says whether there is an open pull request.
func (d PullDates) Open() bool { return d.Opened != nil }

func datesOf(pulls []IssuePull) PullDates {
	var dates PullDates
	for _, pull := range pulls {
		opened, code := pull.CreatedAt, pull.CreatedAt
		if pull.HeadRef != nil && pull.HeadRef.Target.CommittedDate.After(code) {
			code = pull.HeadRef.Target.CommittedDate
		}
		if dates.Opened == nil || opened.Before(*dates.Opened) {
			dates.Opened = &opened
		}
		if dates.LastCode == nil || code.After(*dates.LastCode) {
			dates.LastCode = &code
		}
	}
	return dates
}

type Client struct {
	URL   string
	token string
	http  *http.Client

	// GitHub counts the two APIs separately.
	limit     limit // GraphQL
	restLimit limit

	firstPause time.Duration // before we try a failed call again
}

func New(token string) *Client {
	return &Client{
		URL:   apiURL,
		token: token,
		http:  &http.Client{Timeout: 30 * time.Second},

		firstPause: 5 * time.Second,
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

const (
	// ReposPerIssueCall is kept low because every project brings its issues
	// along, and GitHub gives up on answers that take too long to build.
	ReposPerIssueCall = 10

	// GitHub charges for the issues we ask for, not for the ones it sends. Most
	// projects have fewer than firstIssues, so the rest get a second call.
	firstIssues = 30
	maxIssues   = 100 // for each project
)

const repoIssuesQuery = `
query($ids: [ID!]!, $first: Int!, $after: String) {
  nodes(ids: $ids) {
    ... on Repository {
      ` + repoFields + `
      issues(
        first: $first, after: $after, states: OPEN,
        labels: ["good first issue", "good-first-issue"],
        orderBy: {field: CREATED_AT, direction: DESC}
      ) {
        pageInfo { hasNextPage endCursor }
        nodes { ` + issueFields + ` }
      }
    }
  }
}`

type repoIssues struct {
	Repo
	Issues struct {
		PageInfo pageInfo
		Nodes    []Issue
	}
}

// RepoIssues returns the open good first issues of up to ReposPerIssueCall
// projects, by the projects' GitHub IDs (the newest 100 of each at most). It
// leaves out projects that GitHub no longer shows.
func (c *Client) RepoIssues(ctx context.Context, ids []string) ([]Issue, error) {
	repos, err := c.repoIssues(ctx, ids, firstIssues, nil)
	if err != nil {
		return nil, err
	}
	for _, repo := range repos {
		if page := repo.Issues.PageInfo; page.HasNextPage {
			rest, err := c.repoIssues(ctx, []string{repo.ID}, maxIssues-firstIssues, &page.EndCursor)
			if err != nil {
				return nil, err
			}
			repos = append(repos, rest...)
		}
	}

	var issues []Issue
	for _, repo := range repos {
		for _, issue := range repo.Issues.Nodes {
			issue.Repository = repo.Repo
			issues = append(issues, issue)
		}
	}
	return issues, nil
}

// repoIssues gets one page. A nil after asks for the first page.
func (c *Client) repoIssues(ctx context.Context, ids []string, first int, after *string) ([]*repoIssues, error) {
	var data struct{ Nodes []*repoIssues }
	_, err := c.do(ctx, repoIssuesQuery, map[string]any{"ids": ids, "first": first, "after": after}, &data)
	if err != nil {
		return nil, fmt.Errorf("get issues of projects: %w", err)
	}
	return slices.DeleteFunc(data.Nodes, func(r *repoIssues) bool { return r == nil || r.ID == "" }), nil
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

	var answer struct {
		Data   json.RawMessage
		Errors []graphError
	}
	reply, err := c.send(ctx, body)
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(reply, &answer); err != nil {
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
