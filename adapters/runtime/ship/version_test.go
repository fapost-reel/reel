package ship

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/reach"
)

// versioned is a world whose base commit holds what declare puts into the person's folder, on the
// forge and in the node's tree alike.
func versioned(t *testing.T, declare func(dir string)) *world {
	t.Helper()
	w := newWorld(t)
	declare(w.person)
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "version")
	w.base = git(t, w.person, "rev-parse", "HEAD")
	git(t, w.person, "push", "-q", w.origin, "main")
	git(t, w.node, "pull", "-q")
	return w
}

func link(t *testing.T, target, path string) {
	t.Helper()
	_ = os.Remove(path)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestTheSentCommitSaysWhetherItRaisesTheVersion(t *testing.T) {
	t.Parallel()
	plain := func(version string) func(string) {
		return func(dir string) { write(t, dir, "VERSION", version+"\n") }
	}
	none, unknown := artifacts.VersionChange{Known: true}, artifacts.VersionChange{}
	long := strings.Repeat("a", 150)
	for name, c := range map[string]struct {
		base func(dir string)
		work func(w *world)
		want artifacts.VersionChange
	}{
		"a raise": {plain("1.0.0"), func(w *world) { write(t, w.node, "VERSION", "1.1.0\n") },
			artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "1.1.0"}},
		"an ordinary change": {plain("1.0.0"), func(w *world) { write(t, w.node, "code.go", "package a\n\n// done\n") }, none},
		"a file in a folder": {
			func(dir string) { write(t, dir, "scripts/VERSION", "0.1.0\n") },
			func(w *world) { write(t, w.node, "scripts/VERSION", "0.2.0\n") },
			artifacts.VersionChange{Known: true, File: "scripts/VERSION", Old: "0.1.0", New: "0.2.0"}},
		// Compared whole, shown short.
		"a long version": {plain(long + "1"), func(w *world) { write(t, w.node, "VERSION", long+"2\n") },
			artifacts.VersionChange{Known: true, File: "VERSION", Old: long[:100], New: long[:100]}},
		// The link itself is as it was; what it names is not.
		"a link in place of a version file": {
			func(dir string) {
				write(t, dir, "number", "1.0.0\n")
				link(t, "number", filepath.Join(dir, "VERSION"))
			},
			func(w *world) { write(t, w.node, "number", "1.1.0\n") }, unknown},
		"a file turned into a link": {plain("1.0.0"), func(w *world) { link(t, "code.go", filepath.Join(w.node, "VERSION")) }, unknown},
		"a folder in place of a version file": {
			func(dir string) { write(t, dir, "package.json/a", "a\n") },
			func(w *world) { write(t, w.node, "package.json/a", "b\n") }, unknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := versioned(t, c.base)
			c.work(w)
			change := w.snapshot("Did the thing.")
			// What the checkout holds is not what is sent.
			write(t, w.person, "composer.json", "{\"version\": \"9.0.0\"}\n")
			result, _ := run(t, w.ship, w.request(change, change))
			if got := completed(t, result).Version; got != c.want {
				t.Errorf("%+v, not %+v", got, c.want)
			}
		})
	}
}

func TestABranchThatIsOnlyKeptSaysSoToo(t *testing.T) {
	t.Parallel()
	w := versioned(t, func(dir string) { write(t, dir, "VERSION", "1.0.0\n") })
	write(t, w.node, "VERSION", "2.0.0\n")
	change := w.snapshot("Did the thing.")
	req := w.request(change, change)
	req.Run.Reach = reach.Commit
	result, _ := run(t, w.ship, req)
	if got := completed(t, result).Version; got != (artifacts.VersionChange{Known: true, File: "VERSION", Old: "1.0.0", New: "2.0.0"}) {
		t.Errorf("%+v", got)
	}
}
