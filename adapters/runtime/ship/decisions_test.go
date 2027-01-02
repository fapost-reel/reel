package ship

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectgit "github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/jigformat/jigtest"
	know "github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
)

const (
	docOne    = ".ai/knowledge/features/one.md"
	docTwo    = ".ai/knowledge/adr/two.md"
	docLinked = ".ai/knowledge/link.md"
	// A byte that is no UTF-8 and a CR show that nothing converts what is sent.
	oneBefore = "---\nstatus: proposed\n---\na\xffb\r\n"
	oneAfter  = "---\nstatus: active\n---\na\xffb\r\n"
	twoBefore = "---\nstatus: proposed\n---\nbody\n"
	twoAfter  = "---\nstatus: accepted\n---\nbody\n"
	setBranch = "task/knowledge-0123abcd"
)

// setWorld is a world whose forge holds two documents, one of them executable, a link among the
// documents and a linked folder, with the commit of a set of decisions on the two.
func setWorld(t *testing.T) (*world, nodes.Commit) {
	t.Helper()
	w, _ := copying(t)
	write(t, w.person, settings.TeamFile, teamBefore)
	write(t, w.person, docOne, oneBefore)
	write(t, w.person, docTwo, twoBefore)
	write(t, w.person, "docs/real/note.md", "note\n")
	write(t, w.person, "code.md", "code\n")
	if err := os.Chmod(filepath.Join(w.person, docTwo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("features/one.md", filepath.Join(w.person, docLinked)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../docs/real", filepath.Join(w.person, ".ai/knowledge/linked")); err != nil {
		t.Fatal(err)
	}
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "knowledge")
	git(t, w.person, "push", "-q", w.origin, "main")
	return w, nodes.Commit{
		Parent: fetched(t, w), Message: "Accept knowledge: one, two\n", At: time.Unix(1_800_000_000, 0),
		Files: []nodes.FileEdit{
			{Path: docTwo, Had: true, Before: []byte(twoBefore), After: []byte(twoAfter)},
			{Path: docOne, Had: true, Before: []byte(oneBefore), After: []byte(oneAfter)},
		},
	}
}

// What leaves is one commit that changes the decided documents to exactly their bytes and modes, and
// no other commit is built whatever the adapter is handed.
func TestOnlyDecidedDocumentsAreSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := setWorld(t)
	sha := built(t, w, c)
	if err := w.ship.Push(ctx, w.person, "ada", setBranch, c, sha, free); err != nil {
		t.Fatal(err)
	}
	if got := git(t, w.origin, "diff-tree", "-r", "--name-only", c.Parent, sha); got != docTwo+"\n"+docOne {
		t.Errorf("changed %q", got)
	}
	for path, want := range map[string]string{docOne: oneAfter, docTwo: twoAfter} {
		if got, err := tryGit(w.origin, "", "cat-file", "blob", sha+":"+path); err != nil || got != want {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
	for path, mode := range map[string]string{docOne: "100644", docTwo: "100755"} {
		if got := git(t, w.origin, "ls-tree", "--format=%(objectmode)", sha, "--", path); got != mode {
			t.Errorf("%s: mode %s", path, got)
		}
	}

	edit := func(path string, had bool, before string) nodes.FileEdit {
		return nodes.FileEdit{Path: path, Had: had, Before: []byte(before), After: []byte("x\n")}
	}
	one := c.Files[1]
	for name, files := range map[string][]nodes.FileEdit{
		"the team's file among them": {one, edit(settings.TeamFile, true, teamBefore)},
		"a file outside":             {edit("code.md", true, "code\n")},
		"a way out":                  {edit(".ai/knowledge/../../code.md", true, "code\n")},
		"a file that is no .md":      {edit(".ai/knowledge/one.sh", false, "")},
		"a new document":             {edit(".ai/knowledge/new.md", false, "")},
		"a document that is gone":    {edit(".ai/knowledge/gone.md", true, "x\n")},
		"other bytes":                {edit(docOne, true, twoBefore)},
		"a link":                     {edit(docLinked, true, "features/one.md")},
		"below a linked folder":      {edit(".ai/knowledge/linked/note.md", true, "note\n")},
		"the same one twice":         {one, one},
		"nothing":                    nil,
	} {
		other := c
		other.Files = files
		if _, err := w.ship.Build(ctx, w.person, other); err == nil {
			t.Errorf("%s: built", name)
		}
	}
	other := c
	other.Files = []nodes.FileEdit{edit(docOne, true, twoBefore)}
	if _, err := w.ship.Build(ctx, w.person, other); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("other bytes: %v", err)
	}
}

// A folder with work in it, another branch checked out, neither holds a set back nor is changed.
func TestADirtyFolderIsNeitherReadNorWritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := setWorld(t)
	sha := built(t, w, c)
	git(t, w.person, "checkout", "-q", "-b", "mine")
	write(t, w.person, docOne, "my draft\n")
	git(t, w.person, "add", docOne)
	write(t, w.person, docOne, "my later draft\n")
	write(t, w.person, docTwo, "not staged\n")
	before := files(t, w.person)
	if again := built(t, w, c); again != sha {
		t.Fatalf("another commit: %s", again)
	}
	if err := w.ship.Keep(ctx, w.person, setBranch, c, sha, free); err != nil {
		t.Fatal(err)
	}
	after := files(t, w.person)
	// The branch and its objects are all that is added.
	for name, content := range before {
		if after[name] != content {
			t.Errorf("%s changed", name)
		}
	}
	maps.DeleteFunc(after, func(name, _ string) bool { _, was := before[name]; return was })
	if got := git(t, w.person, "rev-parse", setBranch); got != sha || git(t, w.person, "rev-parse", "--abbrev-ref", "HEAD") != "mine" {
		t.Errorf("%s, added %d files", got, len(after))
	}
}

