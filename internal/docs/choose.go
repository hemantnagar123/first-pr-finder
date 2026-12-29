package docs

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/hemantnagar123/first-pr-finder/internal/github"
)

// maxProject is the most text we read from one project, in bytes. Most have far
// less. If a project has more, the least important files are left out.
const maxProject = 200_000

// What a newcomer needs, the most important first. The README comes before all
// of these.
var topics = []*regexp.Regexp{
	word(`contribut(?:e|ing|ion|ions|or|ors)`),
	word(`set[-_ ]?up|setting[-_ ]?up|getting[-_ ]?started|quick[-_ ]?start|dev|develop|developing|development|developers?|hacking|environment`),
	word(`install|installing|installation`),
	word(`build|building|builds`),
	word(`test|tests|testing`),
}

// word matches a whole word in a path, so "test" is not found in "latest".
func word(words string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|[^a-z])(?:` + words + `)(?:[^a-z]|$)`)
}

// Folders with old, translated or very detailed docs.
var skipFolder = regexp.MustCompile(`(?:^|/)(?:releases?|release-?notes|changelogs?|changes|blog|news|archived?|api|reference|rfcs?|proposals?|adrs?|decisions|` +
	`v?\d+(?:\.\d+)*(?:\.x)?|i18n|locales?|translations?|(?:zh|ja|ko|fr|es|de|ru|pt|it|tr|vi|cn|uk|pl|id|fa|ar)(?:[-_]\w+)?)/`)

// Translated files, such as README.zh-CN.md.
var translated = regexp.MustCompile(`[._-](?:zh|cn|ja|jp|ko|kr|fr|es|de|ru|pt|it|tr|vi|uk|pl|fa|ar)(?:[-_][a-z]+)?$`)

// Choose returns the important docs, the most important first.
func Choose(files []github.File) []github.File {
	type ranked struct {
		github.File
		rank int
	}
	var found []ranked
	for _, file := range files {
		if rank, ok := importance(file.Path); ok {
			found = append(found, ranked{file, rank})
		}
	}
	slices.SortFunc(found, func(a, b ranked) int {
		return cmp.Or(
			cmp.Compare(a.rank, b.rank),
			cmp.Compare(strings.Count(a.Path, "/"), strings.Count(b.Path, "/")),
			cmp.Compare(a.Path, b.Path))
	})

	var chosen []github.File
	size, seen, readme := 0, map[string]bool{}, false
	for _, file := range found {
		// Some projects keep the same file in two places, or two READMEs.
		if seen[file.Hash] || file.rank == 0 && readme || size+file.Size > maxProject {
			continue
		}
		seen[file.Hash] = true
		readme = readme || file.rank == 0
		size += file.Size
		chosen = append(chosen, file.File)
	}
	return chosen
}

// importance is 0 for the README, then follows topics.
func importance(name string) (rank int, ok bool) {
	name = strings.ToLower(name)
	name = strings.TrimSuffix(name, path.Ext(name))
	if skipFolder.MatchString(name) || translated.MatchString(name) {
		return 0, false
	}
	if name == "readme" || name == ".github/readme" {
		return 0, true
	}
	for i, topic := range topics {
		if topic.MatchString(name) {
			return i + 1, true
		}
	}
	return 0, false
}

// FileHash changes when the file changes, or when our splitting does.
func FileHash(file github.File) string { return rulesVersion + " " + file.Hash }

// Hash is a fingerprint of a section, so that we notice when it changes.
func (s Section) Hash() string { return fingerprint(s.Heading, s.Text) }

// Version is a fingerprint of all docs of a project. Saved answers belong to one
// version.
func Version(files []github.File) string {
	var all []string
	for _, file := range files {
		all = append(all, file.Path, FileHash(file))
	}
	slices.Sort(all)
	return fingerprint(all...)
}

func fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}
