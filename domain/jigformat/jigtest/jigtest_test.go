package jigtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// The copy is the whole Jig its manifest says it installed, as Jig wrote it: nothing of it is
// missing, changed or added, and what is run can be run.
func TestTheCopyIsTheInstalledJig(t *testing.T) {
	m, err := jigformat.ParseManifest(Manifest(t))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != Version {
		t.Errorf("the copy is Jig %s, the package says %s", m.Version, Version)
	}
	root := filepath.Join(testdata(t), "jig")
	found := map[string]fs.FileMode{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		found[inProject(filepath.ToSlash(rel))] = info.Mode()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// The manifest itself and the files that hold Jig's hooks among settings are not in its list.
	unlisted := []string{".ai/manifest"}
	for _, hook := range m.Hooks {
		unlisted = append(unlisted, hook.Path)
	}
	for _, path := range unlisted {
		if _, there := found[path]; !there {
			t.Errorf("%s is missing", path)
		}
		delete(found, path)
	}
	if len(m.Files) == 0 || len(m.Hooks) != 2 {
		t.Errorf("the manifest lists %d files and %d hooks", len(m.Files), len(m.Hooks))
	}
	run := 0
	for _, file := range m.Files {
		mode, there := found[file.Path]
		if !there {
			t.Errorf("%s is missing", file.Path)
			continue
		}
		delete(found, file.Path)
		top, rest, _ := strings.Cut(file.Path, "/")
		content, err := os.ReadFile(filepath.Join(root, strings.TrimPrefix(top, "."), filepath.FromSlash(rest)))
		if err != nil {
			t.Fatal(err)
		}
		if got := jigformat.BlobHash(file.Hash, content); got != file.Hash {
			t.Errorf("%s hashes to %s, Jig wrote %s", file.Path, got, file.Hash)
		}
		if name, ok := strings.CutPrefix(file.Path, ".ai/scripts/"); ok && (name == "jig" || strings.HasSuffix(name, "-hook")) {
			run++
			if mode&0o111 == 0 {
				t.Errorf("%s cannot be run", file.Path)
			}
		}
	}
	if run != 5 {
		t.Errorf("%d of jig and its hooks are listed, want 5", run)
	}
	for path := range found {
		t.Errorf("%s is not of the installed Jig", path)
	}

	s, err := jigformat.FindSection(Instructions(t), jigformat.JigBegin, jigformat.JigEnd)
	if err != nil || !s.Found {
		t.Fatal(s.Found, err)
	}
	if got := jigformat.BlobHash(m.Section.Hash, s.Inside()); got != m.Section.Hash {
		t.Errorf("the section of the instructions hashes to %s, Jig wrote %s", got, m.Section.Hash)
	}
	if !strings.HasPrefix(string(s.Head), "# ") || strings.TrimSpace(string(s.Tail)) == "" {
		t.Errorf("the instructions have no lines of the project's own: %q before, %q after", s.Head, s.Tail)
	}
}
