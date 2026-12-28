package rating

import (
	"testing"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

var start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func user(login string) *github.User { return &github.User{Login: login, Type: "User"} }

// by is a comment that comes some hours after the pull request.
func by(login, association string, hours int) github.Reply {
	return github.Reply{
		Author: user(login), AuthorAssociation: association,
		CreatedAt: start.Add(time.Duration(hours) * time.Hour),
	}
}

func pull(replies ...github.Reply) github.PullRequest {
	pr := github.PullRequest{CreatedAt: start, Author: user("asha"), AuthorAssociation: "NONE"}
	pr.Comments.Nodes = replies
	return pr
}

// merged says who merged the pull request, some hours after it was opened.
func merged(pr github.PullRequest, login string, hours int) github.PullRequest {
	at := start.Add(time.Duration(hours) * time.Hour)
	pr.MergedAt, pr.MergedBy = &at, user(login)
	return pr
}

func TestMeasure(t *testing.T) {
	review := pull()
	review.Reviews.Nodes = []github.Reply{by("lee", "CONTRIBUTOR", 4)}
	review.Reviews.Nodes[0].AuthorCanPushToRepository = true
	fromTeam := pull(by("ravi", "NONE", 1))
	fromTeam.AuthorAssociation = "MEMBER"

	tests := []struct {
		name  string
		pulls []github.PullRequest
		hours float64 // -1 for no answer
		prs   int
		bots  int
	}{
		{"team member replies", []github.PullRequest{pull(by("boss", "MEMBER", 5))}, 5, 1, 0},
		{"passer-by does not count", []github.PullRequest{pull(by("ravi", "NONE", 1))}, -1, 1, 0},
		{"bot replies before the team", []github.PullRequest{pull(by("coveralls", "NONE", 1), by("boss", "OWNER", 9))}, 9, 1, 1},
		{"bot replies after the team", []github.PullRequest{pull(by("boss", "OWNER", 2), by("coveralls", "NONE", 3))}, 2, 1, 0},
		{"team bot does not count", []github.PullRequest{pull(by("istio-testing", "MEMBER", 1))}, -1, 1, 1},
		{"merging is an answer", []github.PullRequest{merged(pull(), "boss", 7)}, 7, 1, 0},
		{"whoever merges is on the team", []github.PullRequest{
			merged(pull(by("kim", "CONTRIBUTOR", 3)), "kim", 8),
			pull(by("kim", "CONTRIBUTOR", 3)),
		}, 3, 2, 0},
		{"reviewer with write access is on the team", []github.PullRequest{review}, 4, 1, 0},
		{"team's own pull requests are left out", []github.PullRequest{fromTeam}, -1, 0, 0},
		{"answer to only one of two", []github.PullRequest{pull(by("boss", "MEMBER", 5)), pull()}, -1, 2, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Measure(test.pulls)
			hours := -1.0
			if got.ReplyHours != nil {
				hours = *got.ReplyHours
			}
			if hours != test.hours || got.OutsiderPRs != test.prs || got.BotFirst != test.bots {
				t.Errorf("got %v hours, %d pull requests, %d bots first; want %v, %d, %d",
					hours, got.OutsiderPRs, got.BotFirst, test.hours, test.prs, test.bots)
			}
		})
	}
}
