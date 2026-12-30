package github

import (
	"bytes"
	"context"
	"encoding/json"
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
// GitHub has a problem, asks us to slow down, or cannot be reached.
func (c *Client) patiently(ctx context.Context, limit *limit, method, url string, body []byte) ([]byte, error) {
	for try := 1; ; try++ {
		if wait := limit.wait(time.Now()); wait > 0 {
			fmt.Printf("GitHub's hourly limit is nearly used up, waiting %s\n", wait.Round(time.Second))
			if err := sleep(ctx, wait); err != nil {
				return nil, err
			}
		}

		status, header, reply, err := c.request(ctx, method, url, body)
		var pause time.Duration
		var problem string // empty if trying again would not help
		if err != nil {
			if ctx.Err() != nil {
				return nil, err // our time is up
			}
			pause, problem = c.pause(try), err.Error()
		} else {
			limit.read(header)
			pause, problem = c.retry(status, header, reply, try)
		}

		if problem == "" || try == maxTries {
			if err == nil && status != http.StatusOK {
				err = fmt.Errorf("GitHub answered %d: %.500s", status, reply)
			}
			if err != nil {
				return nil, err
			}
			return reply, nil // it may still hold errors, which do looks for
		}
		fmt.Printf("%.200s, trying again in %s\n", problem, pause.Round(time.Second))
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

// pause is how long to wait before the next try: 5, 15 and 45 seconds. GitHub
// lowers our hourly limit for each query that takes too long, so we do not try
// often.
func (c *Client) pause(try int) time.Duration {
	pause := c.firstPause
	for range try - 1 {
		pause *= 3
	}
	return pause
}

// graphError is an error inside an answer. GraphQL reports most of them with
// status 200.
type graphError struct{ Type, Message string }

// retry says what went wrong if the same query can work later, and how long to
// wait before that. Otherwise the problem is empty.
func (c *Client) retry(status int, header http.Header, reply []byte, try int) (pause time.Duration, problem string) {
	if status == http.StatusOK && !json.Valid(reply) {
		return c.pause(try), "GitHub's answer was cut off"
	}
	var answer struct{ Errors []graphError }
	json.Unmarshal(reply, &answer) // without errors, there is nothing to find

	limited := status == http.StatusTooManyRequests ||
		status == http.StatusForbidden && (header.Get("Retry-After") != "" || mentionsLimit(string(reply)))
	broken := status >= 500
	for _, e := range answer.Errors {
		limited = limited || e.Type == "RATE_LIMITED" || e.Type == "RATE_LIMIT" || mentionsLimit(e.Message)
		broken = broken || e.Type == "INTERNAL" ||
			strings.Contains(e.Message, "Something went wrong") ||
			strings.Contains(e.Message, "couldn't respond to your request in time")
	}

	// GitHub's guide asks for these waits.
	if limited {
		if seconds, err := strconv.Atoi(header.Get("Retry-After")); err == nil {
			return time.Duration(seconds) * time.Second, "GitHub asks us to slow down"
		}
		if header.Get("X-RateLimit-Remaining") == "0" {
			return 0, "GitHub's hourly limit is used up" // the next try waits until it resets
		}
		return time.Minute << (try - 1), "GitHub asks us to slow down"
	}
	if broken {
		if len(answer.Errors) > 0 {
			return c.pause(try), "GitHub error " + answer.Errors[0].Type + ": " + answer.Errors[0].Message
		}
		return c.pause(try), fmt.Sprintf("GitHub answered %d", status)
	}
	return 0, ""
}

func mentionsLimit(text string) bool {
	return strings.Contains(strings.ToLower(text), "rate limit")
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
