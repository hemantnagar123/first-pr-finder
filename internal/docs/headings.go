package docs

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func isRST(name string) bool { return strings.EqualFold(path.Ext(name), ".rst") }

var (
	frontMatter = regexp.MustCompile(`(?s)\A---\n.*?\n(?:---|\.\.\.)(?:\n|\z)`)

	// Code comes first, so that what looks like a comment inside it stays.
	codeOrHidden = regexp.MustCompile("(?s)```.*?(?:```|\\z)|`[^`\n]+`|" +
		`<!--.*?(?:-->|\z)|!\[[^\]]*\](?:\([^)\n]*\)|\[[^\]\n]*\])|<img\b[^>]*>`)
	codeOrEmptyLink = regexp.MustCompile("(?s)```.*?(?:```|\\z)|`[^`\n]+`|" + `\[\s*\]\([^)\n]*\)`)

	hashHeading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	underline   = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	notTitle    = regexp.MustCompile(`^(?:\s*$| {4}|\t|\s*(?:[-*+>|]|\d+[.)])(?:\s|$)|\s*(?:#{1,6}\s|\||<))`)
)

// cleanMarkdown removes what readers do not see on GitHub, and pictures. The
// badges at the top of a README would otherwise match words like "build".
func cleanMarkdown(text string) string {
	text = frontMatter.ReplaceAllString(text, "")
	for _, re := range []*regexp.Regexp{codeOrHidden, codeOrEmptyLink} {
		text = re.ReplaceAllStringFunc(text, func(found string) string {
			if found[0] == '`' {
				return found
			}
			return ""
		})
	}
	return text
}

func markdownBlocks(text string) []block {
	names := anchors{}
	blocks := []block{{}} // what comes above the first heading
	var body []string
	finish := func() { blocks[len(blocks)-1].text = strings.Join(body, "\n") }
	start := func(level int, title string, lines ...string) {
		finish()
		title = titleText(title)
		blocks = append(blocks, block{level: level, title: title, anchor: names.add(anchor(title))})
		body = lines
	}

	fence := ""
	for _, line := range strings.Split(text, "\n") {
		if fence == "" {
			if m := hashHeading.FindStringSubmatch(line); m != nil {
				start(len(m[1]), m[2], line)
				continue
			}
			// The other style: a title with === or --- below it.
			n := len(body)
			if n > 0 && underline.MatchString(line) && !notTitle.MatchString(body[n-1]) &&
				(n == 1 || strings.TrimSpace(body[n-2]) == "") {
				level, title := 2, body[n-1]
				if strings.Contains(line, "=") {
					level = 1
				}
				body = body[:n-1]
				start(level, title, title, line)
				continue
			}
		}
		fence = nextFence(fence, line)
		body = append(body, line)
	}
	finish()
	return blocks
}

var rstLabel = regexp.MustCompile(`(?m)^\.\. _[^:\n]+:[ \t]*\n`)

// rstBlocks reads reStructuredText, where a title has a line of symbols below
// it, and sometimes above it too. The first style used is the top level.
func rstBlocks(text string) []block {
	names := anchors{}
	blocks := []block{{}}
	var body []string
	finish := func() { blocks[len(blocks)-1].text = strings.Join(body, "\n") }

	var styles []string
	lines := strings.Split(rstLabel.ReplaceAllString(text, ""), "\n")
	for i := 0; i < len(lines); i++ {
		over := isRule(lines[i]) && i+2 < len(lines) && lines[i+2] == lines[i]
		at := i // where the title is
		if over {
			at++
		}
		afterBlank := i == 0 || strings.TrimSpace(lines[i-1]) == ""
		if !afterBlank || at+1 >= len(lines) || !isRSTTitle(lines[at], lines[at+1], over) {
			body = append(body, lines[i])
			continue
		}

		style := lines[at+1][:1] + strconv.FormatBool(over)
		level := 0
		for level < len(styles) && styles[level] != style {
			level++
		}
		if level == len(styles) {
			styles = append(styles, style)
		}
		finish()
		title := titleText(lines[at])
		blocks = append(blocks, block{level: level + 1, title: title, anchor: names.add(anchor(title))})
		body = append([]string{}, lines[i:at+2]...)
		i = at + 1
	}
	finish()
	return blocks
}

func isRSTTitle(title, below string, over bool) bool {
	indented := strings.TrimLeft(title, " \t") != title
	below = strings.TrimRight(below, " \t")
	return strings.TrimSpace(title) != "" && !isRule(title) && (over || !indented) && isRule(below) &&
		(len(below) >= 4 || len(below) >= utf8.RuneCountInString(strings.TrimSpace(title)))
}

// isRule says whether a line is one symbol, repeated.
func isRule(line string) bool {
	line = strings.TrimRight(line, " \t")
	return len(line) >= 2 && line[0] < utf8.RuneSelf && (unicode.IsPunct(rune(line[0])) || unicode.IsSymbol(rune(line[0]))) &&
		strings.Trim(line, line[:1]) == ""
}

var (
	linkText = regexp.MustCompile(`\[([^\]]*)\](?:\([^)]*\)|\[[^\]]*\])`)
	htmlTag  = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)
	rstRole  = regexp.MustCompile(":[a-z:]+:`([^`<]*?)(?:\\s*<[^>]*>)?`|`([^`<]+?)\\s*<[^>]*>`__?")
	emphasis = regexp.MustCompile(`\*+([^*]+)\*+|(^|\s)_+([^_]+)_+(\s|$)`)
)

// titleText returns a heading as readers see it, without links and formatting.
func titleText(title string) string {
	title = rstRole.ReplaceAllString(title, "$1$2")
	title = linkText.ReplaceAllString(title, "$1")
	title = htmlTag.ReplaceAllString(title, "")
	title = emphasis.ReplaceAllString(title, "$1$2$3$4")
	title = strings.ReplaceAll(title, "`", "")
	return strings.TrimSpace(strings.ReplaceAll(title, `\`, ""))
}

// anchor makes the same link as GitHub, so "Set up (Linux)" becomes
// "set-up-linux". GitHub does the same for both kinds of files.
func anchor(title string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			return unicode.ToLower(r)
		}
		return -1
	}, title)
}

// anchors gives repeated headings different links: setup, setup-1, setup-2.
type anchors map[string]int

func (a anchors) add(name string) string {
	unique := name
	for {
		if _, used := a[unique]; !used {
			a[unique] = 0
			return unique
		}
		a[name]++
		unique = name + "-" + strconv.Itoa(a[name])
	}
}
