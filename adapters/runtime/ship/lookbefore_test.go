package ship

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gitadapter "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	know "github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

// bound is a document in force with the globs, as the knowledge of a project has it.
func bound(id, globs, body string) string {
	return "---\nid: feature-" + id + "\ntype: feature\nstatus: active\npaths: [" + globs + "]\n---\n" + body
}

// looked is a world whose base has two documents, one the change has touched and one it has not.
func looked(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.ship.Knows = gitadapter.KnowledgeOf
	write(t, w.node, pays, bound("pay", "src/pay/**", "Pay.\n"))
	write(t, w.node, taxes, bound("tax", "src/tax/**", "Tax.\n"))
	write(t, w.node, shows, "#!/bin/sh\n")
	must(t, os.Chmod(filepath.Join(w.node, shows), 0o755))
	git(t, w.node, "add", "-A")
	git(t, w.node, "commit", "-qm", "documents")
	w.base = git(t, w.node, "rev-parse", "HEAD")
	git(t, w.node, "push", "-q", w.origin, "HEAD:main")
	git(t, w.person, "fetch", "-q", w.node, "HEAD")
	git(t, w.person, "update-ref", "refs/remotes/origin/main", w.base)
	return w
}

func changeOf(t *testing.T, p forge.Preview, path string) forge.FileChange {
	t.Helper()
	at := slices.IndexFunc(p.Changes, func(c forge.FileChange) bool { return c.Path == path })
	if at < 0 {
		t.Fatalf("no %s among %+v", path, p.Changes)
	}
	return p.Changes[at]
}

func TestTheShownLinesAreThoseOfTheCommit(t *testing.T) {
	t.Parallel()
	w := looked(t)
	// A key is put together here, so that no file of this repository holds one.
	key := "ghp_" + strings.Repeat("a1B2", 9)
	write(t, w.node, "tricky.txt", "--- a/code.go\n+++ b/code.go\n@@ -1 +1 @@\ndiff --git a/x b/x\n")
	write(t, w.node, "long.txt", strings.Repeat("0123456789abcdef\n", fileShown/16))
	write(t, w.node, "keys.txt", "token "+key+"\n")
	write(t, w.node, "empty.txt", "")
	write(t, w.node, taxes, bound("tax", "src/tax/**", "Tax and more.\n"))
	change := w.implement()
	write(t, w.node, pays, bound("pay", "src/pay/**, src/other/**", "Pay.\n"))
	write(t, w.node, taxes, bound("tax", "", "Tax and more.\n"))
	write(t, w.node, ".ai/knowledge/new.md", "new\n")
	if err := os.Remove(filepath.Join(w.node, ".ai/knowledge/gone.md")); err != nil {
		t.Fatal(err)
	}
	req := w.request(change, w.snapshot("Noted."))
	shown := preview(t, w, req)

	req.Run.Shown = shown.Digest
	result, _ := run(t, w.ship, req)
	commit := completed(t, result).Commit
	if sent := changed(t, w.origin, w.base, commit); !slices.Equal(shown.Files, sent) || len(shown.Changes) != len(sent) {
		t.Fatalf("shown %q and %d changes, sent %q", shown.Files, len(shown.Changes), sent)
	}
	unshown := map[string]string{
		"bin":                 "Git takes it for a binary file",
		"new dir/ünïcode.bin": "Git takes it for a binary file",
		"long.txt":            fmt.Sprintf("too long to show here: %d lines added, 0 removed", fileShown/16),
		"run.sh":              "no changed lines",
		"empty.txt":           "no changed lines",
	}
	for at, c := range shown.Changes {
		if c.Path != shown.Files[at] {
			t.Errorf("the change of %s stands at the place of %s", c.Path, shown.Files[at])
		}
		want := ""
		if unshown[c.Path] == "" {
			patch, err := tryGit(w.origin, "", "diff-tree", "-p", "--no-renames", w.base, commit, "--", c.Path)
			if err != nil {
				t.Fatal(patch)
			}
			_, want, _ = strings.Cut(patch, "\n@@ ")
			want = strings.ReplaceAll("@@ "+want, key, "[redacted]")
		}
		if c.Lines != want {
			t.Errorf("%s shows\n%q\nand the commit has\n%q", c.Path, c.Lines, want)
		}
		if why := unshown[c.Path]; (why == "") != (c.Unshown == "") || !strings.Contains(c.Unshown, why) {
			t.Errorf("%s says %q, want %q", c.Path, c.Unshown, why)
		}
	}
	if c := changeOf(t, shown, "tricky.txt"); c.Added != 4 || c.Removed != 0 {
		t.Errorf("counted %d and %d", c.Added, c.Removed)
	}
	if c := changeOf(t, shown, "code.go"); c.Added != 1 || c.Removed != 1 {
		t.Errorf("counted %d and %d", c.Added, c.Removed)
	}

	// What the verified change touched is not the knowledge stage's alone, whatever was done to it after.
	var after, unrelated []string
	for _, c := range shown.Changes {
		if c.AfterChecks {
			after = append(after, c.Path)
		}
		if c.Unrelated {
			unrelated = append(unrelated, c.Path)
		}
	}
	if want := []string{".ai/knowledge/features/pay.md", ".ai/knowledge/gone.md", ".ai/knowledge/new.md"}; !slices.Equal(after, want) {
		t.Errorf("after the checks %q, want %q", after, want)
	}
	if want := []string{".ai/knowledge/features/pay.md"}; !slices.Equal(unrelated, want) {
		t.Errorf("unrelated %q, want %q", unrelated, want)
	}
}

