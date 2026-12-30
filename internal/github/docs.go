package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// ErrGone means that GitHub no longer shows a project, or that it is empty.
var ErrGone = errors.New("project not found")

// ErrTooManyFiles means that GitHub cannot list all the files in a docs folder.
var ErrTooManyFiles = errors.New("too many files for GitHub to list")

// File is a text file in a project.
type File struct {
	Path string
	Hash string // changes when the file changes
	Size int    // bytes
}

type treeEntry struct {
	Path string
	Type string // blob for a file, tree for a folder
	Mode int
	Oid  string
	Size int
}

const docFilesQuery = `
query($id: ID!) {
  node(id: $id) {
    ... on Repository {
      nameWithOwner
      defaultBranchRef { target { oid } }
      root:   object(expression: "HEAD:") { ... on Tree { entries { path type mode oid size } } }
      github: object(expression: "HEAD:.github") { ... on Tree { entries { path type mode oid size } } }
    }
  }
}`

// DocFiles lists the Markdown and reStructuredText files of a project: at the
// top, in .github and in its docs folder. It also returns the commit they are from.
func (c *Client) DocFiles(ctx context.Context, repoID string) (commit string, files []File, err error) {
	var data struct {
		Node *struct {
			NameWithOwner    string
			DefaultBranchRef *struct{ Target struct{ Oid string } }
			Root, Github     struct{ Entries []treeEntry }
		}
	}
	if _, err := c.do(ctx, docFilesQuery, map[string]any{"id": repoID}, &data); err != nil {
		return "", nil, fmt.Errorf("list files: %w", err)
	}
	repo := data.Node
	if repo == nil || repo.DefaultBranchRef == nil || len(repo.Root.Entries) == 0 {
		return "", nil, ErrGone
	}

	for _, entry := range slices.Concat(repo.Root.Entries, repo.Github.Entries) {
		if entry.Type == "blob" && entry.Mode != linkMode && isDoc(entry.Path) {
			files = append(files, File{entry.Path, entry.Oid, entry.Size})
		}
		if name := strings.ToLower(entry.Path); entry.Type == "tree" && (name == "docs" || name == "doc") {
			below, err := c.folder(ctx, repo.NameWithOwner, entry)
			if err != nil {
				return "", nil, fmt.Errorf("list %s: %w", entry.Path, err)
			}
			files = append(files, below...)
		}
	}
	return repo.DefaultBranchRef.Target.Oid, files, nil
}

// folder lists the docs in a folder and in all folders below it. GraphQL would
// need over ten seconds for a big one.
func (c *Client) folder(ctx context.Context, repo string, folder treeEntry) ([]File, error) {
	reply, err := c.get(ctx, "/repos/"+repo+"/git/trees/"+folder.Oid+"?recursive=1")
	if err != nil {
		return nil, err
	}
	var list struct {
		Truncated bool
		Tree      []struct {
			Path, Mode, Type, SHA string
			Size                  int
		}
	}
	if err := json.Unmarshal(reply, &list); err != nil {
		return nil, fmt.Errorf("read GitHub's answer: %w", err)
	}
	if list.Truncated {
		// Files that are missing here would look as if they were deleted.
		return nil, ErrTooManyFiles
	}

	var files []File
	for _, entry := range list.Tree {
		if entry.Type == "blob" && entry.Mode != fmt.Sprintf("%o", linkMode) && isDoc(entry.Path) {
			files = append(files, File{folder.Path + "/" + entry.Path, entry.SHA, entry.Size})
		}
	}
	return files, nil
}

// linkMode marks a file that only points to another one.
const linkMode = 0o120000

func isDoc(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".mdx", ".markdown", ".rst":
		return true
	}
	return false
}

// Texts returns what is in some files of a project, by their hash. It leaves out
// files that are not text or too big for GitHub to send whole.
func (c *Client) Texts(ctx context.Context, repoID string, files []File) (map[string]string, error) {
	texts := map[string]string{}
	if len(files) == 0 {
		return texts, nil
	}
	// One query asks for every file: f0, f1, f2...
	var query strings.Builder
	query.WriteString("query($id: ID!) { node(id: $id) { ... on Repository {\n")
	for i, file := range files {
		fmt.Fprintf(&query, "  f%d: object(oid: %q) { ... on Blob { text isTruncated } }\n", i, file.Hash)
	}
	query.WriteString("} } }")

	var data struct {
		Node map[string]*struct {
			Text        *string // nil if it is not text
			IsTruncated bool
		}
	}
	if _, err := c.do(ctx, query.String(), map[string]any{"id": repoID}, &data); err != nil {
		return nil, fmt.Errorf("get docs: %w", err)
	}
	for i, file := range files {
		if got := data.Node[fmt.Sprintf("f%d", i)]; got != nil && got.Text != nil && !got.IsTruncated {
			texts[file.Hash] = *got.Text
		}
	}
	return texts, nil
}
