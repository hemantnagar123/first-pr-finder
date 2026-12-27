package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

func TestListIssues(t *testing.T) {
	tests := []struct {
		name, address string
		status        int
		want          db.Filter // checked when the status is 200
	}{
		{"no filters", "/api/issues", 200, db.Filter{Page: 1}},
		{"all filters", "/api/issues?q=+docs+&lang=go&taken=true&page=3", 200,
			db.Filter{Search: "docs", Language: "go", Taken: true, Page: 3}},
		{"empty filters", "/api/issues?q=&lang=&taken=&page=", 200, db.Filter{Page: 1}},
		{"page zero", "/api/issues?page=0", 400, db.Filter{}},
		{"page too high", "/api/issues?page=1001", 400, db.Filter{}},
		{"page not a number", "/api/issues?page=two", 400, db.Filter{}},
		{"taken not a yes or no", "/api/issues?taken=maybe", 400, db.Filter{}},
		{"long search", "/api/issues?q=" + strings.Repeat("a", 101), 400, db.Filter{}},
		{"zero byte", "/api/issues?q=%00", 400, db.Filter{}},
		{"broken text", "/api/issues?lang=%ff", 400, db.Filter{}},
		{"unknown address", "/api/nothing", 404, db.Filter{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got db.Filter
			list := func(_ context.Context, filter db.Filter) ([]db.ListedIssue, bool, error) {
				got = filter
				return nil, false, nil
			}
			w := httptest.NewRecorder()
			Handler(list).ServeHTTP(w, httptest.NewRequest("GET", test.address, nil))
			if w.Code != test.status {
				t.Fatalf("got status %d, want %d", w.Code, test.status)
			}
			if test.status == 200 && got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReplies(t *testing.T) {
	get := func(list Lister) string {
		w := httptest.NewRecorder()
		Handler(list).ServeHTTP(w, httptest.NewRequest("GET", "/api/issues", nil))
		return w.Body.String()
	}

	empty := get(func(context.Context, db.Filter) ([]db.ListedIssue, bool, error) { return nil, false, nil })
	if !strings.Contains(empty, `"issues":[]`) {
		t.Errorf("no issues must be an empty list, not null: %s", empty)
	}
	failed := get(func(context.Context, db.Filter) ([]db.ListedIssue, bool, error) {
		return nil, false, errors.New("password=secret")
	})
	if strings.Contains(failed, "secret") {
		t.Errorf("the reply shows an inner error: %s", failed)
	}
}
