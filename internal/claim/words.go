package claim

import (
	"regexp"
	"strings"
)

// rulesVersion must go up whenever the rules or the replay change, so that every
// issue is read again.
const rulesVersion = "2"

// What a comment says about who works on the issue.
type meaning int

const (
	nothing meaning = iota
	asks            // "can I work on this?"
	givesUp         // "sorry, I don't have time"
	gives           // maintainer: "go ahead!"
	invites         // maintainer: "feel free to take this", which may be meant for anyone
	reopens         // maintainer: "this is up for grabs again"
)

// The word rules. Text is in lower case with plain apostrophes when it gets
// here. `[^.!?\n]` keeps a match inside one sentence.
var (
	askWords = regexp.MustCompile(strings.Join([]string{
		`\b(i'd|i would|we'd) ?(really |also |still )?(like|love|be (happy|glad|interested|willing)) ?(to|in) (\w+ ){0,2}(work|take|taking|pick|try|tackle|handle|grab|claim|fix|implement|contribute|add|help|start|investigate|enable|extend|convert|extract|translate|improve|solve|open|send|submit|write|continue)\w*\b`,
		`\bi (want|wanted|wanna) (to )?(\w+ )?(work|take|taking|pick|try|tackle|handle|grab|claim|fix|implement|contribute|add|help|start|investigate|enable|extend|convert|extract|translate|improve|solve|open|send|submit|write|continue)\b`,
		`\b(i'll|i will|i am going to|i'm going to) (\w+ )?(take|pick|work|tackle|handle|claim|implement|start|add|open|send|submit|prepare|label|translate|go with)\b`,
		`\b(i'm|i am|am) (\w+ )?(working on|taking|picking|claiming|interested (in|to)|investigating)\b`,
		`\bwould (like|love) to (work|take|pick|contribute|make|help)\b`,
		`(?m)^\W*(hi|hey|hello)?\W*(taking|claiming|picking|will take|working on|would like to)\b`,
		`\bpick(ing)? (this|it) up\b`,
		`\b(i've|i have|i|we|just)? ?(opened|raised|submitted|created|sent) (a |the |an |my |draft |\[+)*(pr|pull request|fix|#\d)`,
		`\bpr (is )?(submitted|raised|opened|up|ready|here)\b`,
		`\b(can|could|may|should) i (\w+ )?(go ahead|proceed|start|pick|take|work)\b`,
		`\b(can|could|may) i (please |also |kindly )?(work|take|pick|try|tackle|handle|have|do|be assigned|get assigned|grab|claim|contribute)\b`,
		`\bassign (this |it |the )?(issue |task )?(to )?me\b`,
		`\b(i'll|i will|i'd like to|i'd love to|i'd be happy to|i would like to|i would love to|i want to|i'm going to|i am going to|i can|let me) (take|work|pick|try|tackle|handle|grab|claim|fix|implement|give (it|this) a)\b`,
		`\b(i'm|i am|i've started|i have started|started) (currently |already |now )?working on\b`,
		`\b(i'm|i am) interested in\b`,
		`\bis (this|it|the issue|this issue) (still )?(available|open|up for grabs|free|unassigned)\b`,
		`(?m)^/(assign|take|claim)\s*$`,
	}, "|"))

	giveUpWords = regexp.MustCompile(strings.Join([]string{
		`\bleave (it|this) (for|to) (someone|somebody|anyone|others)\b`,
		`\b(i'll|i will|i"ll) (pick|find|look for|take) (up )?another\b`,
		`\b(you can|please|feel free to) (go ahead and )?(take|pick) (this|it)( one)?( up)?\b`,
		`\breleasing (this|the) issue\b`,
		`\b(i'm|i am) not continuing\b`,
		`\bnever ?mind\b`,
		`\bunassign (me|myself)\b`,
		`(?m)^/unassign\s*$`,
		`\b(can't|cannot|can not|won't be able to|unable to|not able to) (work|continue|finish|complete|do (it|this)|take (it|this))\b`,
		`\b(don't|do not|won't|didn't) have (the |enough |any |much )?(time|bandwidth|capacity)\b`,
		`\b(i'm|i am) (not|no longer) (working|going to work|able to work)\b`,
		`\b(i'm|i am) (too |a bit |quite |very )?busy\b`,
		`\b(i'm|i am) (stepping|backing) (back|down|away|out|off)\b`,
		`\b(someone|anyone|somebody) else (can|could|may|should|wants? to) (take|pick|work)\b`,
	}, "|"))

	giveWords = regexp.MustCompile(strings.Join([]string{
		`\bis (all )?yours\b`,
		`\bassigned (this |it )?to you\b`,
		`^\W*(@[\w-]+\W+)?yes\W*$`,
		`\b(it's|it is|this is|this one's|all) (all )?yours\b`,
		`\bgo (right )?ahead\b`,
		`\bgo for it\b`,
		`\b(i've |i have |i )?(assigned|assigning) (this |it |the issue )?(to )?(you|@)`,
		`\bassigned you\b`,
		`^\W*(sure|yes,? please|yes,? sure|of course|absolutely|please do)\b`,
		`(?m)^/assign @`,
	}, "|"))

	inviteWords = regexp.MustCompile(
		`\bfeel free to (work|take|pick|open|submit|send|start|grab|give|tackle|create|raise|make|go)\b|\b(if you'd like to|would you like to|do you want to|want to) (send|open|take|submit|work|pick|try|fix)\b`)

	reopenWords = regexp.MustCompile(strings.Join([]string{
		`\b(this|this one|it) is (now |still )?free\b`,
		`\bback in the pool\b`,
		`\bremoved the assignment\b`,
		`\bunassign(ed|ing)?\b`,
		`\bup for grabs\b`,
		`\b(anyone|anybody|someone else) (can|could|may|is welcome to|is free to) (take|pick|work|grab)\b`,
		`\b(is|it's) (still |now )?(available|open) (again|for (anyone|contribution))`,
	}, "|"))

	codeBlock = regexp.MustCompile("(?s)```.*?(```|$)")
	lookAt    = regexp.MustCompile(`\b(take|taking|have) (a |another )?(closer |quick )?look\b`)
	quote     = regexp.MustCompile(`(?m)^[ \t]*>.*$`)
	mention   = regexp.MustCompile(`(?:^|[^\w/])@([a-z0-9][a-z0-9-]*)`)
)

// clean removes code and quoted replies, because a quote repeats what someone
// else said.
func clean(body string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = codeBlock.ReplaceAllString(body, " ")
	body = quote.ReplaceAllString(body, " ")
	body = strings.ReplaceAll(body, "\u2019", "'") // curly apostrophe
	return strings.TrimSpace(strings.ToLower(body))
}

// read decides what a cleaned comment means. The order matters: "I'm no longer
// working on this" must not count as working on it.
func read(text string, maintainer bool) meaning {
	// "I can take a look" must not count as "I can take it".
	text = lookAt.ReplaceAllString(text, " look ")
	if maintainer {
		switch {
		case reopenWords.MatchString(text):
			return reopens
		case giveWords.MatchString(text):
			return gives
		case inviteWords.MatchString(text):
			return invites
		}
	}
	switch {
	case giveUpWords.MatchString(text):
		return givesUp
	case askWords.MatchString(text):
		return asks
	}
	return nothing
}

// mentions returns the names written as @name.
func mentions(text string) []string {
	var names []string
	for _, match := range mention.FindAllStringSubmatch(text, -1) {
		names = append(names, match[1])
	}
	return names
}
