package claim

import (
	"testing"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

// say builds a comment. The maintainer is always called "boss".
func say(day int, who, body string) github.Comment {
	c := github.Comment{
		CreatedAt:         time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC),
		Author:            &github.User{Login: who, Type: "User"},
		AuthorAssociation: "NONE",
		Body:              body,
	}
	if who == "boss" {
		c.AuthorAssociation = "MEMBER"
	}
	return c
}

func TestReplay(t *testing.T) {
	type thread []github.Comment
	tests := []struct {
		name                  string
		comments              thread
		given, unclear, asked int // day of the claim, 0 for none
	}{
		{"no comments", nil, 0, 0, 0},
		{"case 1: asked, then given", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "boss", "Sure, it's yours!"),
		}, 2, 0, 0},
		{"case 2: given, then gave up", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "boss", "Sure, it's yours!"),
			say(3, "asha", "Sorry, I don't have time for this anymore."),
		}, 0, 0, 0},
		{"case 3: somebody else gives up", thread{
			say(1, "Asha", "Can I work on this?"),
			say(2, "ravi", "I'd like to try this too!"),
			say(3, "boss", "@Asha it's yours!"),
			say(4, "ravi", "Never mind, I'm busy this week."),
		}, 3, 0, 0},
		{"case 4: unclear who was given it", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "ravi", "Can I take this?"),
			say(3, "boss", "Sure, go ahead!"),
			say(4, "ravi", "Sorry, I can't do it after all."),
		}, 0, 3, 0},

		{"only asked", thread{say(1, "asha", "please assign this issue to me")}, 0, 0, 1},
		{"curly apostrophe", thread{say(1, "asha", "I\u2019ll take this")}, 0, 0, 1},
		{"confirming keeps it given", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "boss", "go for it"),
			say(9, "asha", "I'm still here, I'm working on this"),
		}, 9, 0, 0},
		{"no longer working is not working", thread{
			say(1, "asha", "I'm working on this"),
			say(2, "asha", "I'm no longer working on this"),
		}, 0, 0, 0},
		{"a quote is not a request", thread{say(1, "asha", "> Can I work on this?\n\nWhat a nice idea.")}, 0, 0, 0},
		{"only maintainers can give", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "ravi", "Sure, go ahead!"),
		}, 0, 0, 1},
		{"maintainer takes it", thread{say(1, "boss", "I'll take this one")}, 1, 0, 0},
		{"maintainer frees it", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "boss", "@asha go ahead"),
			say(9, "boss", "No news, so this is up for grabs again."),
		}, 0, 0, 0},
		{"maintainer frees one person", thread{
			say(1, "asha", "Can I work on this?"),
			say(2, "ravi", "Can I take this?"),
			say(9, "boss", "Unassigning @asha because of no activity."),
		}, 0, 0, 2},
		{"yes to a request we missed", thread{
			say(1, "asha", "me me me"),
			say(2, "boss", "Go ahead!"),
		}, 0, 2, 0},
		{"open invitation", thread{say(1, "boss", "Feel free to open a PR.")}, 0, 0, 0},
		{"bots are ignored", thread{say(1, "stale-bot", "I'll take this")}, 0, 0, 0},
	}

	day := func(at *time.Time) int {
		if at == nil {
			return 0
		}
		return at.Day()
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Replay(test.comments, nil)
			if day(got.GivenAt) != test.given || day(got.UnclearAt) != test.unclear || day(got.AskedAt) != test.asked {
				t.Errorf("got given %d, unclear %d, asked %d; want %d, %d, %d",
					day(got.GivenAt), day(got.UnclearAt), day(got.AskedAt),
					test.given, test.unclear, test.asked)
			}
		})
	}
}
