package sqlite

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// critical answers for any task as a T3.
type critical struct{ stubTasks }

func (critical) Read(_, id string) (nodes.TaskFiles, error) {
	return nodes.TaskFiles{Brief: []byte("# " + id + "\n"), Class: process.T3}, nil
}

// emptyRepository is a repository that says nothing of its process, so Reel's own holds.
func emptyRepository(t *testing.T) (root, commit string) {
	t.Helper()
	root = t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("commit", "-q", "--allow-empty", "-m", "empty")
	return root, run("rev-parse", "HEAD")
}

// AC-01: a T3 task goes from its brief to ship through the gate, on the real process and database,
// and a restart at the gate loses nothing.
func TestAT3RunGoesThroughItsGate(t *testing.T) {
	root, commit := emptyRepository(t)
	f := newFixture(t)
	real := func() {
		f.engine.Tasks, f.engine.Source = critical{}, git.Source{}
	}
	real()
	reopen := func() {
		t.Helper()
		f.must(f.store.Close())
		f.store, f.engine = engineOn(t, f.dir)
		real()
		f.must(f.engine.Recover(f.ctx, nil))
	}
	p, err := f.engine.AddProject(f.ctx, root)
	f.must(err)
	f.must(f.engine.SetTrust(f.ctx, p.ID, "", true))
	r, err := f.engine.StartManual(f.ctx, p.ID, "a", commit)
	f.must(err)

	finish := func(res executors.Result) {
		t.Helper()
		a := f.claim(r.ID)
		f.must(f.engine.Started(f.ctx, a.ID))
		f.must(f.engine.Finish(f.ctx, a.ID, res))
	}
	said := func(kind artifacts.Kind, text string) executors.Result {
		return executors.Result{Status: executors.Completed, Kind: kind, Artifact: []byte(text)}
	}
	const design = "# Design\n\n## Gate questions\n\n### Which store?\nRecommended: sqlite\n"
	finish(said(artifacts.Discovery, "# Discovery\n"))
	finish(said(artifacts.Design, design))
	finish(said(artifacts.PlanCheck, "---\nfindings: 0\n---\nNothing.\n"))

	gate := func() (string, string) {
		t.Helper()
		var g nodes.Gate
		var run nodes.Run
		f.read(func(tx nodes.Tx) (err error) {
			if run, err = tx.Run(r.ID); err != nil {
				return err
			}
			g, err = nodes.GateOf(tx, r.ID)
			return err
		})
		if run.Status != nodes.RunWaiting || run.Need != nodes.NeedGate {
			t.Fatalf("%s %s at %s", run.Status, run.Need, f.node(r.ID).Stage)
		}
		text, err := g.Text(f.ctx, f.engine.Content)
		f.must(err)
		return string(text), artifacts.Digest(text)
	}
	text, digest := gate()
	reopen()
	if again, same := gate(); again != text || same != digest || !strings.HasPrefix(text, design) {
		t.Fatalf("%q", again)
	}
	f.must(f.engine.AnswerDesign(f.ctx, r.ID, digest, nil, "Smaller."))
	reopen()
	finish(said(artifacts.Design, design+"\nSmaller.\n"))
	_, digest = gate()
	f.must(f.engine.ApproveDesign(f.ctx, r.ID, digest))
	reopen()
	var decided []nodes.Decision
	f.read(func(tx nodes.Tx) (err error) { decided, err = tx.Decisions(r.ID); return err })
	if len(decided) != 2 || decided[0].Choice != "answered" || decided[1].Choice != "approved" || !strings.HasPrefix(decided[1].Reason, digest) {
		t.Fatalf("%+v", decided)
	}
	for _, stage := range []string{"implement", "architecture-review", "verify", "consolidate"} {
		if got := f.node(r.ID).Stage; got != stage {
			t.Fatalf("at %s, want %s", got, stage)
		}
		var res executors.Result
		switch stage {
		case "implement":
			res = output(artifacts.Change)
		case "architecture-review":
			res = said(artifacts.Review, "---\nresult: passed\nfindings: 0\n---\n## Findings\nNone\n")
		case "verify":
			res = output(artifacts.Verification)
		case "consolidate":
			res = output(artifacts.Knowledge)
		}
		finish(res)
	}
	if got := f.node(r.ID).Stage; got != process.Ship {
		t.Errorf("at %s", got)
	}
}
