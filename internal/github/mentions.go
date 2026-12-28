package github

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// IssuesPerPullSearch is how many issues to ask about in one call.
const IssuesPerPullSearch = 20

// IssueRef names an issue the way people do, such as gin-gonic/gin#123.
type IssueRef struct {
	Repo   string // such as "gin-gonic/gin"
	Number int
}

// PromisedPullsAt finds open pull requests that promise to solve an issue, such
// as "Fixes #123". GitHub links the two only for some words, and only if the
// pull request goes to the main branch, so we read the text too. It says when
// they last got new code, or nil if there are none. Answers are in the order of
// refs, at most IssuesPerPullSearch of them.
func (c *Client) PromisedPullsAt(ctx context.Context, refs []IssueRef) ([]*time.Time, error) {
	// One query holds a separate search for each issue: i0, i1, i2...
	var query strings.Builder
	query.WriteString("query {\n")
	for i, ref := range refs {
		search := fmt.Sprintf("repo:%s is:pr is:open -author:app/dependabot -author:app/renovate in:title,body %d",
			ref.Repo, ref.Number)
		fmt.Fprintf(&query, "  i%d: search(type: ISSUE, first: 20, query: %q) { nodes { ... on PullRequest { title body %s } } }\n", i, search, issuePullFields)
	}
	query.WriteString("}")

	var data map[string]struct {
		Nodes []IssuePull
	}
	if _, err := c.do(ctx, query.String(), nil, &data); err != nil {
		return nil, fmt.Errorf("search pull requests: %w", err)
	}

	at := make([]*time.Time, len(refs))
	for i, ref := range refs {
		var promised []IssuePull
		for _, pull := range data[fmt.Sprintf("i%d", i)].Nodes {
			if promises(pull.Title+"\n"+pull.Body, ref) {
				promised = append(promised, pull)
			}
		}
		at[i] = lastCode(promised)
	}
	return at, nil
}

var (
	// Templates hide examples such as "Closes #123" in comments, and code is
	// not a promise.
	notText = regexp.MustCompile("(?s)<!--.*?(?:-->|$)|```.*?(?:```|$)|`[^`\n]*`")

	// A verb, then sometimes what kind of thing it is, as in "Closes feature
	// request #123", then one or more issues.
	promise = regexp.MustCompile(`(?i)\b(?:close[sd]?|closing|fix(?:e[sd])?|fixing|resolve[sd]?|resolving|address(?:es|ed)?|addressing|implement(?:s|ed)?|implementing|solve[sd]?|complete[sd]?)\b\s*:?\s*` +
		`(?:(?:the\s+)?(?:feature\s+request|feature|request|bug|issues?|ticket)\s*:?\s*)?` +
		`(` + anyIssue + `(?:\s*(?:,\s*and|,|and|&)\s*` + anyIssue + `)*)`)
	issue = regexp.MustCompile(`(?i)` + anyIssue)

	// "Does not fix #123" and "partly fixes #123" leave the issue open.
	notReally = regexp.MustCompile(`(?i)(?:\bnot|n['’]t|\bnever|\bwithout|\bpartially|\bpartly)\s+(?:\w+\s+)?$`)
)

// anyIssue matches #123, owner/name#123 and a full address. It keeps the
// project's name, if there is one, and the number.
const anyIssue = `(?:(?:https?://)?github\.com/([\w.-]+/[\w.-]+)/issues/|([\w.-]+/[\w.-]+)?#)(\d+)\b`

// promises says whether a pull request's text says that it solves the issue.
func promises(text string, ref IssueRef) bool {
	text = notText.ReplaceAllString(text, "")
	for _, at := range promise.FindAllStringSubmatchIndex(text, -1) {
		if notReally.MatchString(text[:at[0]]) {
			continue
		}
		for _, m := range issue.FindAllStringSubmatch(text[at[2]:at[3]], -1) {
			repo := m[1] + m[2] // at most one of them is filled in
			if m[3] == strconv.Itoa(ref.Number) && (repo == "" || strings.EqualFold(repo, ref.Repo)) {
				return true
			}
		}
	}
	return false
}
