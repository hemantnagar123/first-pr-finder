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

// TextPulls are the pull requests that say in their text that they solve an
// issue.
type TextPulls struct {
	Open   PullDates
	Merged *time.Time // the newest merge, nil if there is none
}

// PromisedPulls finds pull requests that promise to solve an issue, such as
// "Fixes #123". GitHub links the two only for some words, and only if the pull
// request goes to the main branch, so we read the text too. Answers are in the
// order of refs, at most IssuesPerPullSearch of them.
//
// It leaves out what was merged before the issue was last reopened, because
// then the team says that it is not solved.
func (c *Client) PromisedPulls(ctx context.Context, refs []IssueRef) ([]TextPulls, error) {
	// One query holds three questions for each issue: open0, merged0, issue0,
	// open1...
	var query strings.Builder
	query.WriteString("query {\n")
	for i, ref := range refs {
		search := func(state string) string {
			return fmt.Sprintf("repo:%s is:pr is:%s -author:app/dependabot -author:app/renovate in:title,body %d",
				ref.Repo, state, ref.Number)
		}
		owner, name, _ := strings.Cut(ref.Repo, "/")
		fmt.Fprintf(&query, "  open%d: search(type: ISSUE, first: 20, query: %q) { nodes { ... on PullRequest { title body %s } } }\n",
			i, search("open"), issuePullFields)
		fmt.Fprintf(&query, "  merged%d: search(type: ISSUE, first: 20, query: %q) { nodes { ... on PullRequest { title body mergedAt } } }\n",
			i, search("merged"))
		fmt.Fprintf(&query, "  issue%d: repository(owner: %q, name: %q) { issue(number: %d) { timelineItems(last: 1, itemTypes: REOPENED_EVENT) { nodes { ... on ReopenedEvent { createdAt } } } } }\n",
			i, owner, name, ref.Number)
	}
	query.WriteString("}")

	var data map[string]struct {
		Nodes []IssuePull // the answer to a search
		Issue struct {
			TimelineItems struct {
				Nodes []struct{ CreatedAt time.Time }
			}
		}
	}
	if _, err := c.do(ctx, query.String(), nil, &data); err != nil {
		return nil, fmt.Errorf("search pull requests: %w", err)
	}

	pulls := make([]TextPulls, len(refs))
	for i, ref := range refs {
		var promised []IssuePull
		for _, pull := range data[fmt.Sprintf("open%d", i)].Nodes {
			if promises(pull.Title+"\n"+pull.Body, ref) {
				promised = append(promised, pull)
			}
		}
		pulls[i].Open = datesOf(promised)

		var reopened time.Time
		for _, event := range data[fmt.Sprintf("issue%d", i)].Issue.TimelineItems.Nodes {
			reopened = event.CreatedAt
		}
		for _, pull := range data[fmt.Sprintf("merged%d", i)].Nodes {
			text := pull.Title + "\n" + pull.Body
			if pull.MergedAt == nil || pull.MergedAt.Before(reopened) || !promises(text, ref) && !isAbout(text, ref) {
				continue
			}
			if pulls[i].Merged == nil || pull.MergedAt.After(*pulls[i].Merged) {
				pulls[i].Merged = pull.MergedAt
			}
		}
	}
	return pulls, nil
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

	// A line with nothing but the issue, such as "Issue: #123", or the issue
	// right below the heading "Related issue".
	issueLine = regexp.MustCompile(`(?im)^[^\w\n]*(?:(?:related|linked|github)\s+)?issues?(?:\s+(?:number|link))?[\s:*_-]*(` + anyIssue + `)[\s.]*$`)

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
		if names(text[at[2]:at[3]], ref) {
			return true
		}
	}
	return false
}

// isAbout says whether a pull request's text has a line that only names the
// issue. For an open one that is too little, but a merged one probably did it.
func isAbout(text string, ref IssueRef) bool {
	text = strings.ReplaceAll(notText.ReplaceAllString(text, ""), "\r", "")
	for _, m := range issueLine.FindAllStringSubmatch(text, -1) {
		if names(m[1], ref) {
			return true
		}
	}
	return false
}

// names says whether a text names the issue, such as #123 or owner/name#123.
func names(text string, ref IssueRef) bool {
	for _, m := range issue.FindAllStringSubmatch(text, -1) {
		repo := m[1] + m[2] // at most one of them is filled in
		if m[3] == strconv.Itoa(ref.Number) && (repo == "" || strings.EqualFold(repo, ref.Repo)) {
			return true
		}
	}
	return false
}
