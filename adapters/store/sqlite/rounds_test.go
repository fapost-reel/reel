package sqlite

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// leanTasks answers for any task as a lean T2, whose readers read.
type leanTasks struct{ stubTasks }

func (leanTasks) Read(_, id string) (nodes.TaskFiles, error) {
	return nodes.TaskFiles{Brief: []byte("# " + id + "\n"), Class: process.T2, Depth: process.Lean}, nil
}

type rounds struct {
	*fixture
	run   string
	trees int
}

func leading(e *nodes.Engine) {
	source := processtest.New()
	source.Proc = processtest.Classes()
	e.Source, e.Tasks = source, leanTasks{}
}

// reopen is the daemon started again on the same database.
func (r *rounds) reopen() {
	r.Helper()
	r.must(r.store.Close())
	r.store, r.engine = engineOn(r.T, r.dir)
	leading(r.engine)
	r.must(r.engine.Recover(r.ctx, nil))
}

func (r *rounds) last() (run nodes.Run, node nodes.Node) {
	r.Helper()
	r.must(r.store.Read(r.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(r.run)
		if err != nil {
			return err
		}
		node = list[len(list)-1]
		run, err = tx.Run(r.run)
		return err
	}))
	return run, node
}

func (r *rounds) claim() nodes.Attempt {
	r.Helper()
	_, n := r.last()
	a, err := r.engine.Claim(r.ctx, n.ID)
	r.must(err)
	r.must(r.engine.Started(r.ctx, a.ID))
	return a
}

// result is what the stage the run is at writes when it does its part, and the readers find a P1.
func (r *rounds) result() executors.Result {
	r.Helper()
	run, n := r.last()
	stage, _ := run.Route.Stage(n.Stage)
	res := executors.Result{Status: executors.Completed, Kind: stage.Output, Artifact: []byte("# " + n.Stage + "\n")}
	report := func(result, findings, body string) []byte {
		return []byte("---\nresult: " + result + "\nfindings: " + findings + "\n---\n## Findings\n" + body)
	}
	switch n.Stage {
	case "implement":
		r.trees++
		var err error
		res.Artifact, err = artifacts.EncodeChange(artifacts.ChangeContent{Summary: "done", Base: strings.Repeat("0", 40),
			Tree: fmt.Sprintf("%040d", r.trees), Patch: "p"})
		r.must(err)
	case "review-behaviour":
		res.Artifact = report("failed", "1", "- P1 | a.go:1 | broken\n")
	case "review-standards":
		res.Artifact = report("passed", "0", "None\n")
	case "re-review":
		res.Artifact = report("failed", "0", "None\n## Each repaired finding\n- F1 | not repaired | still\n")
	}
	return res
}

func (r *rounds) step() {
	r.Helper()
	a := r.claim()
	r.must(r.engine.Finish(r.ctx, a.ID, r.result()))
}

// to steps until the run is at the stage.
func (r *rounds) to(stage string) {
	r.Helper()
	for range 10 {
		if _, n := r.last(); n.Stage == stage {
			return
		}
		r.step()
	}
	r.Fatal("the run does not come to " + stage)
}

func (r *rounds) count() (repairs, findings int) {
	r.Helper()
	r.must(r.store.Read(r.ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(r.run)
		for _, d := range list {
			if d.Kind == "repair" {
				repairs++
			}
		}
		if err != nil {
			return err
		}
		rows, err := tx.Findings(r.project.ID, "a")
		findings = len(rows)
		return err
	}))
	return repairs, findings
}

func newRounds(t *testing.T) *rounds {
	f := newFixture(t)
	leading(f.engine)
	return &rounds{fixture: f, run: f.manual("a").ID}
}

// The repairs are counted by decisions in the database: a restart and a lost attempt leave the count
// as it was, and there is no third repair.
func TestTheCountOfRepairsSurvivesARestart(t *testing.T) {
	r := newRounds(t)
	r.to("review-standards")
	r.step()
	for repair := 1; repair <= 2; repair++ {
		if got, _ := r.count(); got != repair {
			t.Fatalf("%d repairs, want %d", got, repair)
		}
		// The daemon dies in the repair: the attempt is lost and repeated.
		r.claim()
		r.reopen()
		r.must(r.engine.Repeat(r.ctx, r.run))
		if got, _ := r.count(); got != repair {
			t.Fatalf("after a lost attempt: %d repairs, want %d", got, repair)
		}
		r.to("re-review")
		r.reopen()
		r.step()
	}
	run, _ := r.last()
	if got, _ := r.count(); got != 2 || run.Status != nodes.RunWaiting || run.Need != nodes.NeedReview {
		t.Fatalf("%d repairs, %s %s", got, run.Status, run.Need)
	}
	r.reopen()
	var list []nodes.Finding
	r.must(r.store.Read(r.ctx, func(tx nodes.Tx) (err error) { list, err = nodes.CurrentFindings(tx, run); return err }))
	if len(list) != 1 || !list[0].Blocks() {
		t.Fatalf("%+v", list)
	}
}

// A run that is cancelled while its report is on the way records nothing of it.
func TestACancelledReviewRecordsNothing(t *testing.T) {
	r := newRounds(t)
	r.to("review-behaviour")
	a, res := r.claim(), r.result()
	r.must(r.engine.Cancel(r.ctx, r.run, "enough"))
	r.must(r.engine.Finish(r.ctx, a.ID, res))
	run, _ := r.last()
	if repairs, findings := r.count(); run.Status != nodes.RunCancelled || repairs != 0 || findings != 0 {
		t.Fatalf("%s, %d repairs, %d findings", run.Status, repairs, findings)
	}
}
