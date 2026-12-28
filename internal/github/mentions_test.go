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

func TestPromisedPulls(t *testing.T) {
	var asked string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var sent struct{ Query string }
		json.Unmarshal(body, &sent)
		asked = sent.Query
		io.WriteString(w, `{"data": {
			"i0": {"nodes": [
				{"title": "Tidy", "body": "Refs #5", "createdAt": "2026-05-01T00:00:00Z", "headRef": null},
				{"title": "Fix it", "body": "Closes #5", "createdAt": "2026-01-01T00:00:00Z",
				 "headRef": {"target": {"committedDate": "2026-03-01T00:00:00Z"}}},
				{"title": "Fixes #5", "body": "", "createdAt": "2026-02-01T00:00:00Z", "headRef": null}]},
			"i1": {"nodes": []},
			"i2": {"nodes": [{"title": "Fixes #5", "body": "", "createdAt": "2026-02-01T00:00:00Z", "headRef": null}]},
			"i3": {"nodes": [{"title": "Fixes #8", "body": "", "createdAt": "2026-04-01T00:00:00Z",
				"headRef": {"target": {"committedDate": "2025-01-01T00:00:00Z"}}}]}}}`)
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
	want := []string{"2026-01-01 2026-03-01", "none none", "none none", "2026-04-01 2026-04-01"}
	for i, dates := range got {
		if got := day(dates.Opened) + " " + day(dates.LastCode); got != want[i] {
			t.Errorf("issue %d: got %q, want %q", i, got, want[i])
		}
	}
	for _, want := range []string{
		`repo:a/b is:pr is:open -author:app/dependabot -author:app/renovate in:title,body 6`,
		`... on PullRequest { title body createdAt headRef`,
	} {
		if !strings.Contains(asked, want) {
			t.Errorf("the query does not contain %q:\n%s", want, asked)
		}
	}
}