// The text that was approved is given by its own hash, or git is said to keep it no more: never
// nothing in its place, and never another object.
func TestTheApprovedTextOrNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, c := setWorld(t)
	was := git(t, w.person, "rev-parse", c.Parent+":"+docOne)
	write(t, w.person, docOne, "later\n")
	git(t, w.person, "commit", "-qam", "later")
	git(t, w.person, "push", "-q", w.origin, "main")
	tip := fetched(t, w)
	if got, had, err := w.ship.Approved(ctx, w.person, tip, was); err != nil || !had || string(got) != oneBefore {
		t.Errorf("%q %t %v", got, had, err)
	}
	// One that only the person's repository has, never pushed.
	write(t, w.person, "docs/real/note.md", "mine alone\n")
	mine := git(t, w.person, "hash-object", "-w", "docs/real/note.md")
	if got, had, err := w.ship.Approved(ctx, w.person, tip, mine); err != nil || !had || string(got) != "mine alone\n" {
		t.Errorf("%q %t %v", got, had, err)
	}
	for name, hash := range map[string]string{
		"a hash git keeps not": "1111111111111111111111111111111111111111",
		"a commit":             tip,
		"a tree":               git(t, w.person, "rev-parse", tip+"^{tree}"),
		"a name":               tip + ":" + docOne,
		"a short hash":         was[:12],
		"nothing":              "",
	} {
		if got, had, err := w.ship.Approved(ctx, w.person, tip, hash); err != nil || had || got != nil {
			t.Errorf("%s: %q %t %v", name, got, had, err)
		}
	}
}

// A document a person edited is still Jig's: in force for the same files, whole, and with the day of
// the look.
func TestJigReadsAnEditedDocument(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("node is not found")
	}
	script := jigtest.Module(t)
	ctx := context.Background()
	w, _ := copying(t)
	const doc = ".ai/knowledge/features/pay.md"
	for path, content := range map[string]string{
		settings.TeamFile: "profiles: [generic]\n", "pay/a.go": "package pay\n",
		".ai/knowledge/GLOSSARY.md": "# G\n", ".ai/knowledge/ARCHITECTURE.md": "# A\n", ".ai/knowledge/RULES.md": "# R\n",
		doc: "---\nid: feature-pay\ntype: feature\nstatus: active\nsummary: \"Оплата: як є\"\npaths:\n  - \"pay/**\"\n---\n# Pay\n",
	} {
		write(t, w.person, path, content)
	}
	// Of the world's documents one is no document of Jig.
	git(t, w.person, "rm", "-q", "--ignore-unmatch", ".ai/knowledge/gone.md")
	git(t, w.person, "add", "-A")
	git(t, w.person, "commit", "-qm", "knowledge")
	git(t, w.person, "push", "-q", w.origin, "main")
	c := nodes.Commit{Parent: fetched(t, w), Message: "Edit knowledge: feature-pay\n", At: time.Unix(1_800_000_000, 0)}
	base, err := projectgit.Source{}.Knowledge(ctx, w.person, c.Parent)
	if err != nil {
		t.Fatal(err)
	}
	edits, err := know.Decide(base, "2027-01-02", know.Decision{Verdict: know.Edited, ID: "feature-pay", Path: doc, Text: "# Pay\n\nThree tries.\n\n---\n\nSee [the rules](../RULES.md).\n"})
	if err != nil {
		t.Fatal(err)
	}
	c.Files = []nodes.FileEdit{{Path: doc, Had: true, Before: base.Docs[doc], After: edits[doc]}}
	if err := w.ship.Push(ctx, w.person, "ada", setBranch, c, built(t, w, c), free); err != nil {
		t.Fatal(err)
	}
	there := filepath.Join(t.TempDir(), "there")
	git(t, w.person, "clone", "-q", "-b", setBranch, w.origin, there)
	jig := func(args ...string) string {
		cmd := exec.Command(node, append([]string{script}, args...)...)
		cmd.Dir = there
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + there, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("jig %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	if got := jig("context", "resolve", "--no-task", "--files", "pay/a.go"); !strings.Contains(got, "required:  "+doc+"  (paths: pay/**)") {
		t.Errorf("%s", got)
	}
	jig("knowledge", "check")
	if got, err := tryGit(there, "", "show", "HEAD:"+doc); err != nil || !strings.Contains(got, "\nreviewed_at: 2027-01-02\n---\n# Pay\n\nThree tries.\n") {
		t.Errorf("%q, %v", got, err)
	}
}
