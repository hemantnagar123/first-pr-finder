package ask

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

// Part is a piece of an answer. Sending pieces means that the website never has
// to turn the model's text into HTML.
type Part struct {
	Text      string `json:"text,omitempty"`
	Code      bool   `json:"code,omitempty"`
	Unchecked bool   `json:"unchecked,omitempty"` // code that is not word for word in the sections
	Source    int    `json:"source,omitempty"`    // the number of a source, starting at 1
}

// pieces finds a block of code, code in a line, a link, and section numbers. Code
// comes first, so that a [1] inside of it stays code.
var pieces = regexp.MustCompile("(?s)```[a-z]*\n?(.*?)```|`([^`\n]+)`|\\[([^\\]\n]*[^\\]\n\\d\\s,][^\\]\n]*)\\]\\([^)\\s]*\\)|\\[(\\d+(?:\\s*,\\s*\\d+)*)\\]")

// parse splits a model's answer into parts, and returns the positions of the
// sections it uses. The parts are nil if there is no answer we can show: the model
// found none, or it names no section, so that nobody could check it. Link returns
// the address of a section, because two of them can share one.
func parse(answer string, cut bool, sections []db.Section, link func(int) string) (parts []Part, used []int) {
	if strings.Contains(answer, "NOT FOUND") {
		return nil, nil
	}
	if end := strings.LastIndex(answer, "\n"); cut && end > 0 {
		answer = answer[:end] // half a command could do harm
	}
	var docs strings.Builder
	for _, section := range sections {
		docs.WriteString(section.Heading + "\n" + section.Text + "\n")
	}
	known := tidy(docs.String())

	numbers := map[string]int{} // by address
	text := func(s string) {
		if s = strings.ReplaceAll(s, "**", ""); s == "" {
			return
		}
		if last := len(parts) - 1; last >= 0 && !parts[last].Code && parts[last].Source == 0 {
			parts[last].Text += s
			return
		}
		parts = append(parts, Part{Text: s})
	}
	code := func(s string) {
		s = strings.TrimSpace(s)
		command := strings.TrimPrefix(strings.TrimPrefix(tidy(s), "$ "), "% ")
		parts = append(parts, Part{Text: s, Code: true,
			Unchecked: !strings.HasPrefix(command, "#") && !contains(known, command)})
	}

	at := 0
	for _, m := range pieces.FindAllStringSubmatchIndex(answer, -1) {
		text(answer[at:m[0]])
		at = m[1]
		switch {
		case m[2] >= 0:
			block := strings.ReplaceAll(answer[m[2]:m[3]], "\\\n", "\\\x00")
			for i, line := range strings.Split(strings.TrimSpace(block), "\n") {
				if i > 0 {
					text("\n")
				}
				if line = strings.ReplaceAll(line, "\x00", "\n"); strings.TrimSpace(line) != "" {
					code(line)
				}
			}
		case m[4] >= 0:
			code(answer[m[4]:m[5]])
		case m[6] >= 0:
			text(answer[m[6]:m[7]])
		default:
			for _, digits := range strings.Split(answer[m[8]:m[9]], ",") {
				n, err := strconv.Atoi(strings.TrimSpace(digits))
				if err != nil || n < 1 || n > len(sections) {
					continue // the model made it up
				}
				address := link(n - 1)
				if numbers[address] == 0 {
					used = append(used, n-1)
					numbers[address] = len(used)
				}
				parts = append(parts, Part{Source: numbers[address]})
			}
		}
	}
	text(answer[at:])
	if len(used) == 0 {
		return nil, nil
	}
	return parts, used
}

// tidy makes spaces equal and joins lines that end with a backslash.
func tidy(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\\\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

// contains says whether a command is in the docs as a whole: "make test" is not
// in "make test-all".
func contains(docs, command string) bool {
	if command == "" {
		return true
	}
	for from := 0; ; {
		i := strings.Index(docs[from:], command)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(command)
		if !goesOn(docs[:start], command) && !continues(docs[end:]) {
			return true
		}
		from = start + 1
	}
}

// goesOn says whether the word that a command starts with began earlier.
func goesOn(before, command string) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	first, _ := utf8.DecodeRuneInString(command)
	return wordy(first) && (wordy(last) || last == '-')
}

// continues says whether a command goes on in the docs, unlike before a space or
// the full stop of a sentence.
func continues(after string) bool {
	next, size := utf8.DecodeRuneInString(after)
	if !strings.ContainsRune("-/:.=", next) {
		return wordy(next)
	}
	then, _ := utf8.DecodeRuneInString(after[size:])
	return wordy(then) || strings.ContainsRune("-/.", then)
}

func wordy(r rune) bool {
	return r == '_' || r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r))
}
