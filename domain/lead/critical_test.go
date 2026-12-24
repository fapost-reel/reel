package lead_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

const story = "I did it this way because it is right."

// criticalAgent writes what the stages of a gated route take. The first review finds a P1, and in
// a T3 the repair of it asks for T4. It is F2, after what the author noticed.
func criticalAgent() func(executors.Request) turn {
	trees, found := 0, false
	return func(req executors.Request) turn {
		res := executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: content(req.Output), Usage: usage}
		switch req.Output {
		case artifacts.Design:
			res.Artifact = []byte("# design\n\n## Gate questions\n\nNone.\n")
		case artifacts.PlanCheck:
			res.Artifact = []byte("---\nfindings: 0\n---\n# checked\n")
		case artifacts.Change:
			trees++
			summary := story + "\n## Noticed\n- P3 | z.go | WHAT THE AUTHOR NOTICED\n"
			repair := slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Findings })
			if repair && !slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Specification }) {
				summary = "---\nclass: T4\nclass_reason: money moves\n---\n" + summary
			}
			res.Artifact, _ = artifacts.EncodeChange(artifacts.ChangeContent{Summary: summary, Base: strings.Repeat("0", 40),
				Tree: fmt.Sprintf("%040d", trees), Patch: "patch " + strconv.Itoa(trees)})
		case artifacts.Review:
			switch {
			case strings.Contains(strings.Join(given(req, artifacts.Findings), ""), "charged twice"):
				res.Artifact = []byte("---\nresult: passed\nfindings: 0\n---\n## Findings\nNone\n## Each repaired finding\n- F2 | repaired | a test\n")
			case !found:
				found = true
				res.Artifact = []byte("---\nresult: failed\nfindings: 1\n---\nWHAT THE FIRST READER SAW\n## Findings\n- P1 | a.go:1 | charged twice\n")
			}
		}
		return turn{result: &res}
	}
}

// critical starts an autopilot run without stops of a new task "a" of the class.
func (w *world) critical(class process.Class) nodes.Run {
	w.t.Helper()
	w.source.Proc = processtest.Critical()
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: class}))
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
	w.trees.mu.Lock()
	w.trees.list = append(w.trees.list, workspace.Tree{Run: "tree-a", Path: "/work/trees/a"})
	w.trees.mu.Unlock()
	r, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "a", head, "/work/trees/a")
	w.must(err)
	return r
}

func given(req executors.Request, kind artifacts.Kind) (out []string) {
	for _, in := range req.Inputs {
		if in.Kind == kind {
			out = append(out, string(in.Content))
		}
	}
	return out
}

// AC-04: a reader of a T4 gets what was to be built and what was built, and nothing an author or
// another reader of the round said of it.
func TestTheReadersOfAT4AreIndependent(t *testing.T) {
	for _, class := range []process.Class{process.T4, process.T3} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.do = criticalAgent()
			r := w.critical(class)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			var newest nodes.Run
			w.read(func(tx nodes.Tx) error {
				runs, err := tx.Runs(nodes.RunFilter{Task: r.Task})
				newest = runs[len(runs)-1]
				return err
			})
			if newest.Status != nodes.RunCompleted || newest.Class != process.T4 {
				t.Fatalf("%s: %s %s", class, newest.Class, w.state(newest.ID))
			}
			// Only the readers of the T4 are its independent review, not one of the T3 before it.
			notes, err := w.engine(w.store).Notes(w.ctx, newest.ID)
			w.must(err)
			if !slices.Contains(notes, "The independent review ran on the model of the implementation: review-behaviour, review-standards, re-review.") &&
				!slices.Contains(notes, "The independent review ran on the model of the implementation: review-behaviour, review-standards.") {
				t.Errorf("%s: %q", class, notes)
			}
			var read []string
			for _, req := range w.agent.requests() {
				if req.Run.ID != newest.ID {
					continue
				}
				switch req.Stage {
				case "implement", "review-behaviour", "review-standards":
					if len(given(req, artifacts.Specification)) != 1 || len(given(req, artifacts.Design)) != 1 {
						t.Errorf("%s: %s lacks what was to be built", class, req.Stage)
					}
				}
				if req.Stage != "review-behaviour" && req.Stage != "review-standards" {
					continue
				}
				read = append(read, req.Stage)
				if len(given(req, artifacts.Review))+len(given(req, artifacts.Verification)) != 0 {
					t.Errorf("%s: %s is given a report", class, req.Stage)
				}
				for _, in := range req.Inputs {
					if strings.Contains(string(in.Content), story) || strings.Contains(string(in.Content), "WHAT THE FIRST READER SAW") ||
						strings.Contains(string(in.Content), "WHAT THE AUTHOR NOTICED") {
						t.Errorf("%s: %s is told of the author or a reader in its %s", class, req.Stage, in.Kind)
					}
				}
				// The list of an earlier run is given; what the first reader of this round found is not.
				listed := strings.Join(given(req, artifacts.Findings), "")
				if strings.Contains(listed, "charged twice") != (class == process.T3) {
					t.Errorf("%s: %s is given %q", class, req.Stage, listed)
				}
			}
			if !slices.Equal(read, []string{"review-behaviour", "review-standards"}) {
				t.Errorf("%s: %v", class, read)
			}
		})
	}
}
