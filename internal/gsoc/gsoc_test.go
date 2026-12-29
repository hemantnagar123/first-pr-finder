package gsoc

import (
	"slices"
	"testing"
)

func TestMembers(t *testing.T) {
	var organisations []organisation
	for _, address := range []string{
		"https://github.com/dora-rs",
		"https://github.com/orgs/Apache/repositories",
		"https://github.com/rust-lang/rust",
		"http://www.github.com/rust-lang/",
		"https://github.com/google/gcp_scanner.git",
		"https://github.com/google",
		"https://github.com/search?q=org%3Amandiant",
		"https://gitlab.com/qemu-project/qemu",
		"https://example.com/github.com/someone",
		"",
	} {
		organisations = append(organisations, organisation{address})
	}
	want := []string{"apache", "dora-rs", "google/gcp_scanner", "rust-lang"}
	if got := members(organisations); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
