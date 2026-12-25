package claudecode

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// Consolidation changes the project's knowledge, so its report is sent with the patch.
func TestKnowledgeCarriesThePatch(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Knowledge)
	f.sandbox.act = func(tree, state string) {
		write(t, filepath.Join(tree, ".ai", "knowledge", "note.md"), "Kept.\n")
		write(t, filepath.Join(state, "out", "knowledge.md"), "Wrote one document.\n")
	}
	res := result(t, f.start(t))
	change, err := artifacts.ParseChange(res.Artifact)
	if res.Status != executors.Completed || res.Kind != artifacts.Knowledge || err != nil || !strings.Contains(change.Patch, "+Kept.") {
		t.Fatalf("%s %q %v", res.Status, res.Failure.Message, err)
	}
	if !strings.Contains(string(f.sandbox.prompt), "Reel adds the patch") {
		t.Error("the agent is not told that Reel adds the patch")
	}

	// A tree as the base has it is no result, as for a change.
	f = newRun(t, recording(t, "success"), artifacts.Knowledge)
	f.sandbox.act = outputs(t, map[string]string{"knowledge.md": "Nothing.\n"})
	if res := result(t, f.start(t)); res.Status != executors.Failed || res.Failure.Kind != executors.MissingArtifact {
		t.Errorf("an unchanged tree: %s %q", res.Status, res.Failure.Kind)
	}
}

// A recovery compares the tree with what the attempt named before it started.
func TestTreeHashNamesTheTreeAsTheAttemptDid(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
	execution := f.start(t)
	before := ""
	for _, e := range observed(execution) {
		if e.Type == "tree" {
			before = e.Message
		}
	}
	result(t, execution)
	salvage := func() (string, error) {
		return f.runtime.TreeHash(context.Background(), f.request)
	}
	stops := f.sandbox.stops
	got, err := salvage()
	if err != nil || got != before || before == "" {
		t.Fatalf("%q %v, the attempt named %q", got, err, before)
	}
	if f.sandbox.stops == stops {
		t.Error("nothing was stopped after git ran in the tree")
	}
	if left, _ := os.ReadDir(filepath.Join(f.runtime.Data, "state")); len(left) != 0 {
		t.Errorf("state directories stayed: %v", left)
	}
	write(t, filepath.Join(f.request.Tree, "more.txt"), "more\n")
	if got, err := salvage(); err != nil || got == before {
		t.Errorf("a changed tree: %q %v", got, err)
	}
	f.sandbox.stopErr = errors.New("still there")
	if _, err := salvage(); err == nil {
		t.Error("a hash while a process may still write the tree")
	}
}

func TestDiscard(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, artifacts.Specification)
	ctx := context.Background()
	if err := f.runtime.Discard(ctx, "attempt-1"); err != nil {
		t.Errorf("an attempt that left nothing: %v", err)
	}
	outside := filepath.Join(realDir(t), "keep")
	write(t, outside, "keep\n")
	state := filepath.Join(f.runtime.Data, "state", "attempt-1")
	write(t, filepath.Join(state, "locked", "file"), "x")
	if err := errors.Join(os.Symlink(filepath.Dir(outside), filepath.Join(state, "link")), os.Chmod(filepath.Join(state, "locked"), 0o500)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "..", "../state", "a/b"} {
		if err := f.runtime.Discard(ctx, id); err == nil {
			t.Errorf("%q was taken for an id", id)
		}
	}
	if err := f.runtime.Discard(ctx, "attempt-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(state); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the state directory stayed: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a link was followed: %v", err)
	}
}

func TestARefusalSaysWhy(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, artifacts.Specification)
	f.request.Executor.Provider = "openrouter"
	_, err := f.runtime.Start(context.Background(), f.request)
	if got := executors.FailureOf(err); got.Kind != executors.Configuration || got.Message == "" {
		t.Errorf("%+v", got)
	}
}

// What a pause keeps of the files is each one that differs from the base, by its name as it is, and
// listing them leaves nothing behind.
func TestTreeFilesNamesWhatDiffersFromTheBase(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	list := func() executors.Listing {
		t.Helper()
		got, err := f.runtime.TreeFiles(context.Background(), f.request)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	before := list()
	if len(before.Files) != 0 || before.Tree == "" {
		t.Fatalf("an untouched tree: %+v", before)
	}
	names := []string{"with space.txt", `a "quoted".txt`, "line\nbreak.txt", "файл.txt"}
	for _, name := range names {
		write(t, filepath.Join(f.request.Tree, name), "more\n")
	}
	write(t, filepath.Join(f.request.Tree, ".gitignore"), "ignored.log\n")
	write(t, filepath.Join(f.request.Tree, "ignored.log"), "noise\n")
	stops := f.sandbox.stops
	got := list()
	want := append(slices.Clone(names), ".gitignore")
	slices.Sort(want)
	if listed := slices.Sorted(maps.Keys(got.Files)); !slices.Equal(listed, want) || got.Tree == before.Tree {
		t.Errorf("%q", listed)
	}
	if f.sandbox.stops == stops {
		t.Error("nothing was stopped after git ran in the tree")
	}
	if left, _ := os.ReadDir(filepath.Join(f.runtime.Data, "state")); len(left) != 0 {
		t.Errorf("state directories stayed: %v", left)
	}
	write(t, filepath.Join(f.request.Tree, names[0]), "other\n")
	if again := list(); again.Files[names[0]] == got.Files[names[0]] || again.Files[names[1]] != got.Files[names[1]] {
		t.Errorf("%+v", again.Files)
	}
	f.sandbox.stopErr = errors.New("still there")
	if _, err := f.runtime.TreeFiles(context.Background(), f.request); err == nil {
		t.Error("a listing while a process may still write the tree")
	}
}
