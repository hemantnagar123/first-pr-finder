package docs

import (
	"slices"
	"testing"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

func TestChoose(t *testing.T) {
	var files []github.File
	for _, path := range []string{
		"docs/testing/unit.md", "docs/README.md", "docs/latest.md", "BUILDING.md", "docs/install.rst",
		"docs/getting_started.md", "CHANGELOG.md", ".github/CONTRIBUTING.md", "README.zh-CN.md", "README.rst",
		"README.md", "docs/zh/install.md", "docs/v1.2/setup.md", "docs/blog/how-we-test.md", "docs/dev/index.md",
	} {
		files = append(files, github.File{Path: path, Hash: path, Size: 10})
	}
	files = append(files,
		github.File{Path: "docs/a/test.md", Hash: "README.md", Size: 10},          // the same text twice
		github.File{Path: "docs/setup-big.md", Hash: "big", Size: maxProject - 5}, // does not fit
	)

	var got []string
	for _, file := range Choose(files) {
		got = append(got, file.Path)
	}
	want := []string{
		"README.md", ".github/CONTRIBUTING.md", "docs/getting_started.md", "docs/dev/index.md",
		"docs/install.rst", "BUILDING.md", "docs/testing/unit.md",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestVersion(t *testing.T) {
	a, b := github.File{Path: "a.md", Hash: "1"}, github.File{Path: "b.md", Hash: "2"}
	if Version([]github.File{a, b}) != Version([]github.File{b, a}) {
		t.Error("the order changes the version")
	}
	b.Hash = "3"
	if Version([]github.File{a, b}) == Version([]github.File{a, {Path: "b.md", Hash: "2"}}) {
		t.Error("a changed file does not change the version")
	}
}
