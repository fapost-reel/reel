package acts_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	glossary = "# Glossary\n\n## Order\n\nWhat a customer buys.\n"
	rules    = "# Rules and Invariants\n\n- Money is in cents. Source: money.js\n"
)

// read is a folder without Jig for which an agent proposed two documents, and the look at it.
func read(t *testing.T) (*fixture, string, acts.Looked) {
	t.Helper()
	f := newFixture(t)
	f.acts.Folder = &folder{}
	root, err := filepath.EvalSymlinks(t.TempDir())
	f.must(err)
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "config", "user.name", "Ada")
	gitIn(t, root, "config", "user.email", "ada@example.invalid")
	f.must(os.WriteFile(filepath.Join(root, "money.js"), []byte("cents\n"), 0o644))
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "first")
	f.must(f.engine.SetTrust(f.ctx, "", root, true))
	f.keep(root, "", map[string]string{attach.Glossary: glossary, attach.Rules: rules})
	seen, err := f.acts.Look(f.ctx, "", root, nil)
	f.must(err)
	if seen.Plan == nil || seen.Reading == nil || len(seen.Reading.Documents) != 2 {
		t.Fatalf("%+v", seen)
	}
	return f, root, seen
}

func (f *fixture) keep(root, project string, documents map[string]string) {
	f.Helper()
	content, err := json.Marshal(attach.Reading{Commit: "c", Documents: documents})
	f.must(err)
	f.must(f.engine.KeepReading(f.ctx, root, project, content))
}

func (f *fixture) kept(root string) bool {
	f.Helper()
	_, err := f.engine.ReadingOf(f.ctx, root)
	if errors.Is(err, nodes.ErrNotFound) {
		return false
	}
	f.must(err)
	return true
}

// decided is a press that accepts the paths and leaves out the other documents that were shown.
func decided(seen acts.Looked, accept ...string) acts.Shown {
	out := asShown(seen)
	for path, text := range seen.Reading.Documents {
		out.Decisions = append(out.Decisions, acts.Decision{Path: path, Digest: attach.TextDigest(text), Accept: slices.Contains(accept, path)})
	}
	return out
}

// untouched is all of a folder a refused press must leave as it was.
func untouched(t *testing.T, root string) string {
	t.Helper()
	return gitIn(t, root, "status", "--porcelain", "--untracked-files=all") + gitIn(t, root, "for-each-ref") + gitIn(t, root, "config", "--list", "--local")
}

func form(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("../../../domain/attach/kit/knowledge", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

func TestOnlyAcceptedTextIsInTheCommitAndTheRestIsTheEmptyForm(t *testing.T) {
	f, root, seen := read(t)
	done, err := f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary))
	f.must(err)
	at := func(path string) string { return gitIn(t, root, "show", "reel/attach:"+path) }
	if done.Branch.State != attach.BranchWaits || at(attach.Glossary) != strings.TrimSpace(glossary) {
		t.Errorf("%+v %q", done.Branch, at(attach.Glossary))
	}
	// Left out and never proposed: the empty form, never absent.
	for path, name := range map[string]string{attach.Rules: "RULES.md", attach.Architecture: "ARCHITECTURE.md"} {
		if at(path) != form(t, name) {
			t.Errorf("%s is %q", path, at(path))
		}
	}
	if f.kept(root) {
		t.Error("the documents stay after the commit")
	}
}

func TestAYesThatIsNotForWhatIsKeptDoesNothing(t *testing.T) {
	for name, press := range map[string]func(*fixture, string, acts.Looked) acts.Shown{
		"no decision at all": func(_ *fixture, _ string, seen acts.Looked) acts.Shown { return asShown(seen) },
		"one is missing": func(_ *fixture, _ string, seen acts.Looked) acts.Shown {
			out := decided(seen, attach.Glossary)
			out.Decisions = out.Decisions[:1]
			return out
		},
		"one too many": func(_ *fixture, _ string, seen acts.Looked) acts.Shown {
			out := decided(seen)
			out.Decisions = append(out.Decisions, acts.Decision{Path: attach.Architecture, Digest: attach.TextDigest(""), Accept: true})
			return out
		},
		"one twice": func(_ *fixture, _ string, seen acts.Looked) acts.Shown {
			out := decided(seen)
			out.Decisions[1] = out.Decisions[0]
			return out
		},
		"another text": func(_ *fixture, _ string, seen acts.Looked) acts.Shown {
			out := decided(seen, attach.Glossary, attach.Rules)
			out.Decisions[0].Digest = attach.TextDigest("# Glossary\n")
			return out
		},
		"read anew since": func(f *fixture, root string, seen acts.Looked) acts.Shown {
			out := decided(seen, attach.Glossary)
			f.keep(root, "", map[string]string{attach.Glossary: "# Glossary\n\nSomething else.\n", attach.Rules: rules})
			return out
		},
		"main moved": func(f *fixture, root string, seen acts.Looked) acts.Shown {
			gitIn(f.T, root, "commit", "-q", "--allow-empty", "-m", "moved")
			return decided(seen, attach.Glossary)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, root, seen := read(t)
			shown := press(f, root, seen)
			before := untouched(t, root)
			_, err := f.acts.Connect(f.ctx, "", root, shown)
			if !errors.Is(err, attach.ErrMoved) || untouched(t, root) != before || branches(t, root) != "" || !f.kept(root) {
				t.Errorf("%v %q", err, branches(t, root))
			}
		})
	}
}

