package ship

import (
	"context"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/release"
)

// shownVersion is how much of a version is kept: it is a text of the change, read by a person.
const shownVersion = 100

// treeEntry is what a commit holds at a path.
type treeEntry struct{ mode, object string }

func (e treeEntry) regular() bool { return e.mode == "100644" || e.mode == "100755" }

// linked reports whether it is a link or a submodule, whose content is not the commit's own.
func (e treeEntry) linked() bool { return e.mode == "120000" || e.mode == "160000" }

// versionOf says what the commit does to the version the project declares, against its base. What
// git does not answer is not known, never no raise. Only the two commits are read, never a tree on
// the disk.
func versionOf(ctx context.Context, bare repo, base, commit string) artifacts.VersionChange {
	var unknown artifacts.VersionChange
	before, err := versionEntries(ctx, bare, base)
	if err != nil {
		return unknown
	}
	after, err := versionEntries(ctx, bare, commit)
	if err != nil {
		return unknown
	}
	files := map[string]release.Sides{}
	for _, file := range release.Files {
		was, is := before[file], after[file]
		sides := release.Sides{}
		// The folder of a file may be a link too, and then the file stands nowhere in the commit.
		if folder, _, nested := strings.Cut(file, "/"); nested && (before[folder].linked() || after[folder].linked()) {
			sides.Unreadable = true
		}
		switch {
		case sides.Unreadable:
		// Even a link that is as it was: what it names may have changed.
		case was.mode != "" && !was.regular() || is.mode != "" && !is.regular():
			sides.Unreadable = true
		case was.object == is.object:
			continue
		default:
			if sides.Before, err = blob(ctx, bare, was); err != nil {
				return unknown
			}
			if sides.After, err = blob(ctx, bare, is); err != nil {
				return unknown
			}
		}
		files[file] = sides
	}
	v := release.Compare(files)
	shown := func(s string) string {
		return cut(strings.ToValidUTF8(string(artifacts.Redact([]byte(s))), ""), shownVersion)
	}
	return artifacts.VersionChange{Known: v.Known, File: v.File, Old: shown(v.Old), New: shown(v.New)}
}

// versionEntries are what a commit holds at the version files and at the folders they stand in.
func versionEntries(ctx context.Context, bare repo, commit string) (map[string]treeEntry, error) {
	found := map[string]treeEntry{}
	list := func(paths ...string) error {
		out, err := bare.run(ctx, nil, append([]string{"ls-tree", "-z", commit, "--"}, paths...)...)
		if err != nil {
			return err
		}
		for line := range strings.SplitSeq(string(out), "\x00") {
			about, path, ok := strings.Cut(line, "\t")
			if fields := strings.Fields(about); ok && len(fields) == 3 {
				found[path] = treeEntry{fields[0], fields[2]}
			}
		}
		return nil
	}
	var folders []string
	for _, file := range release.Files {
		if folder, _, nested := strings.Cut(file, "/"); nested {
			folders = append(folders, folder)
		}
	}
	// Apart from the files: asked together, git would list a folder's entries in its place.
	if err := list(folders...); err != nil {
		return nil, err
	}
	return found, list(release.Files...)
}

// blob is the content of a regular file, nil where there is none.
func blob(ctx context.Context, bare repo, e treeEntry) ([]byte, error) {
	if e.object == "" {
		return nil, nil
	}
	return bare.run(ctx, nil, "cat-file", "blob", e.object)
}
