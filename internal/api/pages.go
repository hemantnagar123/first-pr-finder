package api

import (
	"bytes"
	"context"
	"encoding/xml"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

const (
	siteURL = "https://first-pr-finder.onrender.com"

	keepPage   = 10 * time.Minute // new data comes only every few hours
	retryAfter = 30 * time.Second // after the database failed
)

// landing is a page with its own address: the main page, or the issues of one
// language or event. The fields are for the template index.html.
type landing struct {
	Path        string
	Name        string // in links to it
	Title       string
	Heading     string
	Description string
	Note        string

	Language string // the filter that is switched on
	Event    string
}

var home = landing{
	Path:        "/",
	Title:       "First PR Finder: good first issues nobody has taken",
	Heading:     "Open-source issues nobody has taken yet",
	Description: "Good first issues that are really free to work on, in projects that reply to newcomers.",
}

var languagePages, eventPages = landings()

func landings() (languages, events []landing) {
	for _, name := range db.Languages {
		about := name
		if name == "Go" {
			about = "Go (Golang)" // people search for both
		}
		languages = append(languages, landing{
			Path: "/" + strings.ReplaceAll(strings.ToLower(name), "+", "p"), Name: name, Language: name,
			Title:       "Good first issues in " + name + " nobody has taken | First PR Finder",
			Heading:     "Good first issues in " + name + " nobody has taken yet",
			Description: "Beginner issues in " + about + " projects that are really free to work on, with how fast each team replies to newcomers.",
		})
	}
	events = []landing{{
		Path: "/gsoc", Name: "GSoC organisations", Event: db.GSoC,
		Title:       "Good first issues in GSoC organisations | First PR Finder",
		Heading:     "Good first issues in GSoC organisations",
		Description: "Beginner issues nobody has taken, in organisations that took part in Google Summer of Code. Get to know a project before you apply.",
		Note:        "These organisations took part in Google Summer of Code in 2022 or later. The issues are ordinary ones, not official GSoC tasks.",
	}, {
		Path: "/lfx", Name: "LFX projects", Event: db.LFX,
		Title:       "Good first issues in LFX Mentorship projects | First PR Finder",
		Heading:     "Good first issues in LFX Mentorship projects",
		Description: "Beginner issues nobody has taken, in CNCF projects that took part in LFX Mentorship. Get to know a project before you apply.",
		Note:        "These CNCF projects took part in LFX Mentorship in 2020 or later. The issues are ordinary ones, not official LFX tasks.",
	}}
	return languages, events
}

// view is what the template gets.
type view struct {
	landing
	Site      string
	Home      landing
	Languages []landing
	Events    []landing
	First     *issuePage // nil on the main page, or if the database failed
}

// addPages serves the main page, the landing pages and the list of them for
// search engines.
func addPages(mux *http.ServeMux, website fs.FS, list Lister) {
	index := template.Must(template.New("index.html").Funcs(template.FuncMap{"capital": capital}).ParseFS(website, "index.html"))
	render := func(l landing, first *issuePage) []byte {
		var page bytes.Buffer
		if err := index.Execute(&page, view{l, siteURL, home, languagePages, eventPages, first}); err != nil {
			log.Printf("build page %s: %v", l.Path, err)
		}
		return page.Bytes()
	}

	main := render(home, nil)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { sendPage(w, http.StatusOK, main) })

	addresses := []string{siteURL + home.Path}
	for _, pages := range [][]landing{languagePages, eventPages} {
		for _, l := range pages {
			addresses = append(addresses, siteURL+l.Path)
			empty := render(l, nil)
			saved := &savedPage{build: func(ctx context.Context) ([]byte, error) {
				filter := db.Filter{Languages: db.Languages, Event: l.Event, Page: 1}
				if l.Language != "" {
					filter.Languages = []string{l.Language}
				}
				found, err := list(ctx, filter)
				if err != nil {
					return nil, err
				}
				first := toPage(found, 1)
				return render(l, &first), nil
			}}
			mux.HandleFunc("GET "+l.Path, func(w http.ResponseWriter, r *http.Request) {
				page := saved.get(r.Context(), time.Now())
				if page == nil {
					// The page's JavaScript tries again, and search engines come back later.
					sendPage(w, http.StatusServiceUnavailable, empty)
					return
				}
				sendPage(w, http.StatusOK, page)
			})
		}
	}

	sitemap := buildSitemap(addresses)
	mux.HandleFunc("GET /sitemap.xml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.Write(sitemap)
	})
}

// savedPage keeps a finished page for a while, so that many visits cost one
// query.
type savedPage struct {
	build func(context.Context) ([]byte, error)

	mu    sync.Mutex // held while building, so that only one visit asks the database
	page  []byte
	until time.Time
}

// get returns nil if there is no page yet and the database failed. If it fails
// later, the old page stays.
func (s *savedPage) get(ctx context.Context, now time.Time) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Before(s.until) {
		return s.page
	}
	// Others wait for this page too, so it must not stop if this visitor leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	page, err := s.build(ctx)
	if err != nil {
		log.Printf("list issues for a page: %v", err)
		s.until = time.Now().Add(retryAfter)
		return s.page
	}
	s.page, s.until = page, now.Add(keepPage)
	return page
}

func sendPage(w http.ResponseWriter, status int, page []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(page)
}

func buildSitemap(addresses []string) []byte {
	type entry struct {
		Address string `xml:"loc"`
	}
	sitemap := struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []entry  `xml:"url"`
	}{}
	for _, address := range addresses {
		sitemap.URLs = append(sitemap.URLs, entry{address})
	}
	text, err := xml.MarshalIndent(sitemap, "", "  ")
	if err != nil {
		panic(err) // only possible if the types above are wrong
	}
	return append([]byte(xml.Header), text...)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
