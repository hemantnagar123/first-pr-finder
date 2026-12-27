// Package rating measures how a project treats pull requests from people who
// are not on its team.
package rating

import (
	"math"
	"slices"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

type Stats struct {
	OutsiderPRs int
	Merged      int
	ReplyHours  *float64 // median wait for a first reply; nil if most got none
}

// Measure works out the numbers from a project's pull requests. They should be
// old enough that the project has had a fair chance to answer.
func Measure(pulls []github.PullRequest) Stats {
	var stats Stats
	var waits []float64 // hours; infinite if nobody replied
	for _, pr := range pulls {
		if github.IsBot(pr.Author) || github.OnTeam(pr.AuthorAssociation) {
			continue
		}
		stats.OutsiderPRs++
		if pr.Merged {
			stats.Merged++
		}
		waits = append(waits, firstReply(pr))
	}

	if m := median(waits); !math.IsInf(m, 1) {
		stats.ReplyHours = &m
	}
	return stats
}

// firstReply returns the hours until a person other than the author commented
// or reviewed, or infinity if nobody did.
func firstReply(pr github.PullRequest) float64 {
	first := math.Inf(1)
	for _, reply := range slices.Concat(pr.Comments.Nodes, pr.Reviews.Nodes) {
		if github.IsBot(reply.Author) || reply.Author.Login == pr.Author.Login {
			continue
		}
		first = min(first, reply.CreatedAt.Sub(pr.CreatedAt).Hours())
	}
	return first
}

// median returns infinity for an empty list, the same as "no reply".
func median(values []float64) float64 {
	if len(values) == 0 {
		return math.Inf(1)
	}
	slices.Sort(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2
}
