package api

import (
	"context"
	"errors"
	"html"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/web"
)

func TestListIssues(t *testing.T) {
	tests := []struct {
		name, address string
		status        int
		want          db.Filter // checked when the status is 200
	}{
		{"no filters", "/api/issues", 200, db.Filter{Languages: db.Languages, Page: 1}},
		{"all filters", "/api/issues?q=+docs+&lang=go&size=medium&days=90&event=gsoc&good=true&unclaimed=true&taken=true&page=3", 200,
			db.Filter{Search: "docs", Languages: []string{"go"}, MinStars: 500, MaxStars: 4999, MaxAgeDays: 90, Event: "gsoc",
				Good: true, Unclaimed: true, Taken: true, Page: 3}},
		{"several languages", "/api/issues?lang=python&lang=&lang=+C%2B%2B+", 200, db.Filter{Languages: []string{"python", "C++"}, Page: 1}},
		{"too many languages", "/api/issues?" + strings.Repeat("lang=go&", 21), 400, db.Filter{}},
		{"empty filters", "/api/issues?q=&lang=&size=&days=&event=&good=&unclaimed=&taken=&page=", 200, db.Filter{Languages: db.Languages, Page: 1}},
		{"page zero", "/api/issues?page=0", 400, db.Filter{}},
		{"page too high", "/api/issues?page=1001", 400, db.Filter{}},
		{"page not a number", "/api/issues?page=two", 400, db.Filter{}},
		{"taken not a yes or no", "/api/issues?taken=maybe", 400, db.Filter{}},
		{"large has no upper limit", "/api/issues?size=large", 200, db.Filter{Languages: db.Languages, MinStars: 5000, Page: 1}},
		{"unknown size", "/api/issues?size=huge", 400, db.Filter{}},
		{"unknown event", "/api/issues?event=party", 400, db.Filter{}},
		{"no days", "/api/issues?days=0", 400, db.Filter{}},
		{"too many days", "/api/issues?days=99999999999", 400, db.Filter{}},
		{"good not a yes or no", "/api/issues?good=very", 400, db.Filter{}},
		{"long search", "/api/issues?q=" + strings.Repeat("a", 101), 400, db.Filter{}},
		{"zero byte", "/api/issues?q=%00", 400, db.Filter{}},
		{"broken text", "/api/issues?lang=%ff", 400, db.Filter{}},
		{"unknown address", "/api/nothing", 404, db.Filter{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got db.Filter
			list := func(_ context.Context, filter db.Filter) ([]db.ListedIssue, error) {
				got = filter
				return nil, nil
			}
			w := httptest.NewRecorder()
			Handler(list, nil, web.Files, false).ServeHTTP(w, httptest.NewRequest("GET", test.address, nil))
			if w.Code != test.status {
				t.Fatalf("got status %d, want %d", w.Code, test.status)
			}
			if test.status == 200 && !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReplies(t *testing.T) {
	get := func(list Lister) string {
		w := httptest.NewRecorder()
		Handler(list, nil, web.Files, false).ServeHTTP(w, httptest.NewRequest("GET", "/api/issues", nil))
		return w.Body.String()
	}

	empty := get(func(context.Context, db.Filter) ([]db.ListedIssue, error) { return nil, nil })
	if !strings.Contains(empty, `"issues":[]`) {
		t.Errorf("no issues must be an empty list, not null: %s", empty)
	}
	failed := get(func(context.Context, db.Filter) ([]db.ListedIssue, error) {
		return nil, errors.New("password=secret")
	})
	if strings.Contains(failed, "secret") {
		t.Errorf("the reply shows an inner error: %s", failed)
	}
}

func TestHasMore(t *testing.T) {
	for total, want := range map[int]string{20: `"has_more":false`, 21: `"has_more":true`} {
		list := func(context.Context, db.Filter) ([]db.ListedIssue, error) {
			return []db.ListedIssue{{Total: total}}, nil
		}
		w := httptest.NewRecorder()
		Handler(list, nil, web.Files, false).ServeHTTP(w, httptest.NewRequest("GET", "/api/issues", nil))
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("total %d: want %s in %s", total, want, w.Body)
		}
	}
}

func TestWebsite(t *testing.T) {
	for address, kind := range map[string]string{
		"/": "text/html", "/support": "text/html", "/sitemap.xml": "text/xml", "/style.css": "text/css", "/app.js": "text/javascript", "/favicon.svg": "image/svg+xml", "/favicon.png": "image/png",
	} {
		w := httptest.NewRecorder()
		Handler(nil, nil, web.Files, false).ServeHTTP(w, httptest.NewRequest("GET", address, nil))
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), kind) {
			t.Errorf("%s: got status %d and type %q", address, w.Code, w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no security policy", address)
		}
		outside := strings.Contains(w.Header().Get("Content-Security-Policy"), "razorpay")
		if outside != (address == "/support") {
			t.Errorf("%s: lets in Razorpay's code: %v", address, outside)
		}
	}
}

// Every language must have its button, with exactly the name that the filter uses.
func TestLanguageButtons(t *testing.T) {
	_, page := open(Handler(nil, nil, web.Files, false), "/")
	var got []string
	for _, m := range regexp.MustCompile(`name="lang" value="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		got = append(got, html.UnescapeString(m[1]))
	}
	if !reflect.DeepEqual(got, db.Languages) {
		t.Errorf("the page offers %q, but the list is %q", got, db.Languages)
	}
}
