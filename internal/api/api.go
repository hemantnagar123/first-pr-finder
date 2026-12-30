// Package api serves the website and answers its requests with JSON.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

const (
	maxPage      = 1000
	maxSearch    = 100   // letters
	maxAge       = 36500 // days
	queryTimeout = 10 * time.Second

	// maxLanguages is how many languages a request can name.
	maxLanguages = 20
)

// sizes are the same star groups that the collector uses.
var sizes = map[string]struct{ min, max int }{
	"small":  {0, 499},
	"medium": {500, 4999},
	"large":  {5000, 0}, // no upper limit
}

// Lister returns one page of issues.
type Lister func(context.Context, db.Filter) ([]db.ListedIssue, error)

type issue struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Number    int       `json:"number"`
	Labels    []string  `json:"labels"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	CheckedAt time.Time `json:"checked_at"`
	Project   project   `json:"project"`
}

type project struct {
	Name          string   `json:"name"`
	Language      *string  `json:"language"`
	Stars         int      `json:"stars"`
	Rating        string   `json:"rating"`
	ReplyHours    *float64 `json:"reply_hours"`
	MergedPercent *int     `json:"merged_percent"`
	BotFirst      bool     `json:"bot_first"`
	GSoCYears     []int    `json:"gsoc_years"` // its organisation took part
	LFXYears      []int    `json:"lfx_years"`
	CanAsk        bool     `json:"can_ask"`
}

type issuePage struct {
	Issues  []issue `json:"issues"`
	Page    int     `json:"page"`
	Total   int     `json:"total"` // 0 on a page after the last one
	HasMore bool    `json:"has_more"`
}

// Handler serves the API, and the website's files on every other address.
// BehindCloudflare says whether we can believe Cloudflare's headers.
func Handler(list Lister, asker Asker, website fs.FS, behindCloudflare bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/issues", func(w http.ResponseWriter, r *http.Request) {
		listIssues(w, r, list)
	})
	mux.HandleFunc("GET /api/answers-left", func(w http.ResponseWriter, r *http.Request) {
		answersLeft(w, r, asker, behindCloudflare)
	})
	mux.HandleFunc("POST /api/questions", func(w http.ResponseWriter, r *http.Request) {
		answerQuestion(w, r, asker, behindCloudflare)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /support", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", supportPolicy)
		http.ServeFileFS(w, r, website, "support.html")
	})
	addPages(mux, website, list)
	mux.Handle("GET /", http.FileServerFS(website))
	// Other websites must not use up a visitor's answers.
	return secure(http.NewCrossOriginProtection().Handler(mux))
}

// supportPolicy also lets in what Razorpay's payment button needs. Only the
// support page has it, so that outside code never runs next to the issue list.
// The button works without Razorpay's analytics and font, so those stay blocked.
const supportPolicy = "default-src 'self'; " +
	"script-src 'unsafe-eval' https://checkout.razorpay.com https://cdn.razorpay.com/static/assets/; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://*.razorpay.com; " +
	"connect-src https://*.razorpay.com; " +
	"frame-src https://razorpay.com https://*.razorpay.com; " +
	"base-uri 'none'; form-action 'self' https://api.razorpay.com; frame-ancestors 'none'"

// pagePolicy lets pages load only our own files and Cloudflare's visit counter, so
// that even if a stranger's text got into a page as code, the browser would refuse
// to run it.
const pagePolicy = "default-src 'self'; " +
	"script-src 'self' https://static.cloudflareinsights.com/beacon.min.js; " +
	"connect-src 'self' https://cloudflareinsights.com/cdn-cgi/rum; " +
	"img-src 'self' data:; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// secure adds the security rules to every answer.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", pagePolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func listIssues(w http.ResponseWriter, r *http.Request, list Lister) {
	filter, err := parseFilter(r.URL.Query())
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	found, err := list(ctx, filter)
	if err != nil {
		// The details may name the database, so they go only to our log.
		log.Printf("list issues: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "could not load issues, try again"})
		return
	}

	reply(w, http.StatusOK, toPage(found, filter.Page))
}

func toPage(found []db.ListedIssue, number int) issuePage {
	page := issuePage{Issues: []issue{}, Page: number}
	if len(found) > 0 {
		page.Total = found[0].Total
		page.HasMore = page.Total > number*db.PageSize
	}
	for _, i := range found {
		page.Issues = append(page.Issues, issue{
			Title: i.Title, URL: i.URL, Number: i.Number, Labels: i.Labels,
			Status: i.Status, Reason: i.Reason,
			CreatedAt: i.CreatedAt, CheckedAt: i.CheckedAt,
			Project: project{
				Name: i.Project, Language: i.Language, Stars: i.Stars, Rating: i.Rating,
				ReplyHours: i.ReplyHours, MergedPercent: i.MergedPercent, BotFirst: i.BotFirst,
				GSoCYears: i.GSoCYears, LFXYears: i.LFXYears, CanAsk: i.CanAsk,
			},
		})
	}
	return page
}

// parseFilter reads ?q=&lang=&size=&days=&event=&good=&unclaimed=&taken=&page=.
// All of them may be left out, and lang may come several times.
func parseFilter(query url.Values) (db.Filter, error) {
	filter := db.Filter{
		Search: strings.TrimSpace(query.Get("q")),
		Page:   1,
	}
	for _, language := range query["lang"] {
		if language = strings.TrimSpace(language); language != "" {
			filter.Languages = append(filter.Languages, language)
		}
	}
	if len(filter.Languages) > maxLanguages {
		return filter, errors.New("lang can come at most 20 times")
	}
	if len(filter.Languages) == 0 {
		filter.Languages = db.Languages
	}
	for _, text := range append([]string{filter.Search}, filter.Languages...) {
		if len([]rune(text)) > maxSearch {
			return filter, errors.New("q and lang can have at most 100 letters")
		}
		// Postgres refuses broken text and zero bytes.
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return filter, errors.New("q and lang must be plain text")
		}
	}
	if name := query.Get("size"); name != "" {
		size, ok := sizes[name]
		if !ok {
			return filter, errors.New("size must be small, medium or large")
		}
		filter.MinStars, filter.MaxStars = size.min, size.max
	}
	switch event := query.Get("event"); event {
	case "", db.GSoC, db.LFX:
		filter.Event = event
	default:
		return filter, errors.New("event must be gsoc or lfx")
	}
	if days := query.Get("days"); days != "" {
		var err error
		if filter.MaxAgeDays, err = strconv.Atoi(days); err != nil || filter.MaxAgeDays < 1 || filter.MaxAgeDays > maxAge {
			return filter, errors.New("days must be a number from 1 to 36500")
		}
	}
	for name, value := range map[string]*bool{
		"good": &filter.Good, "unclaimed": &filter.Unclaimed, "taken": &filter.Taken,
	} {
		if text := query.Get(name); text != "" {
			var err error
			if *value, err = strconv.ParseBool(text); err != nil {
				return filter, errors.New(name + " must be true or false")
			}
		}
	}
	if page := query.Get("page"); page != "" {
		var err error
		if filter.Page, err = strconv.Atoi(page); err != nil || filter.Page < 1 || filter.Page > maxPage {
			return filter, errors.New("page must be a number from 1 to 1000")
		}
	}
	return filter, nil
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("send reply: %v", err)
	}
}
