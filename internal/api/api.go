// Package api answers the website's requests with JSON.
package api

import (
	"context"
	"encoding/json"
	"errors"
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
	maxSearch    = 100 // letters
	queryTimeout = 10 * time.Second
)

// Lister returns one page of issues and whether there are more.
type Lister func(context.Context, db.Filter) ([]db.ListedIssue, bool, error)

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
}

type issuePage struct {
	Issues  []issue `json:"issues"`
	Page    int     `json:"page"`
	HasMore bool    `json:"has_more"`
}

// Handler serves every address of the API.
func Handler(list Lister) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/issues", func(w http.ResponseWriter, r *http.Request) {
		listIssues(w, r, list)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})
	return mux
}

func listIssues(w http.ResponseWriter, r *http.Request, list Lister) {
	filter, err := parseFilter(r.URL.Query())
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	found, more, err := list(ctx, filter)
	if err != nil {
		// The details may name the database, so they go only to our log.
		log.Printf("list issues: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "could not load issues, try again"})
		return
	}

	page := issuePage{Issues: []issue{}, Page: filter.Page, HasMore: more}
	for _, i := range found {
		page.Issues = append(page.Issues, issue{
			Title: i.Title, URL: i.URL, Number: i.Number, Labels: i.Labels,
			Status: i.Status, Reason: i.Reason,
			CreatedAt: i.CreatedAt, CheckedAt: i.CheckedAt,
			Project: project{
				Name: i.Project, Language: i.Language, Stars: i.Stars, Rating: i.Rating,
				ReplyHours: i.ReplyHours, MergedPercent: i.MergedPercent,
			},
		})
	}
	reply(w, http.StatusOK, page)
}

// parseFilter reads ?q=&lang=&taken=&page=. All of them may be left out.
func parseFilter(query url.Values) (db.Filter, error) {
	filter := db.Filter{
		Search:   strings.TrimSpace(query.Get("q")),
		Language: strings.TrimSpace(query.Get("lang")),
		Page:     1,
	}
	for _, text := range []string{filter.Search, filter.Language} {
		if len([]rune(text)) > maxSearch {
			return filter, errors.New("q and lang can have at most 100 letters")
		}
		// Postgres refuses broken text and zero bytes.
		if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return filter, errors.New("q and lang must be plain text")
		}
	}
	if taken := query.Get("taken"); taken != "" {
		var err error
		if filter.Taken, err = strconv.ParseBool(taken); err != nil {
			return filter, errors.New("taken must be true or false")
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
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("send reply: %v", err)
	}
}
