package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

var _ nodes.Files = Source{}

// One rule for the file of a commit and for the file of a tree: a plain file is read, what is not
// there says so, and everything that would lead elsewhere or be cut is an error.
func TestAFileIsReadWithoutFollowingAnything(t *testing.T) {
	t.Parallel()
	r, _ := newRepo(t, map[string]string{"VERSION": "0.1.0\n", "docs/CHANGELOG.md": "old\n", "big": strings.Repeat("x", nodes.MaxCheckedFile+1)})
	for link, to := range map[string]string{"linked": "VERSION", "through": "docs", "out": "/etc/hosts"} {
		if err := os.Symlink(to, filepath.Join(r.root, link)); err != nil {
			t.Fatal(err)
		}
	}
	commit := r.commit()
	ctx := context.Background()
	for where, read := range map[string]func(string) ([]byte, bool, error){
		"commit": func(name string) ([]byte, bool, error) { return Source{}.AtCommit(ctx, r.root, commit, name) },
		"tree":   func(name string) ([]byte, bool, error) { return Source{}.InTree(ctx, r.root, name) },
	} {
		for name, want := range map[string]string{"VERSION": "0.1.0\n", "docs/CHANGELOG.md": "old\n"} {
			if got, found, err := read(name); err != nil || !found || string(got) != want {
				t.Errorf("%s %s: %q %v %v", where, name, got, found, err)
			}
		}
		for _, name := range []string{"none", "docs/none", "none/file"} {
			if got, found, err := read(name); err != nil || found || got != nil {
				t.Errorf("%s %s: %q %v %v", where, name, got, found, err)
			}
		}
		for _, name := range []string{"linked", "out", "through/CHANGELOG.md", "docs", "VERSION/x", "big", "../VERSION", "/etc/hosts", "docs/../VERSION", ""} {
			if got, found, err := read(name); err == nil {
				t.Errorf("%s %q is not refused: %d bytes, found %v", where, name, len(got), found)
			}
		}
	}
}

// The files of a folder of a commit: its own regular files, none where there is no folder, and
// nothing through a link.
func TestTheFilesOfAFolderOfACommit(t *testing.T) {
	t.Parallel()
	r, _ := newRepo(t, map[string]string{"VERSION": "0.1.0\n", ".github/workflows/ci.yml": "on: push\n", ".github/workflows/old/x.yml": "", ".github/dependabot.yml": ""})
	for link, to := range map[string]string{".github/workflows/linked.yml": "ci.yml", "through": ".github"} {
		if err := os.Symlink(to, filepath.Join(r.root, link)); err != nil {
			t.Fatal(err)
		}
	}
	commit := r.commit()
	ctx := context.Background()
	got, err := Source{}.FilesIn(ctx, r.root, commit, ".github/workflows")
	if err != nil || !slices.Equal(got, []string{".github/workflows/ci.yml"}) {
		t.Errorf("%q %v", got, err)
	}
	for _, dir := range []string{"none", ".github/none", "none/workflows"} {
		if got, err := (Source{}).FilesIn(ctx, r.root, commit, dir); err != nil || len(got) != 0 {
			t.Errorf("%s: %q %v", dir, got, err)
		}
	}
	for _, dir := range []string{"through", "through/workflows", "VERSION", "..", ""} {
		if got, err := (Source{}).FilesIn(ctx, r.root, commit, dir); err == nil {
			t.Errorf("%q is not refused: %q", dir, got)
		}
	}
}
