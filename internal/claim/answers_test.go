package claim

import (
	"strings"
	"testing"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

func TestReplayWithAnswers(t *testing.T) {
	request := say(1, "asha", "me me me")
	request.ID = "c1"
	yes := say(2, "boss", "Go ahead!")
	yes.ID = "c2"
	thread := []github.Comment{request, yes}

	// The word rules miss the request, so the model makes the "yes" certain.
	got := Replay(thread, map[string]string{"c1": "asks"})
	if got.GivenAt == nil || got.GivenAt.Day() != 2 || got.UnclearAt != nil {
		t.Errorf("got %+v, want given on day 2", got)
	}
	// Where the rules found something, the model does not count.
	got = Replay(thread, map[string]string{"c1": "asks", "c2": "reopens"})
	if got.GivenAt == nil {
		t.Errorf("got %+v, the model overruled the rules", got)
	}
	// A contributor cannot give the issue to anyone.
	got = Replay(thread[:1], map[string]string{"c1": "gives"})
	if got != (Claims{}) {
		t.Errorf("got %+v, want no claims", got)
	}
}

func TestNeedsModel(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	old := say(1, "asha", "me me me")
	recent := say(2, "asha", "me me me")
	recent.CreatedAt = recent.CreatedAt.Add(13 * time.Hour)
	tests := []struct {
		name    string
		comment github.Comment
		want    bool
	}{
		{"rules find nothing", recent, true},
		{"older than 30 days", old, false},
		{"rules understand it", say(30, "asha", "Can I work on this?"), false},
		{"bot", say(30, "stale-bot", "me me me"), false},
		{"only a quote", say(30, "asha", "> me me me"), false},
		{"deleted account", github.Comment{CreatedAt: now, Body: "me me me"}, false},
	}
	for _, test := range tests {
		if got := NeedsModel(test.comment, now); got != test.want {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

func TestHash(t *testing.T) {
	model := Model{Name: "a"}
	hash := model.Hash("me me me", false)
	if hash != (Model{Name: "a", URL: "elsewhere"}).Hash("me me me", false) {
		t.Error("the same question must have the same hash")
	}
	for change, other := range map[string]string{
		"edit":  model.Hash("not me", false),
		"role":  model.Hash("me me me", true),
		"model": Model{Name: "b"}.Hash("me me me", false),
	} {
		if other == hash {
			t.Errorf("a changed %s must change the hash", change)
		}
	}
}

func TestReader(t *testing.T) {
	rules, a, b := Reader(nil), Reader(&Model{Name: "a"}), Reader(&Model{Name: "b"})
	if a == b || a == rules || !strings.HasPrefix(a, rules) {
		t.Errorf("readers must differ: %q, %q, %q", rules, a, b)
	}
}
