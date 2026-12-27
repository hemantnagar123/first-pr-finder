package claim

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

// ErrUnreadable means the model answered, but not with one of our labels.
var ErrUnreadable = errors.New("unreadable answer")

// maxAge is how old a comment may be for the model to read it. Older claims
// have run out anyway.
const maxAge = 30 * 24 * time.Hour

// Model asks a language model, served by Ollama, what a comment means. It is
// slow, so it is meant only for comments where the word rules find nothing.
type Model struct {
	URL  string // for example http://127.0.0.1:11434
	Name string // for example gemma4:e4b
}

// These are the instructions that were tested on labelled comments. Changing
// them means testing again.
const instructions = `You read one comment from a GitHub issue. Decide what the writer says about WHO WORKS on the issue. Pick one label:
asks = the writer offers, plans, claims or has started to work on the issue or on a part of it. This includes "taking X", "I'll open a PR", "I opened a PR for this", "is anyone working on this? If not I'd like to", or a long plan of the changes the writer will make.
gives = a maintainer accepts a person: go ahead, it's yours, assigned to you.
gives_up = the writer will not do it or stops: leaves it to others, tells another person to take it, no time, already fixed elsewhere so stopping.
invites = a maintainer suggests that a named person sends a fix.
reopens = a maintainer says the issue is free again or anyone can take it.
nothing = the comment says nothing about who works on it: bug reports, test results, technical opinions, questions, reviews, thanks.
A contributor can only be asks, gives_up or nothing.
A long technical comment is still asks if the writer says they will make the change.`

var labels = map[string]meaning{
	"asks": asks, "nothing": nothing, "gives": gives,
	"gives_up": givesUp, "invites": invites, "reopens": reopens,
}

// Reader names the rules and the model that read the comments. Pass nil if only
// the word rules do.
func Reader(m *Model) string {
	if m == nil {
		return "rules " + rulesVersion
	}
	return "rules " + rulesVersion + ", " + m.Name + " " + fingerprint(instructions)
}

// NeedsModel says whether the word rules find nothing in a comment that is new
// enough to matter.
func NeedsModel(comment github.Comment, now time.Time) bool {
	if github.IsBot(comment.Author) || now.Sub(comment.CreatedAt) > maxAge {
		return false
	}
	text := clean(comment.Body)
	return text != "" && read(text, github.OnTeam(comment.AuthorAssociation)) == nothing
}

// Hash is a fingerprint of everything the answer depends on. If the comment is
// edited, or the model or its instructions change, the hash changes too.
func (m Model) Hash(body string, maintainer bool) string {
	return fingerprint(m.Name, instructions, question(body, maintainer))
}

func fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:8])
}

// fromModel turns a label into a meaning. Only a maintainer can give an issue
// away, whatever the model says.
func fromModel(label string, maintainer bool) meaning {
	says := labels[label]
	if !maintainer && (says == gives || says == invites || says == reopens) {
		return nothing
	}
	return says
}

// Read returns the label the model picks for a comment, such as "asks".
func (m Model) Read(ctx context.Context, body string, maintainer bool) (string, error) {
	request, err := json.Marshal(map[string]any{
		"model": m.Name,
		"messages": []map[string]string{
			{"role": "system", "content": instructions},
			{"role": "user", "content": question(body, maintainer)},
		},
		"stream":     false,
		"think":      false,
		"keep_alive": "10m",
		"format": map[string]any{
			"type": "object",
			"properties": map[string]any{"label": map[string]any{
				"type": "string",
				"enum": []string{"asks", "nothing", "gives", "gives_up", "invites", "reopens"},
			}},
			"required": []string{"label"},
		},
		"options": map[string]any{"temperature": 0, "seed": 1, "num_ctx": 3072, "num_predict": 20},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL+"/api/chat", bytes.NewReader(request))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("ask %s: %w", m.Name, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return "", fmt.Errorf("ask %s: %s: %s", m.Name, res.Status, detail)
	}
	var reply struct {
		Message struct{ Content string }
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		return "", fmt.Errorf("read the answer of %s: %w", m.Name, err)
	}
	var answer struct{ Label string }
	if err := json.Unmarshal([]byte(reply.Message.Content), &answer); err != nil {
		return "", fmt.Errorf("%w from %s: %q", ErrUnreadable, m.Name, reply.Message.Content)
	}
	if _, ok := labels[answer.Label]; !ok {
		return "", fmt.Errorf("%w from %s: label %q", ErrUnreadable, m.Name, answer.Label)
	}
	return answer.Label, nil
}

// question is the text the model sees for one comment.
func question(body string, maintainer bool) string {
	writer := "contributor"
	if maintainer {
		writer = "maintainer"
	}
	return "Writer: " + writer + "\nComment: " + shorten(clean(body)) + "\n\nLabel?"
}

// shorten keeps the start and the end of a long comment, where people usually
// say what they will do.
func shorten(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "(empty)"
	}
	letters := []rune(text)
	if len(letters) < 700 {
		return text
	}
	return string(letters[:500]) + " ... " + string(letters[len(letters)-180:])
}
