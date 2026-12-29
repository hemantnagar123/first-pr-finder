package ask

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/hemantnagar123/first-pr-finder/internal/db"
)

func TestParse(t *testing.T) {
	sections := []db.Section{
		{Heading: "Setup", Text: "Run `make deps`.\n\n```\n$ docker run \\\n    -p 80:80 app\n```"},
		{Heading: "Tests", Text: "Run make test-all, or go test ./... for Go."},
		{Heading: "Tests", Text: "A second part of the same section."},
	}
	link := func(i int) string { return sections[i].Heading }
	for _, test := range []struct {
		name, answer string
		cut          bool
		parts        []Part
		used         []int
	}{
		{"numbers start at 1 again", "Run `go test ./...` [2], after `make deps` [1].", false, []Part{
			{Text: "Run "}, {Text: "go test ./...", Code: true}, {Text: " "}, {Source: 1},
			{Text: ", after "}, {Text: "make deps", Code: true}, {Text: " "}, {Source: 2}, {Text: "."}}, []int{1, 0}},
		{"parts of one section share a number", "a [2, 3]", false, []Part{{Text: "a "}, {Source: 1}, {Source: 1}}, []int{1}},
		{"a number that does not exist", "a [1] b [7] c [0]", false, []Part{{Text: "a "}, {Source: 1}, {Text: " b  c "}}, []int{0}},
		{"changed and invented commands", "`make test` `make lint` [1]", false, []Part{
			{Text: "make test", Code: true, Unchecked: true}, {Text: " "}, {Text: "make lint", Code: true, Unchecked: true}, {Text: " "}, {Source: 1}}, []int{0}},
		{"block of code", "Do [1]:\n```bash\n# start\n$ docker run -p 80:80 app\nmake deps\n```", false, []Part{
			{Text: "Do "}, {Source: 1}, {Text: ":\n"}, {Text: "# start", Code: true}, {Text: "\n"},
			{Text: "$ docker run -p 80:80 app", Code: true}, {Text: "\n"}, {Text: "make deps", Code: true}}, []int{0}},
		{"a number inside code", "`x[1]` [1]", false, []Part{{Text: "x[1]", Code: true, Unchecked: true}, {Text: " "}, {Source: 1}}, []int{0}},
		{"link and bold", "**See** [the guide](../a.md) [1]", false, []Part{{Text: "See the guide "}, {Source: 1}}, []int{0}},
		{"cut off", "Run `make deps` [1]\nThen `rm -rf /", true, []Part{{Text: "Run "}, {Text: "make deps", Code: true}, {Text: " "}, {Source: 1}}, []int{0}},
		{"no number", "Run `make deps`.", false, nil, nil},
		{"not found", "NOT FOUND", false, nil, nil},
		{"half found", "1. Run it [1]\n2. NOT FOUND", false, nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			parts, used := parse(test.answer, test.cut, sections, link)
			if !reflect.DeepEqual(parts, test.parts) || !reflect.DeepEqual(used, test.used) {
				t.Errorf("got  %+v %v\nwant %+v %v", parts, used, test.parts, test.used)
			}
		})
	}
}

func TestContains(t *testing.T) {
	for i, test := range []struct {
		docs, command string
		want          bool
	}{
		{"Run make test.", "make test", true},
		{"Run make test-all.", "make test", false},
		{"Run make test-all, then make test", "make test", true},
		{"cmake test", "make test", false},
		{"go test ./...", "go test .", false},
		{"npm run test:unit", "npm run test", false},
		{"`make`", "make", true},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			if got := contains(test.docs, test.command); got != test.want {
				t.Errorf("contains(%q, %q) = %v", test.docs, test.command, got)
			}
		})
	}
}
