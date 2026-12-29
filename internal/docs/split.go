// Package docs picks the important docs of a project and splits them into
// sections that are small enough to search and to show to a model.
package docs

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// rulesVersion must go up whenever the splitting changes, so that every file is
// split again.
const rulesVersion = "1"

const (
	maxSection = 2000 // letters; a model gets five sections, so about 2,500 tokens
	minSection = 100  // shorter ones are often only a heading
)

// Section is a part of a file under one heading.
type Section struct {
	Anchor  string // GitHub's link to the heading, such as "setup-1"; empty above the first one
	Part    int    // 1, 2, ... because long sections are split
	Heading string // with the headings above it, such as "Install > Linux"
	Text    string
}

// block is a heading with the text below it, before joining and splitting.
type block struct {
	level  int
	title  string
	anchor string
	text   string
}

// Split cuts a file at its headings. It joins very short sections with the next
// one, and splits long ones at a blank line.
func Split(path, text string) []Section {
	var blocks []block
	if isRST(path) {
		blocks = rstBlocks(plain(text))
	} else {
		blocks = markdownBlocks(cleanMarkdown(plain(text)))
	}

	var sections []Section
	for _, s := range join(withParents(blocks)) {
		for i, part := range parts(s.Text) {
			sections = append(sections, Section{s.Anchor, i + 1, s.Heading, part})
		}
	}
	return sections
}

// plain removes what Postgres cannot store and makes all line ends the same.
func plain(text string) string {
	text = strings.ToValidUTF8(text, "")
	return strings.NewReplacer("\ufeff", "", "\x00", "", "\r\n", "\n", "\r", "\n").Replace(text)
}

// withParents turns blocks into sections that also name the headings above them.
func withParents(blocks []block) []Section {
	var sections []Section
	var above []block
	for _, b := range blocks {
		for len(above) > 0 && above[len(above)-1].level >= b.level {
			above = above[:len(above)-1]
		}
		above = append(above, b)
		var titles []string
		for _, a := range above {
			if a.title != "" {
				titles = append(titles, a.title)
			}
		}
		sections = append(sections, Section{Anchor: b.anchor, Heading: strings.Join(titles, " > "), Text: b.text})
	}
	return sections
}

// join puts every section that is too short in front of the next one. The link
// then goes to where the short one starts.
func join(sections []Section) []Section {
	var joined []Section
	var short *Section // waits for the next section
	for _, s := range sections {
		s.Text = strings.Trim(s.Text, "\n")
		if strings.TrimSpace(s.Text) == "" {
			continue
		}
		if short != nil {
			s.Text = short.Text + "\n\n" + s.Text
			s.Anchor = short.Anchor
			// "Install > Linux" says more than "Install".
			if short.Heading != "" && !strings.HasPrefix(s.Heading, short.Heading+" > ") {
				s.Heading = short.Heading
			}
			short = nil
		}
		if utf8.RuneCountInString(s.Text) < minSection {
			short = &s
			continue
		}
		joined = append(joined, s)
	}
	if short != nil { // there is no next one
		if len(joined) == 0 {
			return []Section{*short}
		}
		joined[len(joined)-1].Text += "\n\n" + short.Text
	}
	return joined
}

// parts splits a long text at the last blank line before the limit. It avoids
// blank lines inside code, so that a block of commands stays whole if it can.
func parts(text string) []string {
	var done []string
	fence := "" // the code fence that is open where text begins
	for {
		letters := utf8.RuneCountInString(text)
		if letters <= maxSection {
			return append(done, strings.TrimRight(text, " \n"))
		}
		// Leave enough for the last part to be useful.
		limit := offset(text, min(maxSection, letters-minSection))

		var outsideCode, blank, line int
		var fences = map[int]string{}
		at, open, afterBlank := 0, fence, false
		for _, l := range strings.SplitAfter(text, "\n") {
			if at > limit {
				break
			}
			empty := strings.TrimSpace(l) == ""
			if at >= minSection && !empty {
				fences[at] = open
				line = at
				if afterBlank {
					blank = at
					if open == "" && l[0] != ' ' && l[0] != '\t' {
						outsideCode = at
					}
				}
			}
			open, afterBlank = nextFence(open, l), empty
			at += len(l)
		}

		cut := limit // one endless line
		for _, better := range []int{line, blank, outsideCode} {
			if better > 0 {
				cut = better
			}
		}
		fence = fences[cut]
		done = append(done, strings.TrimRight(text[:cut], " \n"))
		text = text[cut:]
	}
}

// offset returns where letter number n starts, in bytes.
func offset(text string, n int) int {
	for at := range text {
		if n == 0 {
			return at
		}
		n--
	}
	return len(text)
}

var fenceLine = regexp.MustCompile("^\\s*(?:[-*+>]\\s+|\\d+[.)]\\s+)?(```+|~~~+)(.*)$")

// nextFence says which code fence is open after a line. It is empty outside code.
func nextFence(open, line string) string {
	m := fenceLine.FindStringSubmatch(strings.TrimRight(line, " \n"))
	switch {
	case m == nil:
		return open
	case open == "":
		if strings.Contains(m[2], "`") {
			return "" // code inside a sentence, such as ```go build```
		}
		return m[1]
	case strings.HasPrefix(m[1], open) && m[2] == "":
		return ""
	}
	return open
}
