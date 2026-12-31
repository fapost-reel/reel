// Package gitpatch is the one form a change is kept in. The runtime that takes a change from a tree
// and the adapter that puts it into another have to write it alike, or the same change would read as
// another one.
package gitpatch

import "unicode/utf8"

// Git runs one git command and returns its output.
type Git func(args ...string) ([]byte, error)

// attributes keeps text in another encoding the way binary files are, which is ASCII.
const attributes = "* -diff\n"

// pinned are git's own defaults for what a repository's settings could change in a diff.
var pinned = []string{"-c", "diff.algorithm=myers", "-c", "diff.renames=true", "-c", "diff.indentHeuristic=true",
	"-c", "diff.interHunkContext=0", "-c", "diff.suppressBlankEmpty=false", "-c", "diff.orderFile=/dev/null",
	"-c", "core.quotePath=true"}

// Diff is git's comparison of two trees, args saying what of it is wanted.
func Diff(git Git, base, tree string, args ...string) ([]byte, error) {
	all := append([]string{}, pinned...)
	all = append(all, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--ignore-submodules=none",
		"--submodule=short", "--src-prefix=a/", "--dst-prefix=b/")
	return git(append(append(all, args...), base, tree)...)
}

// Patch is the patch of a change from base to tree. hide writes what it is given into a file outside
// the tree and names it; it is asked for text that is not UTF-8 alone, which the patch then keeps as
// bytes.
func Patch(git Git, base, tree string, hide func(content string) (string, error)) ([]byte, error) {
	patch, err := Diff(git, base, tree, "--binary", "--full-index", "--unified=3")
	if err != nil || utf8.Valid(patch) {
		return patch, err
	}
	file, err := hide(attributes)
	if err != nil {
		return nil, err
	}
	return Diff(func(args ...string) ([]byte, error) {
		return git(append([]string{"-c", "core.attributesFile=" + file}, args...)...)
	}, base, tree, "--binary", "--full-index")
}
