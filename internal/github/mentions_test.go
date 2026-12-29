package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPromises(t *testing.T) {
	ref := IssueRef{Repo: "apache/airflow", Number: 123}
	tests := []struct {
		text string
		want bool
	}{
		{"Fixes #123", true},
		{"closes: #123.", true},
		{"Addresses #123", true},
		{"Closes Feature Request #123", true},
		{"This resolves issue #123.", true},
		{"feat: fix (#9)\nImplements apache/airflow#123", true},
		{"Closes https://github.com/Apache/Airflow/issues/123", true},
		{"Fixes #7, #8 and #123", true},

		{"Refs #123", false},
		{"Part of #123, more to follow", false},
		{"Fixes #1234", false},
		{"Fixes part of #123", false},
		{"This does not fix #123", false},
		{"It doesn't fully fix #123", false},
		{"Partly fixes #123", false},
		{"Fixes other/project#123", false},
		{"Fixes https://github.com/other/project/issues/123", false},
		{"<!-- Closes #123 --> Tidy the docs", false},
		{"Write `Fixes #123` in the text", false},
		{"Fixed in 2024, see #123", false},
	}
	for _, test := range tests {
		if got := promises(test.text, ref); got != test.want {
			t.Errorf("promises(%q) = %v, want %v", test.text, got, test.want)
		}
	}
}

func TestIsAbout(t *testing.T) {
	ref := IssueRef{Repo: "finos/FDC3", Number: 123}
	for text, want := range map[string]bool{
		"Issue: #123": true,
		"Tidy the docs\r\nissue #123\r\n\r\nChecklist":                     true,
		"### Related issues\n#123":                                         true,
		"🔗 Related issue link\n\nhttps://github.com/finos/FDC3/issues/123": true,
		"Issue #123 tracks replacing the logs. This contributes to it.":    false,
		"Issue: #1234":             false,
		"Issue: other/project#123": false,
		"See #123":                 false,
		"Part of issue #123":       false,
		"<!-- Issue: #123 -->":     false,
	} {
		if got := isAbout(text, ref); got != want {
			t.Errorf("isAbout(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestPromisedPulls(t *testing.T) {
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var sent struct{ Query string }
		json.Unmarshal(body, &sent)
		asked = sent.Query
		io.WriteString(w, `{"data": {
			"open0": {"nodes": [
				{"title": "Tidy", "body": "Refs #5", "createdAt": "2026-05-01T00:00:00Z", "headRef": null},
				{"title": "Fix it", "body": "Closes #5", "createdAt": "2026-01-01T00:00:00Z",
				 "headRef": {"target": {"committedDate": "2026-03-01T00:00:00Z"}}},
				{"title": "Fixes #5", "body": "", "createdAt": "2026-02-01T00:00:00Z", "headRef": null}]},
			"open1": {"nodes": []},
			"open2": {"nodes": [{"title": "Fixes #5", "body": "", "createdAt": "2026-02-01T00:00:00Z", "headRef": null}]},
			"open3": {"nodes": [{"title": "Fixes #8", "body": "", "createdAt": "2026-04-01T00:00:00Z",
				"headRef": {"target": {"committedDate": "2025-01-01T00:00:00Z"}}}]},
			"merged0": {"nodes": [
				{"title": "Tidy", "body": "Part of #5", "mergedAt": "2026-06-01T00:00:00Z"},
				{"title": "Do it", "body": "Fixes #5", "mergedAt": "2026-04-01T00:00:00Z"},
				{"title": "Do the rest", "body": "Issue: #5", "mergedAt": "2026-05-01T00:00:00Z"}]},
			"issue0": {"issue": {"timelineItems": {"nodes": [{"createdAt": "2026-03-01T00:00:00Z"}]}}},
			"merged1": {"nodes": [{"title": "Do it", "body": "Fixes #6", "mergedAt": "2026-04-01T00:00:00Z"}]},
			"issue1": {"issue": {"timelineItems": {"nodes": [{"createdAt": "2026-04-02T00:00:00Z"}]}}},
			"merged2": {"nodes": [{"title": "Do it", "body": "Fixes #7", "mergedAt": "2026-04-01T00:00:00Z"}]},
			"issue2": {"issue": {"timelineItems": {"nodes": []}}},
			"merged3": {"nodes": []},
			"issue3": null}}`)
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL

	got, err := client.PromisedPulls(context.Background(), []IssueRef{{"a/b", 5}, {"a/b", 6}, {"a/c", 7}, {"a/c", 8}})
	if err != nil {
		t.Fatal(err)
	}
	day := func(at *time.Time) string {
		if at == nil {
			return "none"
		}
		return at.Format(time.DateOnly)
	}
	want := []string{
		"2026-01-01 2026-03-01, merged 2026-05-01",
		"none none, merged none", // reopened after the merge
		"none none, merged 2026-04-01",
		"2026-04-01 2026-04-01, merged none",
	}
	for i, pulls := range got {
		if got := day(pulls.Open.Opened) + " " + day(pulls.Open.LastCode) + ", merged " + day(pulls.Merged); got != want[i] {
			t.Errorf("issue %d: got %q, want %q", i, got, want[i])
		}
	}
	for _, want := range []string{
		`repo:a/b is:pr is:open -author:app/dependabot -author:app/renovate in:title,body 6`,
		`repo:a/b is:pr is:merged -author:app/dependabot -author:app/renovate in:title,body 6`,
		`issue1: repository(owner: "a", name: "b") { issue(number: 6)`,
		`... on PullRequest { title body createdAt headRef`,
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("the query does not contain %q:\n%s", want, asked)
		}
	}
}
