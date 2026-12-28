package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The fake GitHub has one project for each number of stars from 50 to 3049. Like
// the real one, it shows 100 on a page and never more than 1,000.
func TestFindRepos(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			Variables struct {
				Q     string
				After *string
			}
		}
		json.NewDecoder(r.Body).Decode(&sent)
		var low, high, skip int
		fmt.Sscanf(sent.Variables.Q[strings.Index(sent.Variables.Q, "stars:"):], "stars:%d..%d", &low, &high)
		if sent.Variables.After != nil {
			fmt.Sscan(*sent.Variables.After, &skip)
		}
		low, high = max(low, 50), min(high, 3049)
		count := max(high-low+1, 0)
		var nodes []string
		for i := skip; i < min(count, skip+100, 1000); i++ {
			nodes = append(nodes, fmt.Sprintf(`{"id": "r%d"}`, low+i))
		}
		fmt.Fprintf(w, `{"data": {"search": {"repositoryCount": %d, "nodes": [%s],
			"pageInfo": {"hasNextPage": %v, "endCursor": "%d"}}}}`,
			count, strings.Join(nodes, ","), skip+100 < min(count, 1000), skip+100)
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL

	repos, err := client.FindRepos(context.Background(), "good-first-issues:>0", 50)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, repo := range repos {
		seen[repo.ID] = true
	}
	if len(repos) != 3000 || len(seen) != 3000 {
		t.Errorf("got %d projects, %d different ones, want 3000", len(repos), len(seen))
	}
}

func TestRepoIssues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			Variables struct {
				First int
				After *string
			}
		}
		json.NewDecoder(r.Body).Decode(&sent)
		if after := sent.Variables.After; after != nil {
			fmt.Fprintf(w, `{"data": {"nodes": [{"id": "b", "issues": {"nodes": [{"id": "%s, %d more"}]}}]}}`, *after, sent.Variables.First)
			return
		}
		fmt.Fprint(w, `{"data": {"nodes": [
			{"id": "a", "issues": {"nodes": [{"id": "1"}]}},
			null,
			{"id": "b", "issues": {"nodes": [{"id": "2"}], "pageInfo": {"hasNextPage": true, "endCursor": "page 2"}}}]},
			"errors": [{"type": "NOT_FOUND"}]}`)
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL

	issues, err := client.RepoIssues(context.Background(), []string{"a", "gone", "b"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, issue := range issues {
		got = append(got, issue.Repository.ID+": "+issue.ID)
	}
	if want := "a: 1; b: 2; b: page 2, 70 more"; strings.Join(got, "; ") != want {
		t.Errorf("got %q, want %q", strings.Join(got, "; "), want)
	}
}
