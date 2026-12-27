// Package claim works out who is working on an issue by replaying its comments
// from oldest to newest.
package claim

import (
	"strings"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

// Claims says when the newest claim of each kind was made, counting only
// claims that still stand after the last comment. It holds no names.
type Claims struct {
	GivenAt   *time.Time // a maintainer gave the issue to someone
	UnclearAt *time.Time // a maintainer said yes, but not to whom
	AskedAt   *time.Time // someone asked for it
}

type kind int

const (
	asked kind = iota
	unclear
	given
)

type entry struct {
	kind kind
	at   time.Time
}

// unknown stands for a person we could not identify.
const unknown = ""

// Replay reads the comments, which must be ordered from oldest to newest, and
// keeps a note of what each person has claimed. The answers are the model's
// labels by comment ID, and count only where the word rules find nothing.
func Replay(comments []github.Comment, answers map[string]string) Claims {
	note := map[string]entry{}
	for _, comment := range comments {
		if github.IsBot(comment.Author) {
			continue
		}
		person := strings.ToLower(comment.Author.Login)
		maintainer := github.OnTeam(comment.AuthorAssociation)
		text := clean(comment.Body)

		says := read(text, maintainer)
		if says == nothing {
			says = fromModel(answers[comment.ID], maintainer)
		}
		switch says {
		case asks:
			// Someone who already has it is only confirming that they still do.
			// A maintainer does not need permission.
			e := entry{asked, comment.CreatedAt}
			if maintainer {
				e.kind = given
			} else if old, ok := note[person]; ok {
				e.kind = old.kind
			}
			note[person] = e
		case givesUp:
			delete(note, person)
		case gives:
			give(note, mentions(text), comment.CreatedAt, true)
		case invites:
			give(note, mentions(text), comment.CreatedAt, false)
		case reopens:
			free(note, mentions(text))
		}
	}
	return summarize(note)
}

// give records that a maintainer said yes. If they named nobody, it can only
// be certain when exactly one person has asked.
func give(note map[string]entry, names []string, at time.Time, someoneAsked bool) {
	if len(names) > 0 {
		for _, name := range names {
			note[name] = entry{given, at}
		}
		return
	}

	switch len(note) {
	case 0:
		// "Go ahead" answers somebody, so our word rules missed a request.
		// "Feel free to take this" may simply be an invitation to everyone.
		if someoneAsked {
			note[unknown] = entry{unclear, at}
		}
	case 1:
		for person := range note {
			note[person] = entry{given, at}
		}
	default:
		for person, e := range note {
			if e.kind != given {
				note[person] = entry{unclear, at}
			}
		}
	}
}

// free removes the claims of the named people, or everybody's if none are named.
func free(note map[string]entry, names []string) {
	if len(names) == 0 {
		clear(note)
	}
	for _, name := range names {
		delete(note, name)
	}
}

func summarize(note map[string]entry) Claims {
	var claims Claims
	for _, e := range note {
		slot := map[kind]**time.Time{
			asked:   &claims.AskedAt,
			unclear: &claims.UnclearAt,
			given:   &claims.GivenAt,
		}[e.kind]
		if *slot == nil || e.at.After(**slot) {
			*slot = &e.at
		}
	}
	return claims
}
