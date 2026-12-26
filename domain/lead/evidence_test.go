package lead_test

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

func wrote(kind artifacts.Kind, text string) *executors.Result {
	return &executors.Result{Status: executors.Completed, Kind: kind, Artifact: []byte(text), Usage: usage}
}

// The stage Reel runs the checks for is told which tests to prove: at T2 and above, when its route
// asks evidence and the project has checks.
func TestWhatTheVerificationIsAskedToProve(t *testing.T) {
	for name, c := range map[string]struct {
		class    process.Class
		profiles []string
		unmarked bool
		tests    []string
	}{
		"T2":       {class: process.T2, profiles: []string{"go"}, tests: []string{"a_test.go"}},
		"T1":       {class: process.T1, profiles: []string{"go"}},
		"generic":  {class: process.T2, profiles: []string{"generic"}},
		"unmarked": {class: process.T2, profiles: []string{"go"}, unmarked: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.source.Proc = processtest.Classes()
				for _, routes := range []process.Routes{w.source.Proc.Routes, w.source.Proc.Depths[process.Lean]} {
					for _, route := range routes {
						for i := range route.Stages {
							route.Stages[i].Evidence = route.Stages[i].Evidence && !c.unmarked
						}
					}
				}
				w.source.Settings = settings.Team{Profiles: c.profiles}
				w.agent.do = func(req executors.Request) turn {
					if req.Stage == "analyze" {
						return turn{result: wrote(artifacts.Specification, "# spec\n| What can break | T |\n|---|---|\n| b | `a_test.go` |\n")}
					}
					return turn{}
				}
				w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: c.class, Depth: process.Lean}))
				_, err := w.engine(w.store).StartManual(w.ctx, w.project, "a", head)
				w.must(err)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				seen := false
				for _, req := range w.agent.requests() {
					var got []string
					if req.Checks != nil && req.Checks.Evidence != nil {
						got = req.Checks.Evidence.Tests
					}
					var want []string
					if req.Stage == "verify" {
						seen, want = true, c.tests
					}
					if !slices.Equal(got, want) {
						t.Errorf("%s: %q, want %q", req.Stage, got, want)
					}
				}
				if !seen {
					t.Fatal(w.agent.stages())
				}
			})
		})
	}
}

// A turn of the merging loop takes back the task of a run whose pull request it left open.
func TestATaskNotMergedIsTakenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		route := w.source.Proc.Routes[process.T1]
		route.Stages[2].Checks, route.Stages[2].Evidence = true, true
		w.source.Proc.Routes[process.T1] = route
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == "verify" {
				return turn{result: wrote(artifacts.Verification, "---\nresult: passed\nchecks: passed\njudged: 1\n---\n# Verification\n"+judgedOne)}
			}
			return turn{}
		}
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		status := func() string {
			files, err := w.tasks.Read(root, "a")
			w.must(err)
			return files.Status
		}
		if got := status(); got != "ready" {
			t.Fatalf("%s, %s", got, w.state(r.ID))
		}
		w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Failed = 0, 1 })
		settle()
		if got := status(); got != "active" || len(w.events(r.ID, "task.reopened")) != 1 {
			t.Fatalf("%s, %s", got, w.state(r.ID))
		}
	})
}
