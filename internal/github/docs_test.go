package github

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestDocFiles(t *testing.T) {
	const top = `{"data": {"node": {"nameWithOwner": "a/b", "defaultBranchRef": {"target": {"oid": "c1"}},
		"root": {"entries": [
			{"path": "README.md", "type": "blob", "mode": 33188, "oid": "h1", "size": 5},
			{"path": "LINK.md", "type": "blob", "mode": 40960, "oid": "h2", "size": 5},
			{"path": "main.go", "type": "blob", "mode": 33188, "oid": "h3", "size": 5},
			{"path": "docs", "type": "tree", "mode": 16384, "oid": "d1", "size": 0}]},
		"github": {"entries": [{"path": ".github/CONTRIBUTING.md", "type": "blob", "mode": 33188, "oid": "h4", "size": 6}]}}}}`

	for _, test := range []struct {
		name, top, docs string
		want            []File
		fails           bool
	}{
		{"all places", top, `{"truncated": false, "tree": [
			{"path": "dev", "mode": "040000", "type": "tree", "sha": "x"},
			{"path": "dev/test.RST", "mode": "100644", "type": "blob", "sha": "h5", "size": 7},
			{"path": "old.md", "mode": "120000", "type": "blob", "sha": "h6", "size": 7}]}`,
			[]File{{"README.md", "h1", 5}, {"docs/dev/test.RST", "h5", 7}, {".github/CONTRIBUTING.md", "h4", 6}}, false},
		{"cut short", top, `{"truncated": true, "tree": []}`, nil, true},
		{"project gone", `{"data": {"node": null}, "errors": [{"type": "NOT_FOUND"}]}`, "", nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/a/b/git/trees/d1" {
					io.WriteString(w, test.docs)
					return
				}
				io.WriteString(w, test.top)
			}))
			defer server.Close()
			client := New("token")
			client.URL = server.URL

			commit, files, err := client.DocFiles(t.Context(), "R1")
			if (err != nil) != test.fails {
				t.Fatalf("got error %v, want one: %v", err, test.fails)
			}
			if !test.fails && (commit != "c1" || !slices.Equal(files, test.want)) {
				t.Errorf("got %s %+v, want %+v", commit, files, test.want)
			}
		})
	}
}
