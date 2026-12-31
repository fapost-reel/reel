package runs_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// freshBase is the newer commit of the default branch.
var freshBase = strings.Repeat("d", 40)

// redRun is a run that waits at a verification whose checks are red without its change too.
func redRun(t *testing.T) (*reeltest.Env, nodes.Run, *machine) {
	t.Helper()
	e, r := routed(t, process.T2, process.Lean)
	redTo(e, r)
	m := &machine{e: e}
	serveWith(e, m)
	return e, r, m
}

// redTo leads a run to that stop.
func redTo(e *reeltest.Env, r nodes.Run) {
	e.Helper()
	namedSpec(e, r)
	changed(e, r.ID, 1)
	for e.Node(r.ID).Stage != "verify" {
		reviewed(e, r.ID, nil)
	}
	e.Must(e.Engine.Finish(e.Ctx, e.Claim(r.ID).ID, executors.Result{Status: executors.Completed, Kind: artifacts.Verification, Checked: true, Framed: true,
		Artifact: []byte("---\nresult: failed\nchecks: blocked\njudged: 0\n---\n\n## Checks run by Reel\n\ngo: tests (go test): blocked (" + artifacts.OldWords + ": old TestA)\n")}))
}

type freshRun struct {
	ID, Next, Continues string
	InCheckout          bool
	Strip               []string
	Stages              []struct {
		Name   string
		Before bool
		Nodes  []struct{ Carried bool }
	}
}

// The press leads to the run that took the place, which shows what it took from the one before.
func TestARunIsContinuedOnANewerCommit(t *testing.T) {
	t.Parallel()
	e, r, _ := redRun(t)
	var waiting runs.Waiting
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	if waiting.Fresh != "old" {
		t.Fatalf("%+v", waiting)
	}
	press := body(map[string]any{"node": waiting.Node, "stop": waiting.Stop})
	page := e.Post(path(e, r), path(e, r)+"/fresh", press)

	list := allRuns(e)
	next := list[len(list)-1]
	if len(list) != 2 || next.Previous != r.ID || next.BaseCommit != freshBase || !strings.HasSuffix(page.URL, path(e, next)) {
		t.Fatalf("%d runs, %+v, %q", len(list), next, page.URL)
	}
	var old, run freshRun
	e.Get(path(e, r)).Prop(t, "run", &old)
	e.Get(path(e, next)).Prop(t, "run", &run)
	if old.Next != next.ID || old.Continues != "" || run.Continues != r.ID {
		t.Errorf("the links: %q, %q, %q", old.Next, old.Continues, run.Continues)
	}
	if !old.InCheckout || run.InCheckout {
		t.Errorf("in the checkout: %v, then %v", old.InCheckout, run.InCheckout)
	}
	var taken []string
	for _, s := range run.Stages {
		switch {
		case s.Before:
			taken = append(taken, s.Name)
		case len(s.Nodes) == 1 && s.Nodes[0].Carried:
			taken = append(taken, "+"+s.Name)
		}
	}
	if !slices.Contains(taken, "+implement") {
		t.Errorf("taken %q", taken)
	}
	for i, s := range run.Stages {
		if s.Name == "verify" {
			if len(taken) != i || slices.Contains(run.Strip[:i], "") {
				t.Errorf("before the verification: %q of %d, strip %q", taken, i, run.Strip)
			}
			break
		}
	}
	if said := refusal(e, e.Post(path(e, r), path(e, r)+"/fresh", press), "action"); !strings.Contains(said, "moved on") || len(allRuns(e)) != 2 {
		t.Errorf("a second press: %q", said)
	}
}

// What stands in the way is said, and the run waits as it did.
func TestAContinuationThatIsRefusedSaysWhy(t *testing.T) {
	t.Parallel()
	e, r, m := redRun(t)
	var waiting runs.Waiting
	e.Get(path(e, r)).Prop(t, "waiting", &waiting)
	press := body(map[string]any{"node": waiting.Node, "stop": waiting.Stop})
	for _, why := range []error{
		fmt.Errorf("%w: the default branch has nothing new since this run began", nodes.ErrRefused),
		errors.New("the default branch has nothing new since this run began"),
	} {
		m.noFresh = why
		said := refusal(e, e.Post(path(e, r), path(e, r)+"/fresh", press), "action")
		if said != "Nothing was done. The default branch has nothing new since this run began." {
			t.Errorf("%q", said)
		}
	}
	if now := theRun(e, r.ID); now.Status != nodes.RunWaiting || len(allRuns(e)) != 1 {
		t.Errorf("%+v", now)
	}
}

// What was taken from the run before is labelled with the model it ran on there, whatever is chosen now.
func TestAContinuedRunNamesTheModelsOfTheRunBefore(t *testing.T) {
	t.Parallel()
	e, r := routed(t, process.T2, process.Lean)
	model := func(stage, name string) {
		e.Must(e.Engine.SetStageModel(e.Ctx, e.Project.ID, stage, executors.Executor{Runtime: "claude-code", Provider: "subscription", Model: name}))
	}
	model("implement", "opus")
	model("review-behaviour", "haiku")
	redTo(e, r)
	model("implement", "fable")
	model("review-behaviour", "fable")
	m := &machine{e: e}
	next, err := m.ContinueOnFresh(e.Ctx, r.ID, func() func() { return func() {} })
	e.Must(err)
	serveWith(e, m)
	var run struct {
		Stages []struct {
			Name     string
			Executor struct{ Model string }
		}
	}
	e.Get(path(e, next)).Prop(t, "run", &run)
	got := map[string]string{}
	for _, s := range run.Stages {
		got[s.Name] = s.Executor.Model
	}
	if got["implement"] != "opus" || got["review-behaviour"] != "haiku" || got["review-standards"] != "sonnet" {
		t.Errorf("%v", got)
	}
}
