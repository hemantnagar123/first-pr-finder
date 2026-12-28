package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	for _, test := range []struct {
		name       string
		status     int
		retryAfter string
		reply      string
		pause      time.Duration
		again      bool
	}{
		{"fine", 200, "", `{"data": {}}`, 0, false},
		{"limit used up", 200, "", `{"errors": [{"type": "RATE_LIMITED"}]}`, 0, true},
		{"busy", 502, "", "", 6 * time.Second, true},
		{"told how long to wait", 403, "7", "", 7 * time.Second, true},
		{"too fast", 403, "", "You have exceeded a secondary rate limit", 2 * time.Minute, true},
		{"not allowed", 403, "", "Resource not accessible", 0, false},
		{"wrong token", 401, "", "Bad credentials", 0, false},
	} {
		header := http.Header{}
		if test.retryAfter != "" {
			header.Set("Retry-After", test.retryAfter)
		}
		pause, again := retry(test.status, header, []byte(test.reply), 2)
		if pause != test.pause || again != test.again {
			t.Errorf("%s: got %v %v, want %v %v", test.name, pause, again, test.pause, test.again)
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
