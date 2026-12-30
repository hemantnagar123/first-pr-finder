package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLimitWait(t *testing.T) {
	now := time.Now()
	soon, past := now.Add(time.Minute), now.Add(-time.Minute)
	for name, test := range map[string]struct {
		limit limit
		waits bool
	}{
		"before the first answer": {limit{}, false},
		"enough left":             {limit{keepPoints, soon}, false},
		"nearly used up":          {limit{keepPoints - 1, soon}, true},
		"reset already":           {limit{0, past}, false},
	} {
		if waits := test.limit.wait(now) > 0; waits != test.waits {
			t.Errorf("%s: waits %v, want %v", name, waits, test.waits)
		}
	}
}

func TestRetry(t *testing.T) {
	client := New("token")
	for _, test := range []struct {
		name   string
		status int
		header map[string]string
		reply  string
		pause  time.Duration
		again  bool
	}{
		{"fine", 200, nil, `{"data": {}}`, 0, false},
		{"one item is missing", 200, nil, `{"data": {}, "errors": [{"type": "NOT_FOUND", "message": "Could not resolve"}]}`, 0, false},
		{"a title about the problem", 200, nil, `{"data": {"title": "RATE_LIMITED: Something went wrong, secondary rate limit"}}`, 0, false},
		{"GitHub's own error", 200, nil, `{"data": {"r0": null}, "errors": [{"type": "INTERNAL", "message": "Something went wrong while executing your query on 2026-12-29."}]}`, 15 * time.Second, true},
		{"GitHub's own error without a type", 200, nil, `{"data": null, "errors": [{"message": "Something went wrong while executing your query. This may be the result of a timeout"}]}`, 15 * time.Second, true},
		{"query is too big", 200, nil, `{"data": {}, "errors": [{"type": "RESOURCE_LIMITS_EXCEEDED", "message": "Resource limits for this query exceeded."}]}`, 0, false},
		{"mistake in the query", 200, nil, `{"errors": [{"message": "Field 'x' doesn't exist"}]}`, 0, false},
		{"answer was cut off", 200, nil, `{"data": {"r0": `, 15 * time.Second, true},
		{"limit used up", 200, map[string]string{"X-RateLimit-Remaining": "0"}, `{"errors": [{"type": "RATE_LIMITED"}]}`, 0, true},
		{"too fast, with status 200", 200, nil, `{"errors": [{"message": "You have exceeded a secondary rate limit"}]}`, 2 * time.Minute, true},
		{"server error", 500, nil, "", 15 * time.Second, true},
		{"busy", 502, nil, "<html>", 15 * time.Second, true},
		{"told how long to wait", 403, map[string]string{"Retry-After": "7"}, "", 7 * time.Second, true},
		{"too fast", 403, nil, "You have exceeded a secondary rate limit", 2 * time.Minute, true},
		{"not allowed", 403, nil, `{"message": "Resource not accessible"}`, 0, false},
		{"wrong token", 401, nil, `{"message": "Bad credentials"}`, 0, false},
	} {
		header := http.Header{}
		for name, value := range test.header {
			header.Set(name, value)
		}
		pause, problem := client.retry(test.status, header, []byte(test.reply), 2)
		if pause != test.pause || (problem != "") != test.again {
			t.Errorf("%s: got %v %q, want %v %v", test.name, pause, problem, test.pause, test.again)
		}
	}
}

// GitHub fails in three ways one after another and then works.
func TestSendTriesAgain(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		switch calls {
		case 1:
			io.WriteString(w, `{"data": null, "errors": [{"type": "INTERNAL", "message": "Something went wrong"}]}`)
		case 2:
			panic(http.ErrAbortHandler) // drops the connection
		case 3:
			w.WriteHeader(http.StatusBadGateway)
		default:
			io.WriteString(w, `{"data": {"fine": true}}`)
		}
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL
	client.firstPause = time.Millisecond

	var data struct{ Fine bool }
	if _, err := client.do(context.Background(), "query", nil, &data); err != nil || !data.Fine {
		t.Errorf("got %v and error %v", data, err)
	}
	if calls != maxTries {
		t.Errorf("GitHub got %d calls, want %d", calls, maxTries)
	}
}

// A problem that stays must come back as an error, after a few tries.
func TestSendGivesUp(t *testing.T) {
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		calls  int
		want   string
	}{
		"GitHub's own error": {func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"data": {"r0": null}, "errors": [{"type": "INTERNAL", "message": "Something went wrong"}]}`)
		}, maxTries, "INTERNAL"},
		"no connection": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, maxTries, "EOF"},
		"query is too big": {func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"data": {}, "errors": [{"type": "RESOURCE_LIMITS_EXCEEDED", "message": "too big"}]}`)
		}, 1, "RESOURCE_LIMITS_EXCEEDED"},
		"wrong token": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }, 1, "401"},
	} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			test.answer(w, r)
		}))
		client := New("token")
		client.URL = server.URL
		client.firstPause = time.Millisecond
		var data map[string]any
		_, err := client.do(context.Background(), "query", nil, &data)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), test.want) || calls != test.calls {
			t.Errorf("%s: got error %v after %d calls, want %q after %d", name, err, calls, test.want, test.calls)
		}
	}
}

// When the limit is nearly used up, a call must wait for the reset, and stop
// waiting when its time is up.
func TestSendWaits(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("X-RateLimit-Remaining", "3")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
		io.WriteString(w, `{"data": {}}`)
	}))
	defer server.Close()
	client := New("token")
	client.URL = server.URL

	if _, err := client.send(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.send(ctx, nil); err != context.DeadlineExceeded {
		t.Errorf("got error %v, want a deadline", err)
	}
	if calls != 1 {
		t.Errorf("GitHub got %d calls, want 1", calls)
	}
}