func TestDecisionsWithNothingKeptDoNothing(t *testing.T) {
	f, root, seen := read(t)
	shown := decided(seen, attach.Glossary)
	f.must(f.acts.ForgetConnection(f.ctx, root))
	if f.kept(root) {
		t.Fatal("forgotten and kept")
	}
	// The answer went with the connection, so it is given again.
	f.must(f.engine.SetTrust(f.ctx, "", root, true))
	if _, err := f.acts.Connect(f.ctx, "", root, shown); !errors.Is(err, attach.ErrMoved) || branches(t, root) != "" {
		t.Errorf("%v", err)
	}
}

func TestAFailedCommitKeepsTheDocumentsAndAMadeOneTakesThem(t *testing.T) {
	f, root, seen := read(t)
	f.must(os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("mine\n"), 0o644))
	if _, err := f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary)); err == nil || !f.kept(root) || branches(t, root) != "" {
		t.Errorf("%v", err)
	}
	f.must(os.Remove(filepath.Join(root, "CLAUDE.md")))
	// A project of the list as well.
	_, err := f.engine.AddProject(f.ctx, root)
	f.must(err)
	if f.kept(root) {
		t.Fatal("added without changing it, and the documents are kept")
	}
	f.keep(root, "listed", map[string]string{attach.Glossary: glossary})
	seen, err = f.acts.Look(f.ctx, "", root, nil)
	f.must(err)
	_, err = f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary))
	f.must(err)
	if f.kept(root) || branches(t, root) == "" {
		t.Error("the documents of a listed project stay")
	}
	// A second press with decisions: the branch stands, and the answer was not used.
	var why acts.Refusal
	if _, err := f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary)); !errors.As(err, &why) || !strings.Contains(err.Error(), "not used") {
		t.Errorf("%v", err)
	}
}

func TestADocumentTheProjectHasByNowIsNotOffered(t *testing.T) {
	f, root, _ := read(t)
	f.must(os.MkdirAll(filepath.Join(root, ".ai/knowledge"), 0o755))
	f.must(os.WriteFile(filepath.Join(root, attach.Rules), []byte("ours\n"), 0o644))
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-qm", "our rules")
	seen, err := f.acts.Look(f.ctx, "", root, nil)
	f.must(err)
	if _, offered := seen.Reading.Documents[attach.Rules]; offered || len(seen.Reading.Documents) != 1 {
		t.Fatalf("%+v", seen.Reading.Documents)
	}
	_, err = f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary))
	f.must(err)
	if got := gitIn(t, root, "show", "reel/attach:"+attach.Rules); got != "ours" {
		t.Errorf("%q", got)
	}
}

// reading stands for the leader whose agent reads the folder.
type reading struct{ released int }

func (r *reading) HoldFolder(string) (func(), error) {
	return nil, errors.New("An agent is reading this folder. Stop it first.")
}

func TestNothingIsDoneWithAFolderAnAgentReads(t *testing.T) {
	f, root, seen := read(t)
	f.acts.Places = &reading{}
	before := untouched(t, root)
	for name, press := range map[string]func() error{
		"connect":            func() error { _, err := f.acts.Connect(f.ctx, "", root, decided(seen, attach.Glossary)); return err },
		"connect without it": func() error { _, err := f.acts.Connect(f.ctx, "", root, asShown(seen)); return err },
		"forget":             func() error { return f.acts.ForgetConnection(f.ctx, root) },
		"add":                func() error { _, err := f.acts.AddProject(f.ctx, "", root); return err },
	} {
		var why acts.Refusal
		if err := press(); !errors.As(err, &why) || !strings.Contains(err.Error(), "Stop it first") {
			t.Errorf("%s: %v", name, err)
		}
		if untouched(t, root) != before || !f.kept(root) || branches(t, root) != "" || f.projects() != 1 {
			t.Errorf("%s: something was done", name)
		}
	}
}

func TestOnlyAFolderThatCouldBeConnectedIsRead(t *testing.T) {
	f, root, _ := read(t)
	link := filepath.Join(t.TempDir(), "link")
	f.must(os.Symlink(root, link))
	got, err := f.acts.Readable(f.ctx, "", link)
	if err != nil || got != root {
		t.Errorf("%q %v", got, err)
	}
	var why acts.Refusal
	if _, err := f.acts.Readable(f.ctx, "", t.TempDir()); !errors.As(err, &why) {
		t.Errorf("no repository: %v", err)
	}
	f.engine.MayAdd = func(context.Context, string) error { return nodes.Elsewhere("a project of stable") }
	if _, err := f.acts.Readable(f.ctx, "", root); !errors.Is(err, nodes.ErrElsewhere) {
		t.Errorf("the other line's: %v", err)
	}
}
