package ship

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf8"

	gitadapter "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	know "github.com/fapost-reel/reel/domain/knowledge"
)

// What the program writes into the knowledge is part of its patch, and ship takes it from there.
func TestTheKnowledgeIsSettledInItsOwnPatch(t *testing.T) {
	const added, kept = ".ai/knowledge/new.md", ".ai/knowledge/RULES.md"
	w := newWorld(t)
	w.ship.Knows = gitadapter.KnowledgeOf
	write(t, w.node, "code.go", "package a\n\n// done\n")
	write(t, w.node, "pkg/new.go", "package pkg\n")
	if err := os.Remove(filepath.Join(w.node, "old.txt")); err != nil {
		t.Fatal(err)
	}
	change, err := artifacts.ParseChange(w.snapshot("Did it."))
	if err != nil {
		t.Fatal(err)
	}
	write(t, w.node, added, "# new\n")
	write(t, w.node, ".ai/knowledge/latin1.md", "caf\xe9\n")
	write(t, w.node, "code.go", "package a\n\n// more\n")
	write(t, w.node, "stray.txt", "stray\n")
	git(t, w.node, "add", "-A")
	// Not UTF-8, so taken as ship's own inputs are: as binary.
	git(t, w.node, "config", "core.attributesFile", filepath.Join(w.node, ".git", "attributes"))
	write(t, w.node, ".git/attributes", "latin1.md -diff\n")
	written, err := artifacts.ParseChange(w.fromIndex("Written."))
	if err != nil {
		t.Fatal(err)
	}

	left, err := w.ship.Left(context.Background(), w.person, change)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := left.Tree["pkg/new.go"]; !ok || !left.Tree["code.go"].Regular {
		t.Errorf("as the change left it: %v", left.Tree)
	}
	if _, ok := left.Tree["old.txt"]; ok {
		t.Error("a removed file is there")
	}

	got, inTree, err := w.ship.Settle(context.Background(), w.person, w.node, change, written, func(after know.Base, outside []string) (know.Edits, error) {
		if string(after.Docs[added]) != "# new\n" || after.Tree["code.go"] != left.Tree["code.go"] || after.Tree["stray.txt"].Object != "" {
			t.Errorf("judged: %q %v", after.Docs[added], after.Tree)
		}
		if !slices.Equal(outside, []string{"code.go"}) {
			t.Errorf("outside: %v", outside)
		}
		return know.Edits{added: []byte("# new\nreviewed\n")}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !inTree {
		t.Error("the tree is not written")
	}
	if got.Summary != "Written." || got.Base != w.base || got.Tree == written.Tree || !utf8.ValidString(got.Patch) {
		t.Fatalf("%+v", got)
	}
	if after, err := w.ship.Left(context.Background(), w.person, got); err != nil || string(after.Docs[added]) != "# new\nreviewed\n" {
		t.Errorf("the patch holds %q, %v", after.Docs[added], err)
	}
	// The patch gives its tree, and only the edited document differs from what the agent wrote.
	reading, err := w.ship.Reading(context.Background(), w.person, w.base, got.Tree, got.Patch)
	if err != nil {
		t.Fatal(err)
	}
	if string(reading.Edited[kept]) != "" || !slices.Contains(reading.Files, "stray.txt") {
		t.Errorf("%+v", reading)
	}

	same, _, err := w.ship.Settle(context.Background(), w.person, w.node, change, written, func(know.Base, []string) (know.Edits, error) { return nil, nil })
	if err != nil || same != written {
		t.Errorf("without edits: %+v %v", same, err)
	}
	refused := know.Refusal("no")
	if _, _, err := w.ship.Settle(context.Background(), w.person, w.node, change, written, func(know.Base, []string) (know.Edits, error) { return nil, refused }); err != refused {
		t.Errorf("a refusal: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil || len(entries) != 0 {
		t.Errorf("left in the scratch directory: %v %v", entries, err)
	}
}

// The documents of the run's tree are written as the patch has them: all of them or none, only over
// what was judged, never through a link, in the line ends and with the mode they have.
func TestTheTreeGetsTheSettledDocuments(t *testing.T) {
	const added, kept = ".ai/knowledge/new.md", ".ai/knowledge/RULES.md"
	edits := know.Edits{added: []byte("# new\nreviewed\n"), kept: []byte("# Rules\nreviewed\n")}
	for name, c := range map[string]struct {
		spoil          func(t *testing.T, tree string)
		inTree         bool
		added, ofRules string
	}{
		"as judged": {nil, true, "# new\nreviewed\n", "# Rules\nreviewed\n"},
		"CRLF on disk": {func(t *testing.T, tree string) {
			write(t, tree, added, "# new\r\n")
			write(t, tree, kept, "# Rules\r\n")
		}, true, "# new\r\nreviewed\r\n", "# Rules\r\nreviewed\r\n"},
		"written already":   {func(t *testing.T, tree string) { write(t, tree, added, "# new\nreviewed\n") }, true, "# new\nreviewed\n", "# Rules\nreviewed\n"},
		"changed meanwhile": {func(t *testing.T, tree string) { write(t, tree, added, "mine\n") }, false, "mine\n", "# Rules\n"},
		"removed":           {func(t *testing.T, tree string) { must(t, os.Remove(filepath.Join(tree, added))) }, false, "", "# Rules\n"},
		"a link in its place": {func(t *testing.T, tree string) {
			write(t, tree, "elsewhere.md", "# new\n")
			must(t, os.Remove(filepath.Join(tree, added)))
			must(t, os.Symlink("../../elsewhere.md", filepath.Join(tree, added)))
		}, false, "# new\n", "# Rules\n"},
		"a linked folder": {func(t *testing.T, tree string) {
			must(t, os.Rename(filepath.Join(tree, ".ai", "knowledge"), filepath.Join(tree, ".ai", "real")))
			must(t, os.Symlink("real", filepath.Join(tree, ".ai", "knowledge")))
		}, false, "# new\n", "# Rules\n"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.ship.Knows = gitadapter.KnowledgeOf
			write(t, w.node, "code.go", "package a\n\n// done\n")
			change, err := artifacts.ParseChange(w.snapshot("Did it."))
			must(t, err)
			write(t, w.node, added, "# new\n")
			write(t, w.node, kept, "# Rules\n")
			written, err := artifacts.ParseChange(w.snapshot("Written."))
			must(t, err)
			must(t, os.Chmod(filepath.Join(w.node, kept), 0o755))
			if c.spoil != nil {
				c.spoil(t, w.node)
			}
			got, inTree, err := w.ship.Settle(context.Background(), w.person, w.node, change, written,
				func(know.Base, []string) (know.Edits, error) { return edits, nil })
			if err != nil || inTree != c.inTree || got.Tree == written.Tree {
				t.Fatalf("in the tree %v, %v", inTree, err)
			}
			for path, want := range map[string]string{added: c.added, kept: c.ofRules} {
				if content, _ := os.ReadFile(filepath.Join(w.node, path)); string(content) != want {
					t.Errorf("%s holds %q, want %q", path, content, want)
				}
			}
			if info, err := os.Stat(filepath.Join(w.node, kept)); err != nil || info.Mode().Perm() != 0o755 {
				t.Errorf("the mode: %v %v", info, err)
			}
			if left, _ := filepath.Glob(filepath.Join(w.node, ".ai", "knowledge", "*.reel-*")); len(left) != 0 {
				t.Errorf("left: %v", left)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
