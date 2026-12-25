package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

func specsOf(t *testing.T, s Source, root, commit string) map[string]jigformat.SpecFiles {
	t.Helper()
	got, err := s.Specs(context.Background(), root, commit)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]jigformat.SpecFiles{}
	for _, spec := range got {
		out[spec.ID] = spec
	}
	return out
}

// Ported from Jig's spec-list cases, and one spec that cannot be read hides no other.
func TestSpecsOfACommit(t *testing.T) {
	t.Parallel()
	r, _ := newRepo(t, map[string]string{
		".ai/specs/whole/spec.md":      "# Whole\n",
		".ai/specs/whole/roadmap.md":   "- [ ] a\n",
		".ai/specs/whole/research.md":  "notes\n",
		".ai/specs/no-map/spec.md":     "# No map\n",
		".ai/specs/no-spec/roadmap.md": "- [ ] a\n",
		".ai/specs/neither/notes.md":   "x\n",
		".ai/specs/.hidden/spec.md":    "x\n",
		".ai/specs/plain":              "a file\n",
		".ai/specs/folder/spec.md/x":   "x\n",
		".ai/knowledge/RULES.md":       "rules\n",
	})
	if err := os.Symlink("../whole", filepath.Join(r.root, ".ai/specs/linked")); err != nil {
		t.Fatal(err)
	}
	r.write(".ai/specs/link-inside/spec.md", "# L\n")
	if err := os.Symlink("../whole/roadmap.md", filepath.Join(r.root, ".ai/specs/link-inside/roadmap.md")); err != nil {
		t.Fatal(err)
	}
	commit := r.commit()
	r.write(".ai/specs/whole/roadmap.md", "- [x] edited\n")

	got := specsOf(t, Source{}, r.root, commit)
	if len(got) != 7 {
		t.Fatalf("%v", got)
	}
	if w := got["whole"]; string(w.Spec) != "# Whole\n" || string(w.Roadmap) != "- [ ] a\n" || w.Broken != "" {
		t.Errorf("%+v", w)
	}
	if got["no-map"].Roadmap != nil || got["no-spec"].Spec != nil || got["neither"].Spec != nil || got["neither"].Broken != "" {
		t.Errorf("%+v", got)
	}
	for id, want := range map[string]string{
		"linked":      ".ai/specs/linked is a link, not a folder.",
		"link-inside": ".ai/specs/link-inside/roadmap.md is not a regular file.",
		"folder":      ".ai/specs/folder/spec.md is a folder, not a file.",
	} {
		if got[id].Broken != want {
			t.Errorf("%s: %q, want %q", id, got[id].Broken, want)
		}
	}
	// A specification is a plan, not knowledge.
	base, err := Source{}.Knowledge(context.Background(), r.root, commit)
	if err != nil || len(base.Docs) != 1 {
		t.Errorf("%q %v", base.Docs, err)
	}
	if none, commit := newRepo(t, map[string]string{"a": "x"}); len(specsOf(t, Source{}, none.root, commit)) != 0 {
		t.Error("a project with no .ai/specs has specifications")
	}
}

// The fresh commit of the default branch is often in Reel's copy alone.
func TestSpecsFromReelsCopy(t *testing.T) {
	t.Parallel()
	person, _ := newRepo(t, map[string]string{"a": "x"})
	copies := Copies{Dir: t.TempDir()}
	bare := copies.Of(person.root)
	elsewhere, commit := newRepo(t, map[string]string{".ai/specs/s/spec.md": "# S\n"})
	elsewhere.git("clone", "-q", "--bare", elsewhere.root, filepath.Join(bare, ".git"))
	got := specsOf(t, Source{Copies: copies}, person.root, commit)
	if string(got["s"].Spec) != "# S\n" {
		t.Errorf("%+v", got)
	}
}

// A link in place of a folder above would leave nothing to list, and the page would say there are none.
func TestSpecsUnderALink(t *testing.T) {
	t.Parallel()
	for _, at := range []string{".ai", ".ai/specs"} {
		r, _ := newRepo(t, map[string]string{"real/specs/s/spec.md": "# S\n"})
		if err := os.MkdirAll(filepath.Dir(filepath.Join(r.root, at)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(r.root, "real"), filepath.Join(r.root, at)); err != nil {
			t.Fatal(err)
		}
		if got, err := (Source{}).Specs(context.Background(), r.root, r.commit()); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %+v %v", at, got, err)
		}
	}
}
