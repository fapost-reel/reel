package sqlite

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// riskiest answers for any task as a T4.
type riskiest struct{ stubTasks }

func (riskiest) Read(_, id string) (nodes.TaskFiles, error) {
	return nodes.TaskFiles{Brief: []byte("# " + id + "\n"), Class: process.T4}, nil
}

// AC-01: a T4 task goes from its brief to ship through the gate of its three texts, on the real
// process and database, and a restart at the gate, after a remark and after the yes loses nothing.
func TestAT4RunGoesThroughItsGate(t *testing.T) {
	root, commit := emptyRepository(t)
	f := newFixture(t)
	real := func() {
		f.engine.Tasks, f.engine.Source = riskiest{}, git.Source{}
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

	finish := func(stage string, res executors.Result) {
		t.Helper()
		if got := f.node(r.ID).Stage; got != stage {
			t.Fatalf("at %s, want %s", got, stage)
		}
		a := f.claim(r.ID)
		f.must(f.engine.Started(f.ctx, a.ID))
		f.must(f.engine.Finish(f.ctx, a.ID, res))
	}
	said := func(kind artifacts.Kind, text string) executors.Result {
		return executors.Result{Status: executors.Completed, Kind: kind, Artifact: []byte(text)}
	}
	const design = "# Design\n\n## Gate questions\n\n### Which store?\nRecommended: sqlite\n"
	finish("discover", said(artifacts.Discovery, "# Discovery\n"))
	finish("specify", said(artifacts.Specification, "# Specification\n"))
	finish("alternatives", said(artifacts.Alternatives, "# Alternatives\n"))
	finish("design", said(artifacts.Design, design))
	finish("plan-check", said(artifacts.PlanCheck, "---\nfindings: 0\n---\nNothing.\n"))

	gate := func() (artifacts.GateTexts, string) {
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
		return artifacts.DecodeGate(text), artifacts.Digest(text)
	}
	texts, digest := gate()
	reopen()
	if again, same := gate(); same != digest || string(again.Specification) != "# Specification\n" ||
		string(again.Alternatives) != "# Alternatives\n" || !strings.HasPrefix(string(texts.Design), design) {
		t.Fatalf("%q", again.Encode())
	}
	f.must(f.engine.AnswerDesign(f.ctx, r.ID, digest, nil, "Narrower.", artifacts.Specification))
	reopen()
	finish("specify", said(artifacts.Specification, "# Specification\n\nNarrower.\n"))
	finish("alternatives", said(artifacts.Alternatives, "# Alternatives\n\nAgain.\n"))
	finish("design", said(artifacts.Design, design+"\nNarrower.\n"))
	texts, digest = gate()
	if string(texts.Specification) != "# Specification\n\nNarrower.\n" {
		t.Errorf("%q", texts.Specification)
	}
	f.must(f.engine.ApproveDesign(f.ctx, r.ID, digest))
	reopen()
	var decided []nodes.Decision
	f.read(func(tx nodes.Tx) (err error) { decided, err = tx.Decisions(r.ID); return err })
	if len(decided) != 2 || decided[0].Choice != "answered" || decided[1].Choice != "approved" || !strings.HasPrefix(decided[1].Reason, digest) {
		t.Fatalf("%+v", decided)
	}
	clean := said(artifacts.Review, "---\nresult: passed\nfindings: 0\n---\n## Findings\nNone\n")
	finish("implement", output(artifacts.Change))
	finish("review-behaviour", clean)
	finish("review-standards", clean)
	finish("verify", output(artifacts.Verification))
	finish("consolidate", output(artifacts.Knowledge))
	if got := f.node(r.ID).Stage; got != process.Ship {
		t.Errorf("at %s", got)
	}
}
