package github

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The Linux Foundation keeps a folder for each year, with a folder for each term.
const lfxQuery = `
query {
  repository(owner: "cncf", name: "mentoring") {
    object(expression: "HEAD:programs/lfx-mentorship") { ... on Tree { entries {
      name
      object { ... on Tree { entries {
        object { ... on Tree { entries {
          name
          object { ... on Blob { text } }
        } } }
      } } }
    } } }
  }
}`

type lfxYear struct {
	Name   string // such as "2026"
	Object struct {
		Entries []struct { // the terms
			Object struct {
				Entries []struct { // the files
					Name   string
					Object struct{ Text string }
				}
			}
		}
	}
}

// LFXProjects returns the cloud projects that took part in LFX Mentorship by
// year, such as "helm/helm". Other parts of the Linux Foundation have no list
// that we can read.
func (c *Client) LFXProjects(ctx context.Context) (map[int][]string, error) {
	var data struct {
		Repository struct {
			Object struct{ Entries []lfxYear }
		}
	}
	if _, err := c.do(ctx, lfxQuery, nil, &data); err != nil {
		return nil, fmt.Errorf("get LFX projects: %w", err)
	}
	projects := lfxProjects(data.Repository.Object.Entries)
	if len(projects) == 0 {
		return nil, errors.New("found no LFX projects, so the folder may have changed")
	}
	return projects, nil
}

// lfxFiles hold the accepted projects. The files next to them hold ideas, and
// some of those never happened.
var lfxFiles = []string{"README.md", "selected_projects.md"}

// Each accepted project links to the issue about its work.
var lfxIssue = regexp.MustCompile(`(?i)github\.com/([\w.-]+/[\w.-]+)/(?:issues|pull|discussions)/\d+`)

func lfxProjects(years []lfxYear) map[int][]string {
	projects := map[int][]string{}
	for _, y := range years {
		year, err := strconv.Atoi(y.Name)
		if err != nil {
			continue // not a year
		}
		var found []string
		for _, term := range y.Object.Entries {
			for _, file := range term.Object.Entries {
				if !slices.Contains(lfxFiles, file.Name) {
					continue
				}
				for _, m := range lfxIssue.FindAllStringSubmatch(file.Object.Text, -1) {
					// The list's own project is where people ask to take part.
					if name := strings.ToLower(m[1]); name != "cncf/mentoring" {
						found = append(found, name)
					}
				}
			}
		}
		if len(found) > 0 {
			slices.Sort(found)
			projects[year] = slices.Compact(found)
		}
	}
	return projects
}
