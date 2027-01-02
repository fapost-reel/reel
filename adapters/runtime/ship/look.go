package ship

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	know "github.com/fapost-reel/reel/domain/knowledge"
)

// How much of the changed lines a person is shown: of one file, and of all together, which one answer
// of the page carries.
const (
	fileShown = 256 << 10
	allShown  = 8 * fileShown
)

// looked is what the commit of tree does to each of the files that differ from the base, in git's
// order, for a person to look at. change is the tree that was verified.
func (r *Runtime) looked(ctx context.Context, bare repo, base, change, tree string) ([]forge.FileChange, error) {
	differ := func(tree string, how ...string) (string, error) {
		out, err := bare.run(ctx, nil, slices.Concat([]string{"diff-tree", "-r", "--no-renames", "--no-ext-diff", "--no-textconv",
			"--src-prefix=a/", "--dst-prefix=b/"}, how, []string{base + "^{tree}", tree})...)
		if err != nil {
			return "", refuse(executors.Validation, "%w", err)
		}
		return string(out), nil
	}
	names := func(tree string) ([]string, error) {
		out, err := differ(tree, "-z", "--name-only")
		return slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" }), err
	}
	paths, err := names(tree)
	if err != nil {
		return nil, err
	}
	verified, err := names(change)
	if err != nil {
		return nil, err
	}
	patch, err := differ(tree, "-p")
	if err != nil {
		return nil, err
	}
	unrelated := r.unrelated(ctx, bare, base, tree, paths)
	byFile, left := artifacts.ByFile(patch), allShown
	out := make([]forge.FileChange, len(paths))
	for i, path := range paths {
		// A name of a file may hold a key too.
		c := forge.FileChange{Path: string(artifacts.Redact([]byte(path)))}
		c.AfterChecks = strings.HasPrefix(path, knowledge) && !slices.Contains(verified, path)
		c.Unrelated = slices.Contains(unrelated, path)
		c.Lines, c.Added, c.Removed = hunks(byFile[path])
		switch {
		case strings.Contains(byFile[path], "\nBinary files ") && c.Lines == "":
			c.Unshown = "Git takes it for a binary file, so there are no lines to show."
		case c.Lines == "":
			c.Unshown = "It has no changed lines: it is empty, or only its mode changed."
		case len(c.Lines) > fileShown:
			c.Lines, c.Unshown = "", fmt.Sprintf("It is too long to show here: %d lines added, %d removed.", c.Added, c.Removed)
		case len(c.Lines) > left:
			c.Lines, c.Unshown = "", fmt.Sprintf("The files before it took up the room for lines here: %d lines added, %d removed.", c.Added, c.Removed)
		default:
			left -= len(c.Lines)
			c.Lines = strings.ToValidUTF8(string(artifacts.Redact([]byte(c.Lines))), "\uFFFD")
		}
		out[i] = c
	}
	return out, nil
}

// unrelated are the documents that were bound anew and not for this change. Knowledge that cannot be
// read marks none: the mark is a hint, and what is sent is shown without it.
func (r *Runtime) unrelated(ctx context.Context, bare repo, base, tree string, paths []string) []string {
	if r.Knows == nil || !slices.ContainsFunc(paths, func(p string) bool { return strings.HasPrefix(p, knowledge) }) {
		return nil
	}
	before, err := r.Knows(ctx, bare.dir, base)
	if err != nil {
		return nil
	}
	after, err := r.Knows(ctx, bare.dir, tree)
	if err != nil {
		return nil
	}
	return know.Unrelated(before, after, paths)
}

// hunks are the changed lines of one file's patch, without the headers before them. A line of the
// file begins with its mark, so none of them is taken for a header.
func hunks(patch string) (lines string, added, removed int) {
	var out strings.Builder
	inside := false
	for line := range strings.SplitAfterSeq(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inside = false
			continue
		case strings.HasPrefix(line, "@@ "):
			inside = true
		case !inside:
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
		out.WriteString(line)
	}
	return out.String(), added, removed
}
