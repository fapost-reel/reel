package lead_test

import (
	"errors"
	"slices"
	"strings"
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

var projectScripts = settings.Team{
	HooksReady: []string{"ready.sh"}, HooksConsolidate: []string{"note.sh"}, HooksShip: []string{"send.sh"}, HooksTimeout: "1m",
}

// guarded gives the world a route that ends in Reel's own stage, its stages guarded by scripts.
func (w *world) guarded() {
	route := processtest.Shipping(process.T1)
	for i := range route.Stages {
		route.Stages[i].Checks = route.Stages[i].Output == artifacts.Verification
		route.Stages[i].Hooks = slices.Contains([]artifacts.Kind{artifacts.Verification, artifacts.Knowledge, artifacts.PullRequest}, route.Stages[i].Output)
	}
	w.source.Proc.Routes[process.T1] = route
}

func refusalOf(gate string) *executors.Result {
	return &executors.Result{Status: executors.Completed, Kind: artifacts.Refusal,
		Artifact: []byte("---\nresult: failed\nchecks: failed\n---\n\n## Checks run by Reel\n\nhooks." + gate + ": send.sh: fail (exited 1)\n")}
}

// The stages with a gate are told its scripts, the others nothing of them.
func TestTheStagesOfAGateAreToldItsScripts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = projectScripts
		w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		gates := map[string]string{"verify": "ready", "consolidate": "consolidate", "ship": "ship"}
		seen := 0
		for _, req := range w.agent.requests() {
			gate, has := gates[req.Stage]
			if !has {
				if req.Hooks != nil {
					t.Errorf("%s is told %+v", req.Stage, req.Hooks)
				}
				continue
			}
			seen++
			h := req.Hooks
			if h == nil || h.Gate != gate || !slices.Equal(h.Paths, projectScripts.Scripts(gate)) || h.Shown != "1m" ||
				!slices.Equal(h.All, []string{"ready.sh", "note.sh", "send.sh"}) || string(h.Documents["task.md"]) == "" {
				t.Errorf("%s: %+v", req.Stage, h)
			}
			// What the runtime needs to run the scripts of a stage that has no agent.
			if gate == "ship" && (req.Attempt == "" || req.Tree == "" || req.BaseCommit == "" ||
				!slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Knowledge && len(in.Content) > 0 })) {
				t.Errorf("ship: %+v", req)
			}
			// A project whose profiles check nothing has Reel write the verification all the same.
			if req.Stage == "verify" && (req.Checks == nil || !slices.Equal(req.Checks.Profiles, []string{"generic"})) {
				t.Errorf("checks %+v", req.Checks)
			}
		}
		if seen != 3 {
			t.Errorf("%d stages: %q", seen, w.agent.stages())
		}
	})
}

// The verification names a changed script of any gate, so it is told them all where its own gate has
// none, and there is nothing for it to run.
func TestAVerificationIsToldTheScriptsOfTheOtherGates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = settings.Team{HooksShip: []string{"send.sh"}}
		w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		for _, req := range w.agent.requests() {
			switch req.Stage {
			case "verify":
				if h := req.Hooks; h == nil || len(h.Paths) != 0 || !slices.Equal(h.All, []string{"send.sh"}) {
					t.Errorf("%+v", h)
				}
			case "consolidate":
				if req.Hooks != nil {
					t.Errorf("%+v", req.Hooks)
				}
			}
		}
	})
}

// A project without scripts is told nothing and goes as before.
func TestAProjectWithoutScriptsGoesAsBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = settings.Team{}
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		for _, req := range w.agent.requests() {
			if req.Hooks != nil || req.Checks != nil || req.Run.Waived != nil {
				t.Errorf("%s: %+v %+v", req.Stage, req.Hooks, req.Checks)
			}
		}
		if got := w.run(r.ID); got.Status != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}

// A run begun before Reel ran the scripts would send past them, so it opens no pull request.
func TestARunBegunBeforeOpensNoPullRequestPastScripts(t *testing.T) {
	for _, level := range []reach.Level{reach.PullRequest, reach.Commit} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.source.Settings = settings.Team{HooksShip: []string{"send.sh"}}
			// The route such a run pinned: its checks are Reel's, and no stage has the mark.
			w.guarded()
			route := w.source.Proc.Routes[process.T1]
			for i := range route.Stages {
				route.Stages[i].Hooks = false
			}
			w.reach(level)
			r := w.auto("a", nodes.Free)
			stop := w.daemon(w.store)
			defer stop()
			settle()
			// Nor is its verification another than it was.
			for _, req := range w.agent.requests() {
				if req.Checks != nil || req.Hooks != nil {
					t.Errorf("%s: %+v %+v", req.Stage, req.Checks, req.Hooks)
				}
			}
			shipped := slices.Contains(w.agent.stages(), "ship")
			if level == reach.Commit {
				if !shipped {
					t.Error(w.state(r.ID))
				}
				return
			}
			if shipped || !strings.Contains(w.projectNow().Suspended, "hooks.ship") {
				t.Errorf("shipped %v, suspended %q", shipped, w.projectNow().Suspended)
			}
		})
	}
}

