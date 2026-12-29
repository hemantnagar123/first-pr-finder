package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hemantnagar123/first-pr-finder/internal/ask"
	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

const (
	maxQuestion = 300 // letters
	cookieName  = "visitor"
)

// Asker answers questions about a project. It is an ask.Service, except in tests.
type Asker interface {
	Ask(ctx context.Context, visitor ask.Visitor, project, question string) (ask.Reply, error)
	Left(ctx context.Context, visitor ask.Visitor) (ask.Left, error)
}

func answersLeft(w http.ResponseWriter, r *http.Request, asker Asker, behindCloudflare bool) {
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	left, err := asker.Left(ctx, visitor(w, r, behindCloudflare))
	if err != nil {
		log.Printf("answers left: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "could not count the answers left"})
		return
	}
	reply(w, http.StatusOK, left)
}

func answerQuestion(w http.ResponseWriter, r *http.Request, asker Asker, behindCloudflare bool) {
	var body struct{ Project, Question string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "send a project and a question as JSON"})
		return
	}
	question := strings.TrimSpace(body.Question)
	if question == "" || utf8.RuneCountInString(question) > maxQuestion {
		reply(w, http.StatusBadRequest, map[string]string{"error": "the question must have 1 to 300 letters"})
		return
	}
	// Postgres refuses zero bytes. The JSON reader already repaired broken text.
	if strings.ContainsRune(question+body.Project, 0) {
		reply(w, http.StatusBadRequest, map[string]string{"error": "the question must be plain text"})
		return
	}

	answer, err := asker.Ask(r.Context(), visitor(w, r, behindCloudflare), body.Project, question)
	if errors.Is(err, db.ErrNoDocs) {
		reply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		log.Printf("answer question: %v", err)
		reply(w, http.StatusInternalServerError, map[string]string{"error": "could not answer, try again"})
		return
	}
	reply(w, http.StatusOK, answer)
}

var browserID = regexp.MustCompile(`^[A-Z2-7]{26}$`) // what rand.Text makes

// visitor says who asks, and gives a new browser its cookie. Deleting the cookie
// gives new answers, but the network's limit stays.
func visitor(w http.ResponseWriter, r *http.Request, behindCloudflare bool) ask.Visitor {
	v := ask.Visitor{Network: network(r, behindCloudflare)}
	if cookie, err := r.Cookie(cookieName); err == nil && browserID.MatchString(cookie.Value) {
		v.Browser = cookie.Value
		return v
	}
	v.Browser = rand.Text()
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: v.Browser, Path: "/api/", HttpOnly: true,
		Secure: behindCloudflare, SameSite: http.SameSiteStrictMode,
		MaxAge: int((48 * time.Hour).Seconds()), // counts start again every day
	})
	return v
}

// network returns the visitor's IP address. Our host sits behind Cloudflare, which
// always writes CF-Connecting-IP itself. X-Forwarded-For can be made up by the
// visitor. Nobody has a single IPv6 address, so there we take the network's part.
func network(r *http.Request, behindCloudflare bool) string {
	text, _, _ := net.SplitHostPort(r.RemoteAddr)
	if header := r.Header.Get("CF-Connecting-IP"); behindCloudflare && header != "" {
		text = header
	}
	ip, err := netip.ParseAddr(text)
	if err != nil {
		return "unknown"
	}
	if ip = ip.Unmap(); ip.Is6() {
		if prefix, err := ip.WithZone("").Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return ip.String()
}
