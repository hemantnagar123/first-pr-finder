// Package gsoc reads which organisations took part in Google Summer of Code.
package gsoc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// FirstYear is the oldest list that Google has in this form.
const FirstYear = 2022

type organisation struct {
	SourceCode string `json:"source_code"` // an address, or empty
}

// Members returns the GitHub accounts of the organisations of one year, such as
// "apache", or a single project, such as "netflix/metaflow". It is empty if
// Google has not chosen the organisations yet.
func Members(ctx context.Context, year int) ([]string, error) {
	address := fmt.Sprintf("https://summerofcode.withgoogle.com/api/program/%d/organizations/", year)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "first-pr-finder")
	client := http.Client{Timeout: 30 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Google answered %s", res.Status)
	}
	var organisations []organisation
	if err := json.NewDecoder(res.Body).Decode(&organisations); err != nil {
		return nil, fmt.Errorf("read Google's list: %w", err)
	}

	found := members(organisations)
	if len(found) == 0 && len(organisations) > 0 {
		return nil, errors.New("no organisation has a GitHub address, so the list may have changed")
	}
	return found, nil
}

// companies have many projects that have nothing to do with the event, so for
// them only the project in the address counts.
var companies = []string{"google", "intel", "jetbrains", "netflix", "rapid7"}

var account = regexp.MustCompile(`(?i)^https?://(?:www\.)?github\.com/(?:orgs/)?([a-z0-9-]+)(?:/([\w.-]+))?`)

func members(organisations []organisation) []string {
	var found []string
	for _, o := range organisations {
		m := account.FindStringSubmatch(strings.ToLower(strings.TrimSpace(o.SourceCode)))
		if m == nil || m[1] == "search" { // one links to a search on GitHub
			continue
		}
		name := m[1]
		if slices.Contains(companies, name) {
			if m[2] == "" {
				continue
			}
			name += "/" + strings.TrimSuffix(m[2], ".git")
		}
		found = append(found, name)
	}
	slices.Sort(found)
	return slices.Compact(found)
}
