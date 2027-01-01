package main

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

var signed = []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}

// Decisions go from the leader, wired as the daemon wires it, to a merge with the real database, git
// and ship, in a repository with no check; and a set whose text moved on the default branch meanwhile
// is left open.
func TestDecisionsGoToAMergeAndAMovedTextDoesNot(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	doc := func(id, status string, more ...string) string {
		return "---\n" + strings.Join(append([]string{"id: " + id, "type: feature", "status: " + status, "summary: S.", "domains: [core]"}, more...), "\n") + "\n---\nbody\n"
	}
	at := func(name string) string { return filepath.Join(repo.path, ".ai", "knowledge", "features", name+".md") }
	for _, name := range []string{"feature-a", "feature-b"} {
		put(t, at(name), doc(name, "proposed"))
	}
	push := func(message string) {
		gitOut(t, repo.path, nil, "add", "-A")
		gitOut(t, repo.path, signed, "commit", "-qm", message)
		gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	}
	push("proposals")
	fake := &fakeForge{address: repo.bare, unchecked: true}

	ctx, cancel := context.WithCancel(context.Background())
	store, err := sqlite.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	engine := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(data),
		Tasks: jig.Tasks{Now: time.Now}, Source: git.Source{Copies: copies(data)}, Now: time.Now}
	leading := newStarter(engine, data, &machine{forge: merging{fake, t}, sandbox: openSandbox{}, trees: plainTrees{t},
		poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: time.Second, mergeNoChecks: 200 * time.Millisecond},
		slog.New(slog.NewTextHandler(t.Output(), nil)))
	stopped := make(chan struct{})
	go func() { defer close(stopped); leading.run(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped; _ = store.Close() })

	project, err := engine.AddProject(ctx, repo.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetTrust(ctx, project.ID, "", true); err != nil {
		t.Fatal(err)
	}
	if err := engine.SetAccount(ctx, project.ID, "ada"); err != nil {
		t.Fatal(err)
	}
	decide := func(id string) nodes.FileChange {
		t.Helper()
		read, err := leading.leader.ReadKnowledge(ctx, project.ID)
		if err != nil || read.Why != "" || read.Stale {
			t.Fatalf("%q, %v", read.Why, err)
		}
		path := ".ai/knowledge/features/" + id + ".md"
		sent, err := leading.leader.SendDecisions(ctx, project.ID, []knowledge.Decision{
			{Verdict: knowledge.Accepted, ID: id, Path: path, Shown: knowledge.Shown(read.Base, path)}})
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	ended := func(id string) (c nodes.FileChange) {
		t.Helper()
		for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
			if err := store.Read(ctx, func(tx nodes.Tx) (err error) { c, err = tx.FileChange(id); return err }); err != nil {
				t.Fatal(err)
			}
			if !c.State.UnderWay() {
				return c
			}
			if time.Now().After(deadline) {
				t.Fatalf("still %s: %+v", c.State, c)
			}
		}
	}
	mine, work := repo.gitFiles(t), doc("feature-a", "proposed")
	first := gitOut(t, repo.bare, nil, "rev-parse", "main")

	got := ended(decide("feature-a").ID)
	merged, _ := fake.merges()
	if got.State != nodes.ChangeMerged || !slices.Equal(merged, []string{got.Commit}) {
		t.Fatalf("%s %q, merged %v", got.State, got.Reason, merged)
	}
	if changed := gitOut(t, repo.bare, nil, "diff-tree", "-r", "--name-only", strings.TrimSpace(first), "main"); changed != ".ai/knowledge/features/feature-a.md\n" {
		t.Errorf("changed %q", changed)
	}
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:.ai/knowledge/features/feature-a.md"); sent != doc("feature-a", "active") {
		t.Errorf("sent %q", sent)
	}
	if now, err := os.ReadFile(at("feature-a")); err != nil || string(now) != work || !maps.Equal(mine, repo.gitFiles(t)) {
		t.Errorf("the person's folder changed: %q, %v", now, err)
	}

	// The checks of the next one take a while, in which somebody changes the text below its head.
	gitOut(t, repo.path, nil, "pull", "-q", repo.bare, "main")
	fake.mu.Lock()
	fake.unchecked, fake.pending = false, 1<<30
	fake.mu.Unlock()
	second := decide("feature-b")
	put(t, at("feature-b"), doc("feature-b", "proposed")+"more\n")
	push("more")
	fake.mu.Lock()
	fake.pending = 0
	fake.mu.Unlock()
	got = ended(second.ID)
	if merged, _ := fake.merges(); got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, "feature-b") || len(merged) != 1 {
		t.Errorf("%s %q, merged %v", got.State, got.Reason, merged)
	}
}
