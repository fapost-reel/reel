package runs_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// changed ends the node a run is at with a change of another tree each time.
func changed(e *reeltest.Env, run string, tree int) {
	e.Helper()
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: "## What changed\nIt changes.\n", Base: strings.Repeat("0", 40), Tree: fmt.Sprintf("%040d", tree), Patch: "p",
	})
	e.Must(err)
	e.Finish(e.Claim(run).ID, artifacts.Change, content)
}

// reviewed ends the node a run is at with a report of the findings and verdicts.
func reviewed(e *reeltest.Env, run string, findings []string, verdicts ...string) {
	e.Helper()
	result := "passed"
	for _, line := range append(slices.Clone(findings), verdicts...) {
		if strings.HasPrefix(line, "P0") || strings.HasPrefix(line, "P1") || strings.Contains(line, "not repaired") {
			result = "failed"
		}
	}
	body := fmt.Sprintf("---\nresult: %s\nfindings: %d\n---\n# Review\n\n## Findings\n", result, len(findings))
	for _, f := range findings {
		body += "- " + f + "\n"
	}
	if len(findings) == 0 {
		body += "None\n"
	}
	body += "\n## Each repaired finding\n"
	for _, v := range verdicts {
		body += "- " + v + "\n"
	}
	e.Finish(e.Claim(run).ID, artifacts.Review, []byte(body))
}

// stopped is a lean T2 run whose two repairs did not settle its P1s, with a P3 and a P2 beside them.
func stopped(t *testing.T) (*reeltest.Env, nodes.Run) {
	t.Helper()
	e, r := routed(t, process.T2, process.Lean)
	done(e, r.ID, "")
	changed(e, r.ID, 1)
	reviewed(e, r.ID, []string{"P3 | a.go:3 | a nit", "P1 | a.go:1 | <b>bold</b> is lost", "P1 | b.go:2 | two are one"})
	reviewed(e, r.ID, nil)
	changed(e, r.ID, 2)
	reviewed(e, r.ID, []string{"P2 | c.go | worth fixing"}, "F2 | not repaired | still lost", "F3 | repaired | the test fails without it")
	changed(e, r.ID, 3)
	reviewed(e, r.ID, nil, "F2 | not repaired | still lost")
	return e, r
}

type shownFinding struct {
	ID, Severity, Status, Where, Summary, Reason string
	Round                                        int
	Blocks                                       bool
}

type findingsRun struct {
	Findings []shownFinding
	Strip    []string
	Stages   []struct {
		Name  string
		Nodes []struct {
			ID, Status string
			Attempts   []struct{ Number int }
		}
	}
}

type roundsStop struct {
	Need, Node string
	Stop       int64
	ReReview   bool
}

func shownFindings(e *reeltest.Env, r nodes.Run) (run findingsRun, w *roundsStop) {
	e.Helper()
	page := e.Get(path(e, r))
	page.Prop(e, "run", &run)
	page.Prop(e, "waiting", &w)
	return run, w
}

func (s findingsRun) stages() (out []string) {
	for _, stage := range s.Stages {
		out = append(out, stage.Name)
	}
	return out
}

func TestARunWithoutFindingsShowsNoneAndNoReaderOfARepair(t *testing.T) {
	t.Parallel()
	e, r := routed(t, process.T2, process.Lean)
	e.Serve(e.Deps())
	run, _ := shownFindings(e, r)
	if run.Findings == nil || len(run.Findings) != 0 || slices.Contains(run.stages(), process.ReReview) {
		t.Errorf("%+v, stages %q", run.Findings, run.stages())
	}
}