// noting is a looked world whose change is verified and whose knowledge stage wrote, beside what it was
// for, a document bound anew, a new one and the removal of two more.
func noting(t *testing.T) (w *world, change, written []byte) {
	t.Helper()
	w = looked(t)
	write(t, w.node, "code.go", "package a\n\n// done\n")
	write(t, w.node, taxes, bound("tax", "src/tax/**", "Tax and more.\n"))
	change = w.snapshot("Did the thing.")
	write(t, w.node, pays, bound("pay", "", "Pay.\n"))
	write(t, w.node, ".ai/knowledge/new.md", "new\n")
	write(t, w.node, ".ai/knowledge/RULES.md", "# Rules\n\nNever twice.\n")
	must(t, os.Remove(filepath.Join(w.node, ".ai/knowledge/gone.md")))
	must(t, os.Remove(filepath.Join(w.node, shows)))
	return w, change, w.snapshot("---\ntitle: Add the thing\nknowledge: Unbound the payments and wrote new.md.\n---\nNoted.\n\n" +
		"## Checked\n\n- The links of `new.md` lead somewhere\n- The sums are right\n\n## Not checked\n\n- Whether features/pay.md is bound well\n- The page on a phone\n\n" +
		"## Left for a person\n\n- Accept .ai/knowledge/new.md: it is proposed.\n- Run the migration.\n")
}

const (
	pays  = ".ai/knowledge/features/pay.md"
	taxes = ".ai/knowledge/features/tax.md"
	// shows is a file of the knowledge that may be run.
	shows = ".ai/knowledge/show.sh"
)

// leaves has the documents left out of what the stage wrote.
func (w *world) leaves(change, written []byte, judge func(know.Base) error, documents ...string) ([]byte, error) {
	w.t.Helper()
	parsed := func(b []byte) artifacts.ChangeContent {
		c, err := artifacts.ParseChange(b)
		must(w.t, err)
		return c
	}
	if judge == nil {
		judge = func(know.Base) error { return nil }
	}
	out, err := w.ship.LeaveOut(context.Background(), w.person, w.node, parsed(change), parsed(written), documents, judge)
	if err != nil {
		return nil, err
	}
	out.Summary = artifacts.WithoutKnowledge(out.Summary, documents, nil)
	content, err := artifacts.EncodeChange(out)
	must(w.t, err)
	return content, nil
}

