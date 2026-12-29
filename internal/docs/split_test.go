package docs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var long = strings.Repeat("Some words about it. ", 6) // over minSection

func TestSplitHeadings(t *testing.T) {
	type want struct{ anchor, heading string }
	tests := []struct {
		name, path, text string
		want             []want
	}{
		{"above the first heading", "a.md", long + "\n# Tool\n" + long,
			[]want{{"", ""}, {"tool", "Tool"}}},
		{"names the headings above", "a.md", "# Tool\n" + long + "\n## Install\n" + long + "\n### Linux\n" + long + "\n## Test\n" + long,
			[]want{{"tool", "Tool"}, {"install", "Tool > Install"}, {"linux", "Tool > Install > Linux"}, {"test", "Tool > Test"}}},
		{"repeated headings", "a.md", "# Setup\n" + long + "\n# Setup\n" + long + "\n# Setup\n" + long,
			[]want{{"setup", "Setup"}, {"setup-1", "Setup"}, {"setup-2", "Setup"}}},
		{"lines below the title", "a.md", "Tool\n====\n" + long + "\n\nInstall it\n---\n" + long,
			[]want{{"tool", "Tool"}, {"install-it", "Tool > Install it"}}},
		{"a line that separates", "a.md", "# Tool\n" + long + "\n\n---\n\n- one\n---\n" + long,
			[]want{{"tool", "Tool"}}},
		{"comments in code", "a.md", "# Tool\n" + long + "\n```sh\n# not a heading\nmake\n```\n",
			[]want{{"tool", "Tool"}}},
		{"hidden text", "a.md", "---\ntitle: x\n---\n<!--\n# Hidden\n-->\n# Tool\n" + long,
			[]want{{"tool", "Tool"}}},
		{"formatting and links", "a.md", "## Run `go test` on [CI](https://x.y) (**fast**) ##\n" + long,
			[]want{{"run-go-test-on-ci-fast", "Run go test on CI (fast)"}}},
		{"short joins the next", "a.md", "# Tool\nShort.\n# Install\n" + long,
			[]want{{"tool", "Tool"}}},
		{"only a heading takes the longer name", "a.md", "# Tool\n## Install\n" + long,
			[]want{{"tool", "Tool > Install"}}},
		{"short at the end joins the last", "a.md", "# Tool\n" + long + "\n# License\nMIT",
			[]want{{"tool", "Tool"}}},
		{"only something short", "a.md", "# Tool\nShort.", []want{{"tool", "Tool"}}},
		{"empty", "a.md", "\n\n", nil},
		{"rst", "a.rst", "====\nTool\n====\n\n" + long + "\n\n.. _inst:\n\nInstall ``it``\n==========\n\n" + long + "\n\nLinux\n-----\n\n" + long,
			[]want{{"tool", "Tool"}, {"install-it", "Tool > Install it"}, {"linux", "Tool > Install it > Linux"}}},
		{"rst table", "a.rst", "Tool\n====\n\n" + long + "\n\n=====  =====\nA      B\n=====  =====\n1      2\n=====  =====\n",
			[]want{{"tool", "Tool"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Split(test.path, test.text)
			if len(got) != len(test.want) {
				t.Fatalf("got %d sections, want %d: %+v", len(got), len(test.want), got)
			}
			for i, w := range test.want {
				if got[i].Anchor != w.anchor || got[i].Heading != w.heading {
					t.Errorf("section %d is %q %q, want %q %q", i, got[i].Anchor, got[i].Heading, w.anchor, w.heading)
				}
			}
		})
	}
}

func TestSplitLong(t *testing.T) {
	paragraph := strings.TrimSpace(strings.Repeat("Größe matters here. ", 30)) // about 600 letters
	code := "```sh\nmake one\n\nmake " + strings.Repeat("two ", 30) + "\n```"
	tests := []struct {
		name, text string
		starts     []string // how each part starts
	}{
		{"at a blank line", "# A\n" + strings.Repeat(paragraph+"\n\n", 7), []string{"# A", "Größe", "Größe"}},
		{"before code, not inside", "# A\n" + strings.Repeat(paragraph+"\n\n", 3) + strings.Repeat("x", 150) + "\n\n" + code + "\n\n" + paragraph,
			[]string{"# A", "```sh"}},
		{"inside endless code", "# A\n```\n" + strings.Repeat("make a lot of things\n\n", 150) + "```\n\n" + strings.Repeat(paragraph+"\n\n", 3),
			[]string{"# A", "make", "Größe"}},
		{"no blank line", "# A\n" + strings.Repeat("one line of a long list\n", 150), []string{"# A", "one line"}},
		{"one endless line", strings.Repeat("ö", 4100), []string{"ö", "ö", "ö"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := Split("a.md", test.text)
			if len(got) != len(test.starts) {
				t.Fatalf("got %d parts, want %d", len(got), len(test.starts))
			}
			all := ""
			for i, s := range got {
				letters := utf8.RuneCountInString(s.Text)
				if letters > maxSection || letters < minSection || !utf8.ValidString(s.Text) {
					t.Errorf("part %d has %d letters", i, letters)
				}
				if s.Part != i+1 || !strings.HasPrefix(s.Text, test.starts[i]) {
					t.Errorf("part %d is number %d and starts with %.20q, want %q", i, s.Part, s.Text, test.starts[i])
				}
				all += s.Text
			}
			// Nothing may get lost on the way.
			if letters := func(s string) string { return strings.Join(strings.Fields(s), "") }; letters(all) != letters(test.text) {
				t.Error("the parts together are not the text")
			}
		})
	}
}

func TestCleanMarkdown(t *testing.T) {
	got := cleanMarkdown("[![build](a.svg)](b) <img src=x> `<!-- a -->` <!-- b\nc --> ![x][y] done\n```\n<!-- d -->\n```")
	want := "  `<!-- a -->`   done\n```\n<!-- d -->\n```"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
