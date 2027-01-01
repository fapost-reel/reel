package runs_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// routed starts a manual run of a task of the class and depth, along the routes of every class.
func routed(t *testing.T, class process.Class, depth process.Depth) (*reeltest.Env, nodes.Run) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes.", Class: class, Depth: depth}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	return e, r
}

// done ends the node a run is at with its stage's output, which has the front matter.
func done(e *reeltest.Env, run, front string) {
	e.Helper()
	r := theRun(e, run)
	stage, _ := r.Route.Stage(e.Node(run).Stage)
	body := "# " + string(stage.Output) + "\n"
	// A verification says what its result rests on.
	if stage.Output == artifacts.Verification && front == "result: passed" {
		front += "\njudged: 1"
		body += "\n## Judged\n\n- proven | the brief | go test\n"
	}
	if stage.Output == artifacts.Verification && front == "result: failed" {
		front += "\njudged: 1"
		body += "\n## Judged\n\n- broken | the brief | go test\n"
	}
	if front != "" {
		body = "---\n" + front + "\n---\n" + body
	}
	content := []byte(body)
	if stage.Output == artifacts.Change || stage.Output == artifacts.Knowledge {
		hash := strings.Repeat("0", 40)
		var err error
		content, err = artifacts.EncodeChange(artifacts.ChangeContent{Summary: body, Base: hash, Tree: hash, Patch: "p"})
		e.Must(err)
	}
	e.Finish(e.Claim(run).ID, stage.Output, content)
}

func theRun(e *reeltest.Env, id string) nodes.Run {
	e.Helper()
	list := allRuns(e)
	return list[slices.IndexFunc(list, func(r nodes.Run) bool { return r.ID == id })]
}

type classStop struct {
	Need, Raised, Why string
	Higher, Lower     bool
}

type routedRun struct {
	Class, Depth string
	Lowered      *struct{ From, Reason string }
	Strip        []string
	Stages       []struct {
		Name   string
		Before bool
		Nodes  []struct{ ID string }
	}
}

func shownRun(e *reeltest.Env, r nodes.Run) (run routedRun, w *classStop) {
	e.Helper()
	page := e.Get(path(e, r))
	page.Prop(e, "run", &run)
	page.Prop(e, "waiting", &w)
	return run, w
}

// A plan and a change may ask for another class, and each stop still has its button, its direction
// and its reason.
func TestAClassStopSaysItsDirection(t *testing.T) {
	t.Parallel()
	t.Run("a plan that asks for less", func(t *testing.T) {
		e, r := routed(t, process.T2, "")
		done(e, r.ID, "")
		done(e, r.ID, "class: T1\nclass_reason: one file and a test")
		e.Serve(e.Deps())
		if _, w := shownRun(e, r); w == nil || *w != (classStop{Need: "class", Raised: "T1", Why: "one file and a test", Higher: true, Lower: true}) {
			t.Errorf("%+v", w)
		}
	})
	t.Run("a change that asks for more", func(t *testing.T) {
		e, r := routed(t, process.T1, "")
		done(e, r.ID, "")
		done(e, r.ID, "class: T2")
		e.Serve(e.Deps())
		if _, w := shownRun(e, r); w == nil || *w != (classStop{Need: "class", Raised: "T2", Higher: true}) {
			t.Errorf("%+v", w)
		}
	})
}

// A run that replaced another takes what was made: those stages are done, not "not started", and
// the page says the class was lowered and why.
func TestARunThatStartsInTheMiddle(t *testing.T) {
	t.Parallel()
	e, r := routed(t, process.T2, "")
	done(e, r.ID, "")
	done(e, r.ID, "class: T1\nclass_reason: one file and a test")
	e.Must(e.Engine.ConfirmClass(e.Ctx, r.ID, true))
	list := allRuns(e)
	next := list[len(list)-1]
	e.Serve(e.Deps())

	run, _ := shownRun(e, next)
	if run.Class != "T1" || run.Lowered == nil || run.Lowered.From != "T2" || run.Lowered.Reason != "one file and a test" {
		t.Errorf("class %s, lowered %+v", run.Class, run.Lowered)
	}
	var before []string
	for _, s := range run.Stages {
		if s.Before {
			before = append(before, s.Name)
		}
	}
	if !slices.Equal(before, []string{"analyze"}) || len(run.Stages[1].Nodes) != 1 {
		t.Errorf("taken %q, %+v", before, run.Stages)
	}
	if len(run.Strip) == 0 || run.Strip[0] != "done" || run.Strip[2] != "" {
		t.Errorf("strip %q", run.Strip)
	}
	// The replaced run lowered nothing: it was never of a lower class than the one before it.
	if old, _ := shownRun(e, r); old.Lowered != nil || old.Stages[0].Before {
		t.Errorf("the run before: %+v", old)
	}
}

func TestTheDepthOfARunIsShown(t *testing.T) {
	t.Parallel()
	for depth, want := range map[process.Depth]string{"": "", process.Lean: "lean", process.Hotfix: "hotfix"} {
		e, r := routed(t, process.T2, depth)
		e.Serve(e.Deps())
		if run, _ := shownRun(e, r); run.Depth != want {
			t.Errorf("%q: %q", depth, run.Depth)
		}
	}
}

// A run is sent back from the stop its two repairs led to, and a run with no reader of repairs from
// the first failed report.
func TestAReviewStopCanBeSentBack(t *testing.T) {
	t.Parallel()
	sendBack := func(t *testing.T, e *reeltest.Env, r nodes.Run) {
		serveWith(e, &machine{e: e})
		_, w := shownRun(e, r)
		if w == nil || w.Need != "review" {
			t.Fatalf("%+v", w)
		}
		_, stop := shownFindings(e, r)
		page := e.Post(path(e, r), path(e, r)+"/rework", body(map[string]any{"node": stop.Node, "stop": stop.Stop, "cause": "wrong_result"}))
		if got := refusal(e, page, "action"); got != "" || e.Node(r.ID).Stage != "implement" {
			t.Errorf("%q at %s", got, e.Node(r.ID).Stage)
		}
	}
	t.Run("a new run", func(t *testing.T) {
		e, r := stopped(t)
		sendBack(t, e, r)
	})
	t.Run("a run begun before there were repairs", func(t *testing.T) {
		e, r := oldRun(t)
		sendBack(t, e, r)
	})
}