func TestWhatIsLeftOutIsInNeitherTheCommitNorTheTree(t *testing.T) {
	t.Parallel()
	left := []string{pays, ".ai/knowledge/gone.md", ".ai/knowledge/new.md"}
	for name, spoil := range map[string]func(*testing.T, *world){
		"as the stage left it": func(*testing.T, *world) {},
		"with Windows line ends": func(t *testing.T, w *world) {
			write(t, w.node, pays, strings.ReplaceAll(bound("pay", "", "Pay.\n"), "\n", "\r\n"))
		},
		"begun before and cut off": func(t *testing.T, w *world) {
			must(t, os.Remove(filepath.Join(w.node, ".ai/knowledge/new.md")))
			write(t, w.node, pays, bound("pay", "src/pay/**", "Pay.\n"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, change, written := noting(t)
			spoil(t, w)
			judged := 0
			out, err := w.leaves(change, written, func(after know.Base) error {
				judged++
				if _, there := after.Docs[".ai/knowledge/new.md"]; there || string(after.Docs[pays]) != bound("pay", "src/pay/**", "Pay.\n") ||
					string(after.Docs[".ai/knowledge/gone.md"]) != "gone\n" || !strings.Contains(string(after.Docs[".ai/knowledge/RULES.md"]), "twice") ||
					!strings.Contains(string(after.Docs[taxes]), "and more") {
					t.Errorf("judged %q", after.Docs)
				}
				return nil
			}, left...)
			if err != nil || judged != 1 {
				t.Fatalf("%v, judged %d times", err, judged)
			}

			req := w.request(change, out)
			shown := preview(t, w, req)
			want := []string{".ai/knowledge/RULES.md", taxes, shows, "code.go"}
			if !slices.Equal(shown.Files, want) {
				t.Errorf("would send %q, want %q", shown.Files, want)
			}
			for _, said := range []string{"new.md", "pay.md", "gone.md"} {
				if strings.Contains(shown.Body, said) {
					t.Errorf("the text still speaks of %s:\n%s", said, shown.Body)
				}
			}
			for _, said := range []string{"- The sums are right", "- The page on a phone", "- Run the migration."} {
				if !strings.Contains(shown.Body, said) {
					t.Errorf("the text has lost %q:\n%s", said, shown.Body)
				}
			}
			if strings.Contains(shown.Body, "Unbound") || !strings.Contains(shown.Body, "**Knowledge.** .ai/knowledge/RULES.md") || shown.Title != "Add the thing" {
				t.Errorf("the text still speaks of what was left out:\n%s", shown.Body)
			}
			req.Run.Shown = shown.Digest
			result, _ := run(t, w.ship, req)
			commit := completed(t, result).Commit
			if sent := changed(t, w.origin, w.base, commit); !slices.Equal(sent, want) {
				t.Errorf("sent %q, want %q", sent, want)
			}
			// The project's scripts judge the run's tree, so it has to be what was sent, file for file.
			git(t, w.node, "-c", "core.autocrlf=input", "add", "-A")
			if lies, sent := git(t, w.node, "write-tree"), git(t, w.origin, "rev-parse", commit+"^{tree}"); lies != sent {
				t.Errorf("the run's tree is not what was sent: %s", git(t, w.node, "diff", "--name-status", "HEAD"))
			}
		})
	}
}

func TestNothingIsLeftOutThatWouldBeAnotherWork(t *testing.T) {
	t.Parallel()
	refused := know.Refusal("the rest does not hold")
	for name, c := range map[string]struct {
		spoil     func(*testing.T, *world)
		judge     error
		documents []string
		say       string
	}{
		"a person edited it since":        {func(t *testing.T, w *world) { write(t, w.node, pays, "mine\n") }, nil, []string{".ai/knowledge/new.md", pays}, pays},
		"a person removed it since":       {func(t *testing.T, w *world) { must(t, os.Remove(filepath.Join(w.node, pays))) }, nil, []string{pays}, pays},
		"a person wrote it again":         {func(t *testing.T, w *world) { write(t, w.node, ".ai/knowledge/gone.md", "mine\n") }, nil, []string{pays, ".ai/knowledge/gone.md"}, "gone.md"},
		"a link stands in its place":      {func(t *testing.T, w *world) { toLink(t, w, pays) }, nil, []string{pays}, pays},
		"it was verified with the change": {nil, nil, []string{pays, taxes}, "verified"},
		"it is code":                      {nil, nil, []string{"code.go"}, ".ai/knowledge/"},
		"nobody changed it":               {nil, nil, []string{".ai/knowledge/GLOSSARY.md"}, "GLOSSARY.md"},
		"it may be run, and is gone":      {nil, nil, []string{pays, shows}, "mode"},
		"none is named":                   {nil, nil, nil, "name"},
		"what remains does not hold":      {nil, refused, []string{pays}, "does not hold"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, change, written := noting(t)
			if c.spoil != nil {
				c.spoil(t, w)
			}
			before := files(t, w.node)
			_, err := w.leaves(change, written, func(know.Base) error { return c.judge }, c.documents...)
			if err == nil || !strings.Contains(err.Error(), c.say) || c.judge == nil && !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("said %v", err)
			}
			if c.judge != nil && !errors.Is(err, c.judge) {
				t.Errorf("another error than the judge's: %v", err)
			}
			if !maps.Equal(files(t, w.node), before) {
				t.Error("the tree was written all the same")
			}
			if entries, err := os.ReadDir(filepath.Join(w.ship.Data, "ship")); err != nil && !errors.Is(err, fs.ErrNotExist) || len(entries) != 0 {
				t.Errorf("left in the scratch directory: %v %v", entries, err)
			}
		})
	}
}

// toLink puts a link to the same text in the place of a file.
func toLink(t *testing.T, w *world, path string) {
	t.Helper()
	must(t, os.Rename(filepath.Join(w.node, path), filepath.Join(w.node, "elsewhere.md")))
	must(t, os.Symlink(filepath.Join(w.node, "elsewhere.md"), filepath.Join(w.node, path)))
}

// A short file that comes when the room for lines is used up is not called too long itself.
func TestAShortFileIsNotCalledTooLong(t *testing.T) {
	t.Parallel()
	w := looked(t)
	// A line is 18 bytes with its mark, and what the other files take is left free.
	long := strings.Repeat("0123456789abcdef\n", fileShown/18-40)
	for i := range allShown / fileShown {
		write(t, w.node, fmt.Sprintf("long%d.txt", i), long)
	}
	write(t, w.node, "short.txt", strings.Repeat("0123456789abcdef\n", 500))
	change := w.implement()
	shown := preview(t, w, w.request(change, w.snapshot("Noted.")))
	for i := range allShown / fileShown {
		if c := changeOf(t, shown, fmt.Sprintf("long%d.txt", i)); c.Lines == "" {
			t.Errorf("%s is not shown: %s", c.Path, c.Unshown)
		}
	}
	c := changeOf(t, shown, "short.txt")
	if c.Lines != "" || strings.Contains(c.Unshown, "too long") || !strings.Contains(c.Unshown, "before it") || !strings.Contains(c.Unshown, "500 lines added, 0 removed") {
		t.Errorf("%d bytes of lines, said %q", len(c.Lines), c.Unshown)
	}
}
