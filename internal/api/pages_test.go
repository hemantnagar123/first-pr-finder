package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/web"
)

func open(h http.Handler, address string) (int, string) {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", address, nil))
	return w.Code, w.Body.String()
}

func TestLandingPages(t *testing.T) {
	var got db.Filter
	language := "C++"
	h := Handler(func(_ context.Context, filter db.Filter) ([]db.ListedIssue, error) {
		got = filter
		return []db.ListedIssue{{
			Title: `</script><script>alert("hi")</script>`, URL: "javascript:alert(1)", Status: "maybe taken",
			Reason: "someone asked for it", Project: "a/b", Language: &language, Labels: []string{}, Total: 21,
		}}, nil
	}, nil, web.Files, false)

	for address, want := range map[string]struct {
		languages []string
		event     string
		heading   string
	}{
		"/go":         {[]string{"Go"}, "", "Good first issues in Go nobody"},
		"/cpp":        {[]string{"C++"}, "", "Good first issues in C&#43;&#43; nobody"},
		"/javascript": {[]string{"JavaScript"}, "", "Good first issues in JavaScript nobody"},
		"/gsoc":       {db.Languages, db.GSoC, "Good first issues in GSoC"},
		"/lfx":        {db.Languages, db.LFX, "Good first issues in LFX"},
	} {
		status, page := open(h, address)
		if status != 200 || !strings.Contains(page, "<h1>"+want.heading) {
			t.Errorf("%s: got status %d, or not the heading %q", address, status, want.heading)
		}
		if !slices.Equal(got.Languages, want.languages) || got.Event != want.event || got.Page != 1 {
			t.Errorf("%s: asked for %+v", address, got)
		}
		if !strings.Contains(page, `<link rel="canonical" href="https://first-pr-finder.onrender.com`+address+`">`) {
			t.Errorf("%s: wrong canonical address", address)
		}
		if !strings.Contains(page, "Maybe taken</span>. Someone asked for it.") || !strings.Contains(page, `"has_more":true`) {
			t.Errorf("%s: the issue is missing", address)
		}
		// A stranger wrote the title, so it must stay plain text.
		if strings.Contains(page, "<script>alert") || strings.Contains(page, `href="javascript:`) {
			t.Errorf("%s: an issue can run code", address)
		}
	}

	if status, page := open(h, "/"); status != 200 || !strings.Contains(page, "<h1>Open-source issues") || strings.Contains(page, `id="first"`) || strings.Contains(page, " checked>") {
		t.Errorf("the main page must have no filter and no issues: status %d", status)
	}
	if status, _ := open(h, "/cobol"); status != 404 {
		t.Errorf("unknown page: got status %d", status)
	}
	if _, sitemap := open(h, "/sitemap.xml"); strings.Count(sitemap, "<loc>") != 1+len(db.Languages)+2 || !strings.Contains(sitemap, siteURL+"/cpp<") {
		t.Errorf("wrong sitemap: %s", sitemap)
	}
}

func TestLandingPageWithoutDatabase(t *testing.T) {
	h := Handler(func(context.Context, db.Filter) ([]db.ListedIssue, error) {
		return nil, errors.New("password=secret")
	}, nil, web.Files, false)
	status, page := open(h, "/go")
	if status != 503 || !strings.Contains(page, "<h1>Good first issues in Go") || strings.Contains(page, `id="first"`) || strings.Contains(page, "secret") {
		t.Errorf("got status %d and %s", status, page)
	}
}

func TestSavedPage(t *testing.T) {
	calls, fail := 0, false
	s := &savedPage{build: func(ctx context.Context) ([]byte, error) {
		calls++
		if fail || ctx.Err() != nil {
			return nil, errors.New("no database")
		}
		return []byte{byte(calls)}, nil
	}}
	gone, leave := context.WithCancel(context.Background())
	leave() // a visitor who left must not break the page for the others
	now := time.Now()
	check := func(what string, at time.Time, page byte, wantCalls int) {
		t.Helper()
		if got := s.get(gone, at); len(got) != 1 || got[0] != page || calls != wantCalls {
			t.Errorf("%s: got page %v after %d calls", what, got, calls)
		}
	}
	check("first visit", now, 1, 1)
	check("soon after", now.Add(keepPage-time.Second), 1, 1)
	fail = true
	check("database fails", now.Add(keepPage), 1, 2)
	check("right after the failure", now.Add(retryAfter/2), 1, 2)
	fail = false
	check("works again", now.Add(keepPage+retryAfter), 3, 3)
}
