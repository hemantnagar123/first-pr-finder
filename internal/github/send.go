package github

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// keepPoints is how much of GitHub's hourly limit we leave unused, so that
	// one more call never goes over it.
	keepPoints = 200

	maxTries = 4
)

// limit is what GitHub last told us about our hourly limit.
type limit struct {
	left   int
	resets time.Time // zero before the first answer
}

func (l *limit) read(h http.Header) {
	left, err1 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	resets, err2 := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err1 == nil && err2 == nil {
		l.left, l.resets = left, time.Unix(resets, 0)
	}
}

// wait says how long to wait before the next call.
func (l *limit) wait(now time.Time) time.Duration {
	if l.left >= keepPoints || !l.resets.After(now) {
		return 0
	}
	return l.resets.Sub(now) + 5*time.Second // our clock may be a little ahead
}

// send posts a query and returns GitHub's answer.
func (c *Client) send(ctx context.Context, body []byte) ([]byte, error) {
	return c.patiently(ctx, &c.limit, http.MethodPost, c.URL, body)
}

// get reads an address of GitHub's REST API, such as /repos/gin-gonic/gin. We
// use it only where GraphQL is too slow. It has an hourly limit of its own.
func (c *Client) get(ctx context.Context, address string) ([]byte, error) {
	return c.patiently(ctx, &c.restLimit, http.MethodGet, strings.TrimSuffix(c.URL, "/graphql")+address, nil)
}

// patiently waits when the hourly limit is nearly used up. It tries again if
// GitHub is busy or asks us to slow down.
func (c *Client) patiently(ctx context.Context, limit *limit, method, url string, body []byte) ([]byte, error) {
	for try := 1; ; try++ {
		if wait := limit.wait(time.Now()); wait > 0 {
			fmt.Printf("GitHub's hourly limit is nearly used up, waiting %s\n", wait.Round(time.Second))
			if err := sleep(ctx, wait); err != nil {
				return nil, err
			}
		}

		status, header, reply, err := c.request(ctx, method, url, body)
		if err != nil {
			return nil, err
		}
		limit.read(header)

		pause, again := retry(status, header, reply, try)
		if !again && status == http.StatusOK {
			return reply, nil
		}
		if !again || try == maxTries {
			return nil, fmt.Errorf("GitHub answered %d: %.500s", status, reply)
		}
		if err := sleep(ctx, pause); err != nil {
			return nil, err
		}
	}
}

func (c *Client) request(ctx context.Context, method, url string, body []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "first-pr-finder")

	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("read GitHub's answer: %w", err)
	}
	return res.StatusCode, res.Header, reply, nil
}

// retry says whether to send the query again, and how long to wait first.
func retry(status int, header http.Header, reply []byte, try int) (pause time.Duration, again bool) {
	// Another program with the same token used up the limit. The next try waits
	// until it resets.
	if status == http.StatusOK {
		start := string(reply[:min(len(reply), 1000)])
		return 0, strings.Contains(start, `"RATE_LIMITED"`) || strings.Contains(start, `"RATE_LIMIT"`)
	}

	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return time.Duration(try) * 3 * time.Second, true
	case http.StatusForbidden, http.StatusTooManyRequests:
		if seconds, err := strconv.Atoi(header.Get("Retry-After")); err == nil {
			return time.Duration(seconds) * time.Second, true
		}
		if status == http.StatusTooManyRequests || bytes.Contains(bytes.ToLower(reply), []byte("rate limit")) {
			return time.Minute << (try - 1), true // what GitHub's guide asks for
		}
	}
	return 0, false
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
