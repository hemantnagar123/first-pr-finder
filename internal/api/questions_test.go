package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hemantnagar123/first-pr-finder/internal/ask"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/web"
)

type fakeAsker struct {
	visitor ask.Visitor
	asked   bool
}

func (f *fakeAsker) Ask(_ context.Context, v ask.Visitor, project, _ string) (ask.Reply, error) {
	f.visitor, f.asked = v, true
	switch project {
	case "a/unknown":
		return ask.Reply{}, db.ErrNoDocs
	case "a/broken":
		return ask.Reply{}, errors.New("password=secret")
	}
	return ask.Reply{Status: ask.NotFound}, nil
}

func (f *fakeAsker) Left(_ context.Context, v ask.Visitor) (ask.Left, error) {
	f.visitor = v
	return ask.Left{You: 10}, nil
}

func TestQuestions(t *testing.T) {
	for _, test := range []struct {
		name, body, origin string
		status             int
	}{
		{"fine", `{"project":"a/b","question":"how?"}`, "", 200},
		{"from our page", `{"project":"a/b","question":"how?"}`, "same-origin", 200},
		{"from another website", `{"project":"a/b","question":"how?"}`, "cross-site", 403},
		{"no docs", `{"project":"a/unknown","question":"how?"}`, "", 404},
		{"our mistake", `{"project":"a/broken","question":"how?"}`, "", 500},
		{"no question", `{"project":"a/b","question":"  "}`, "", 400},
		{"long question", `{"project":"a/b","question":"` + strings.Repeat("ä", 301) + `"}`, "", 400},
		{"longest question", `{"project":"a/b","question":"` + strings.Repeat("ä", 300) + `"}`, "", 200},
		{"zero byte", `{"project":"a/b","question":"a\u0000b"}`, "", 400},
		{"not JSON", `how?`, "", 400},
		{"huge", `{"question":"` + strings.Repeat("a", 9000) + `"}`, "", 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/questions", strings.NewReader(test.body))
			if test.origin != "" {
				r.Header.Set("Sec-Fetch-Site", test.origin)
			}
			asker, w := &fakeAsker{}, httptest.NewRecorder()
			Handler(nil, asker, web.Files, false).ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("got status %d, want %d", w.Code, test.status)
			}
			if asker.asked != (test.status == 200 || test.status == 404 || test.status == 500) {
				t.Error("a bad request must not use an answer")
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Errorf("the reply shows an inner error: %s", w.Body)
			}
		})
	}
}

func TestVisitor(t *testing.T) {
	ask := func(cookie, header, address string, behindCloudflare bool) (*fakeAsker, *httptest.ResponseRecorder) {
		r := httptest.NewRequest("GET", "/api/answers-left", nil)
		r.RemoteAddr = address
		if header != "" {
			r.Header.Set("CF-Connecting-IP", header)
			r.Header.Set("X-Forwarded-For", "198.51.100.9")
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		asker, w := &fakeAsker{}, httptest.NewRecorder()
		Handler(nil, asker, web.Files, behindCloudflare).ServeHTTP(w, r)
		return asker, w
	}

	first, w := ask("", "", "192.0.2.1:1234", true)
	cookie := w.Header().Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(cookie, want) {
			t.Errorf("cookie without %s: %s", want, cookie)
		}
	}
	again, w := ask(strings.Split(cookie, ";")[0], "", "192.0.2.1:1234", true)
	if again.visitor != first.visitor || w.Header().Get("Set-Cookie") != "" {
		t.Error("the same browser must stay the same visitor")
	}
	if odd, _ := ask("visitor=mine", "", "192.0.2.1:1234", true); odd.visitor.Browser == "mine" {
		t.Error("a cookie that we did not make must not count")
	}

	for _, test := range []struct {
		name, header, address string
		behindCloudflare      bool
		want                  string
	}{
		{"direct", "", "192.0.2.1:1234", false, "192.0.2.1"},
		{"made-up header", "203.0.113.5", "192.0.2.1:1234", false, "192.0.2.1"},
		{"behind Cloudflare", "203.0.113.5", "10.0.0.1:1234", true, "203.0.113.5"},
		{"IPv6 network", "2001:db8:1:2:3:4:5:6", "10.0.0.1:1234", true, "2001:db8:1:2::/64"},
		{"IPv4 as IPv6", "", "[::ffff:192.0.2.1]:1234", false, "192.0.2.1"},
	} {
		if got, _ := ask("", test.header, test.address, test.behindCloudflare); got.visitor.Network != test.want {
			t.Errorf("%s: got %s, want %s", test.name, got.visitor.Network, test.want)
		}
	}
}