func TestTheFindingsOfARunAreShown(t *testing.T) {
	t.Parallel()
	e, r := stopped(t)
	serveWith(e, &machine{e: e})
	run, w := shownFindings(e, r)

	// What blocks comes first, then by number.
	var got []string
	for _, f := range run.Findings {
		got = append(got, fmt.Sprintf("%s %s %s %s %d %v", f.ID, f.Severity, f.Status, f.Where, f.Round, f.Blocks))
	}
	want := []string{
		"F2 P1 open a.go:1 1 true",
		"F1 P3 open a.go:3 1 false",
		"F3 P1 closed b.go:2 1 false",
		"F4 P2 open c.go 2 false",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	if f := run.Findings[0]; f.Summary != "<b>bold</b> is lost" || f.Reason != "still lost" {
		t.Errorf("%+v", f)
	}

	// The reader of repairs stands behind the last review, with both of its nodes.
	stages := run.stages()
	at := slices.Index(stages, process.ReReview)
	if at < 1 || stages[at-1] != "review-standards" || len(run.Stages[at].Nodes) != 2 || len(run.Stages[at].Nodes[1].Attempts) != 1 {
		t.Fatalf("%q, %+v", stages, run.Stages)
	}
	if w == nil || w.Need != "review" || !w.ReReview || w.Node != run.Stages[at].Nodes[1].ID {
		t.Errorf("%+v", w)
	}
	// The list's strip has no segment of its own for it: its last review's shows the wait.
	if len(run.Strip) != len(stages)-1 || run.Strip[at-1] != "waiting" {
		t.Errorf("strip %q", run.Strip)
	}
	// Its row can be looked at.
	var node struct{ Stage string }
	e.Get(path(e, r)+"?node="+run.Stages[at].Nodes[0].ID).Prop(t, "node", &node)
	if node.Stage != process.ReReview {
		t.Errorf("%+v", node)
	}
}

func dismiss(e *reeltest.Env, r nodes.Run, w *roundsStop, finding, reason string) reeltest.Page {
	e.Helper()
	return e.Post(path(e, r), path(e, r)+"/dismiss", body(map[string]any{"node": w.Node, "stop": w.Stop, "finding": finding, "reason": reason}))
}

func TestAFindingIsDismissedFromThePage(t *testing.T) {
	t.Parallel()
	e, r := stopped(t)
	serveWith(e, &machine{e: e})
	_, w := shownFindings(e, r)

	for name, try := range map[string]struct {
		finding, reason, says string
		stop                  int64
	}{
		"blank reason": {finding: "F2", reason: "  ", says: "reason"},
		// Long enough that a session cookie would lose the refusal if the text were kept in it.
		"too long":   {finding: "F2", reason: strings.Repeat("x", 6000), says: "1000 characters"},
		"a P3":       {finding: "F1", reason: "no", says: "F1"},
		"no such id": {finding: "F9", reason: "no", says: "F9"},
		"moved on":   {finding: "F2", reason: "no", says: "moved on", stop: -1},
	} {
		at := *w
		at.Stop += try.stop
		if said := refusal(e, dismiss(e, r, &at, try.finding, try.reason), "action"); !strings.Contains(said, try.says) {
			t.Errorf("%s: %q", name, said)
		}
	}
	other := e.AddProject("other")
	foreign := e.Post(path(e, r), "/projects/"+other.ID+"/runs/"+r.ID+"/dismiss", body(map[string]any{"node": w.Node, "stop": w.Stop, "finding": "F2", "reason": "no"}))
	if foreign.Status != 404 || decisions(e, r.ID, "dismiss") != 0 {
		t.Errorf("another project: %d", foreign.Status)
	}

	page := dismiss(e, r, w, "F2", " it cannot happen ")
	if said := refusal(e, page, "action"); said != "" || e.Node(r.ID).Stage != "verify" || decisions(e, r.ID, "dismiss") != 1 {
		t.Fatalf("%q at %s", said, e.Node(r.ID).Stage)
	}
	run, _ := shownFindings(e, r)
	i := slices.IndexFunc(run.Findings, func(f shownFinding) bool { return f.ID == "F2" })
	if f := run.Findings[i]; f.Status != "dismissed" || f.Reason != "it cannot happen" || f.Blocks {
		t.Errorf("%+v", f)
	}
}

// oldRun is a run whose route has no reader of repairs, stopped at its first failed report.
func oldRun(t *testing.T) (*reeltest.Env, nodes.Run) {
	t.Helper()
	proc := processtest.Classes()
	route := proc.Depths[process.Lean][process.T2]
	route.ReReview = process.Stage{}
	proc.Depths[process.Lean][process.T2] = route
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: proc}
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: process.T2, Depth: process.Lean}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	for _, front := range []string{"", "", "result: failed"} {
		done(e, r.ID, front)
	}
	return e, r
}

// A run begun before there were repairs keeps its buttons: it records nothing to dismiss and is
// read again as before.
func TestAnOldRunHasNoReaderOfARepair(t *testing.T) {
	t.Parallel()
	e, r := oldRun(t)
	serveWith(e, &machine{e: e})
	run, w := shownFindings(e, r)
	if w == nil || w.Need != "review" || w.ReReview || len(run.Findings) != 0 {
		t.Fatalf("%+v %+v", w, run.Findings)
	}
	if said := refusal(e, dismiss(e, r, w, "F1", "no"), "action"); said == "" {
		t.Error("dismissed a finding of a run that records none")
	}
	page := e.Post(path(e, r), path(e, r)+"/repeat", body(map[string]any{"node": w.Node, "stop": w.Stop}))
	if said := refusal(e, page, "action"); said != "" || e.Node(r.ID).Stage != "review-behaviour" {
		t.Errorf("%q at %s", said, e.Node(r.ID).Stage)
	}
}
