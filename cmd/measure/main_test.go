package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
	"github.com/hemantnagar123/first-pr-finder/internal/github"
	"github.com/hemantnagar123/first-pr-finder/internal/rating"
)

func TestMeasure(t *testing.T) {
	for name, test := range map[string]struct {
		projects int
		broken   []int64
		saved    int
		skipped  []int64
		fails    bool
	}{
		"all fine":                      {12, nil, 12, nil, false},
		"one broken project":            {12, []int64{3}, 11, []int64{3}, false},
		"broken ones here and there":    {12, []int64{1, 2, 4, 6, 7, 9, 12}, 5, []int64{1, 2, 4, 6, 7, 9, 12}, false},
		"GitHub is down from the start": {12, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, 0, []int64{1, 2, 3, 4}, true},
		"GitHub goes down later":        {12, []int64{5, 6, 7, 8, 9, 10}, 4, []int64{5, 6, 7, 8}, true},
	} {
		var repos []db.RepoName
		for id := range int64(test.projects) {
			repos = append(repos, db.RepoName{ID: id + 1, FullName: string(rune('a' + id))})
		}
		var saved, skipped []int64
		m := measurer{
			pulls: func(_ context.Context, names []string, _ time.Time) ([][]github.PullRequest, error) {
				for _, name := range names {
					if slices.Contains(test.broken, int64(name[0]-'a')+1) {
						return nil, errors.New("GitHub error INTERNAL")
					}
				}
				return make([][]github.PullRequest, len(names)), nil
			},
			save: func(_ context.Context, id int64, _ rating.Stats) error { saved = append(saved, id); return nil },
			skip: func(_ context.Context, id int64) error { skipped = append(skipped, id); return nil },
		}
		err := m.measure(context.Background(), repos, time.Now())
		if (err != nil) != test.fails || len(saved) != test.saved || !slices.Equal(skipped, test.skipped) {
			t.Errorf("%s: saved %v, skipped %v, error %v", name, saved, skipped, err)
		}
	}
}