// A change of the team's file passes no gate, so it goes past no script.
func TestATeamChangeGoesPastNoScript(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.pub.files[base] = teamFile + "hooks.ready: [ready.sh]\n"
		if _, err := w.send(); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "hooks.ready is set") {
			t.Errorf("%v", err)
		}
		if got := w.pub.steps(); len(got) != 0 {
			t.Errorf("%q", got)
		}
	})
}

// A daemon lost in the sending stops the processes of its scripts, and that proves nothing of what
// was sent: a cancelled run waits as unknown.
func TestALostSendingIsStoppedAndStaysUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = projectScripts
		w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == "ship"} }
		r := w.auto("a", nodes.Free)
		first := &mortal{Store: w.store}
		stop := w.daemon(first)
		settle()
		first.kill()
		stop()
		w.must(w.engine(w.store).Cancel(w.ctx, r.ID, "no"))
		stop = w.daemon(w.store)
		defer stop()
		settle()
		ship := w.attempts(r.ID)
		last := ship[len(ship)-1].ID
		if !slices.Contains(w.box.stopped, last) || !slices.Contains(w.agent.discarded, last) {
			t.Errorf("stopped %v, discarded %v", w.box.stopped, w.agent.discarded)
		}
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
			t.Error(w.state(r.ID))
		}
	})
}

// A daemon lost in a script of a stage's gate passes no gate: the attempt is unknown, its processes
// are stopped and the stage is taken again from its start.
func TestALostGateIsNotPassed(t *testing.T) {
	for _, stage := range []string{"verify", "consolidate"} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.guarded()
			w.source.Settings = projectScripts
			w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == stage} }
			r := w.auto("a", nodes.Stops)
			first := &mortal{Store: w.store}
			stop := w.daemon(first)
			settle()
			first.kill()
			stop()
			w.agent.do = nil
			stop = w.daemon(w.store)
			defer stop()
			settle()
			lost := w.attempts(r.ID)
			if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown ||
				!slices.Contains(w.box.stopped, lost[len(lost)-1].ID) {
				t.Error(w.state(r.ID))
			}
			before := len(w.agent.requests())
			w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
			settle()
			if again := w.agent.requests()[before]; again.Stage != stage || again.Hooks == nil {
				t.Errorf("%s %+v", again.Stage, again.Hooks)
			}
		})
	}
}

// A refusal is nothing sent: nothing is merged of it, and what is sent after it is.
func TestARefusalIsNotTakenForWhatWasSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = projectScripts
		w.source.Settings.Profiles = []string{"generic", "go"}
		w.reach(reach.Merge)
		w.outbox.state.Passed = 1
		refused := false
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == "ship" && !refused {
				refused = true
				return turn{result: refusalOf("ship")}
			}
			return turn{}
		}
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedHooks || len(w.merges()) != 0 {
			t.Fatal(w.state(r.ID))
		}
		w.must(w.engine(w.store).Waive(w.ctx, r.ID, "ship", "send.sh", "today it is fine"))
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunCompleted || len(w.merges()) != 1 {
			t.Fatal(w.state(r.ID), w.merges())
		}
		last := w.agent.requests()[len(w.agent.requests())-1]
		if !slices.Equal(last.Run.Waived, []string{"hooks.ship send.sh: today it is fine"}) || last.Hooks.Waived["send.sh"] != "today it is fine" {
			t.Errorf("%q %v", last.Run.Waived, last.Hooks.Waived)
		}
	})
}

// A verification with a check left to CI is a passed one: the records are asked, the task is marked
// ready and the run goes on. What was left is written down and told with the sent work.
func TestAVerificationThatLeftAChecKGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.accessed()
		route := w.source.Proc.Routes[process.T1]
		route.Stages[2].Evidence = true
		w.source.Proc.Routes[process.T1] = route
		w.source.Settings = settings.Team{Profiles: []string{"go"}, HooksReady: []string{"ready.sh"}}
		w.leaves()
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		for _, req := range w.agent.requests() {
			if req.Stage == "verify" && (req.Hooks == nil || !slices.Equal(req.Hooks.Paths, []string{"ready.sh"})) {
				t.Errorf("the verification is told no script: %+v", req.Hooks)
			}
		}
		if got := w.leftBy(r.ID); !slices.Equal(got, leftOut) {
			t.Errorf("written down %q, %s", got, w.state(r.ID))
		}
		files, err := w.tasks.Read(root, "a")
		w.must(err)
		if files.Status != "ready" {
			t.Errorf("the task is %s, %s", files.Status, w.state(r.ID))
		}
		sent := w.shipped()
		if len(sent) != 1 || !strings.Contains(strings.Join(sent[0].Run.Notes, "\n"), "Left to CI, not checked here: "+leftOut[0]+".") {
			t.Fatalf("the notes of the sent work: %+v, %s", sent, w.state(r.ID))
		}
	})
}
