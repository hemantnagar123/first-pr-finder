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
	ReplyHours  *float64 // median wait for the team's first answer; nil if most got none
	BotFirst    int      // how many got a bot's reply before the team's answer
}

// Measure works out the numbers from a project's pull requests. They should be
// old enough that the project has had a fair chance to answer.
func Measure(pulls []github.PullRequest) Stats {
	team := teamOf(pulls)
	var stats Stats
	var waits []float64 // hours; infinite if the team did not answer
	for _, pr := range pulls {
		if github.IsBot(pr.Author) || github.OnTeam(pr.AuthorAssociation) || team[pr.Author.Login] {
			continue
		}
		stats.OutsiderPRs++
		if pr.MergedAt != nil {
			stats.Merged++
		}
		answer, bot := firstReplies(pr, team)
		if bot < answer {
			stats.BotFirst++
		}
		waits = append(waits, answer)
	}

	if m := median(waits); !math.IsInf(m, 1) {
		stats.ReplyHours = &m
	}
	return stats
}

// teamOf returns the people who can change the project. GitHub hides some
// members' roles, so it is not enough to look at the association: we also
// count whoever merged a pull request or reviewed with write access.
func teamOf(pulls []github.PullRequest) map[string]bool {
	team := map[string]bool{}
	for _, pr := range pulls {
		if !github.IsBot(pr.MergedBy) {
			team[pr.MergedBy.Login] = true
		}
		for _, reply := range slices.Concat(pr.Comments.Nodes, pr.Reviews.Nodes) {
			if !github.IsBot(reply.Author) && (github.OnTeam(reply.AuthorAssociation) || reply.AuthorCanPushToRepository) {
				team[reply.Author.Login] = true
			}
		}
	}
	return team
}

// firstReplies returns the hours until the team answered, by replying or by
// merging, and until a bot replied. It returns infinity for what never happened.
func firstReplies(pr github.PullRequest, team map[string]bool) (answer, bot float64) {
	answer, bot = math.Inf(1), math.Inf(1)
	if pr.MergedAt != nil {
		answer = pr.MergedAt.Sub(pr.CreatedAt).Hours()
	}
	for _, reply := range slices.Concat(pr.Comments.Nodes, pr.Reviews.Nodes) {
		hours := reply.CreatedAt.Sub(pr.CreatedAt).Hours()
		switch {
		case reply.Author == nil: // a deleted account, which could be anyone
		case github.IsBot(reply.Author):
			bot = min(bot, hours)
		case team[reply.Author.Login]:
			answer = min(answer, hours)
		}
	}
	return answer, bot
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
