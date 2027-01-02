package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	announce = ".reel/hooks/announce.sh"
	mention  = ".reel/hooks/mention.sh"
)

// printed is a script that runs: it has ended when done is closed.
type printed struct {
	done chan struct{}
	once sync.Once
	code int
	out  []byte
}

func (p *printed) Done() <-chan struct{} { return p.done }
func (p *printed) Code() int             { return p.code }
func (p *printed) Output() []byte        { return p.out }

func (p *printed) end(code int) { p.once.Do(func() { p.code = code; close(p.done) }) }

// runner stands for the processes of the scripts.
type runner struct {
	mu      sync.Mutex
	started []workspace.Script
	stopped []string
	procs   map[string]*printed
	// code and out are how every script ends; hold keeps it running until it is stopped.
	code int
	out  string
	hold bool
	// alive are the ids of which a process still runs; aliveErr and stopErr say that nobody can tell.
	alive             map[string]bool
	aliveErr, stopErr error
}

func (r *runner) StartScript(_ context.Context, s workspace.Script) (workspace.ScriptProcess, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started = append(r.started, s)
	p := &printed{done: make(chan struct{}), out: []byte(r.out)}
	if r.procs == nil {
		r.procs = map[string]*printed{}
	}
	r.procs[s.ID] = p
	if !r.hold {
		p.end(r.code)
	}
	return p, nil
}

func (r *runner) Alive(_ context.Context, id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.alive[id], r.aliveErr
}

func (r *runner) Stop(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = append(r.stopped, id)
	if p := r.procs[id]; p != nil && r.stopErr == nil {
		p.end(-1)
	}
	return r.stopErr
}

func (r *runner) starts() []workspace.Script {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.started)
}

func (r *runner) set(change func(*runner)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r)
}

// written is what the default branch declares.
type written struct {
	mu     sync.Mutex
	digest string
	// opened declares a script for the moment a pull request is opened.
	opened bool
}

func (w *written) Hooks(context.Context, string, string) (hooks.Set, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	set := hooks.Set{
		Digest: w.digest, Hooks: []hooks.Hook{{Moment: hooks.Merged, Run: announce, Timeout: time.Hour}},
		Files: []hooks.Source{{Path: announce, Mode: "100644", Content: []byte("say\n")}},
	}
	if w.opened {
		set.Hooks = append(set.Hooks, hooks.Hook{Moment: hooks.Opened, Run: mention, Timeout: time.Hour})
		set.Files = append(set.Files, hooks.Source{Path: mention, Mode: "100644", Content: []byte("tell\n")})
	}
	return set, true, nil
}

// after is a world at the level merge whose default branch has one script, which the person allowed.
type after struct {
	*world
	runner *runner
	files  *written
	bases  *bases
}

func newAfter(t *testing.T) after {
	a := after{world: newWorld(t), runner: &runner{}, files: &written{digest: "d1"}, bases: &bases{commit: base}}
	a.reach(reach.Merge)
	a.must(a.engine(a.store).AllowScripts(a.ctx, a.project, "d1"))
	return a
}

func (a after) scripting() *lead.Leader {
	l := a.leader(a.store)
	l.Scripts, l.HookFiles, l.Bases = a.runner, a.files, a.bases
	return l
}

func (a after) serve() (stop func()) { return run(a.world, a.scripting()) }

// landed is a run that ended and whose pull request Reel recorded as merged.
func (a after) landed(task string) nodes.Run {
	a.t.Helper()
	r := a.manual(task)
	a.must(a.store.Write(a.ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		return tx.UpdateRun(r)
	}))
	a.must(a.engine(a.store).Pull(a.ctx, r.ID, true, ""))
	return r
}

func (a after) script(run string) (s nodes.Script) {
	a.t.Helper()
	a.read(func(tx nodes.Tx) error {
		all, err := nodes.ScriptsOf(tx, run, hooks.Merged)
		s, _ = all.Of(announce)
		return err
	})
	return s
}

func TestAScriptRunsAfterAMergeAndOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		stop := a.serve()
		r := a.landed("a")
		settle()
		stop()
		// And not again after a restart.
		stop = a.serve()
		settle()
		stop()
		starts := a.runner.starts()
		if len(starts) != 1 {
			t.Fatalf("started %d times: %+v", len(starts), a.script(r.ID))
		}
		s := starts[0]
		if !strings.HasPrefix(s.ID, workspace.ScriptPrefix) || s.Path != announce || s.Dir != "/work/trees/"+s.ID || len(s.Files) != 1 {
			t.Errorf("%+v", s)
		}
		for _, want := range []string{"REEL_MOMENT=merged", "REEL_TRY=1", "REEL_TASK=a", "REEL_COMMIT=" + base, "REEL_ACCOUNT=octocat"} {
			if !slices.Contains(s.Env, want) {
				t.Errorf("no %s in %v", want, s.Env)
			}
		}
		if got := a.script(r.ID); got.State != nodes.ScriptDone {
			t.Errorf("%+v", got)
		}
		if !slices.Contains(a.trees.gone(), s.Dir) || !slices.Contains(a.runner.stopped, s.ID) {
			t.Errorf("the tree or a process was left: %v, %v", a.trees.gone(), a.runner.stopped)
		}
	})
}

// While Reel waits to switch a script stays due, and it runs once the gate is open or in the next build.
func TestAScriptWaitsWhileReelWaitsToSwitch(t *testing.T) {
	for name, restarted := range map[string]bool{"reopened": false, "restarted": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newAfter(t)
				l := a.scripting()
				l.Engine.Drain(switching)
				r := a.landed("a")
				stop := sync.OnceFunc(run(a.world, l))
				defer func() { stop() }()
				settle()
				if got := a.script(r.ID); got.State != nodes.ScriptDue || len(a.runner.starts()) != 0 {
					t.Fatalf("started %d times: %+v", len(a.runner.starts()), got)
				}
				if restarted {
					stop()
					stop = a.serve()
				} else {
					l.Engine.Reopen()
				}
				settle()
				if got := a.script(r.ID); got.State != nodes.ScriptDone || len(a.runner.starts()) != 1 {
					t.Errorf("started %d times: %+v", len(a.runner.starts()), got)
				}
			})
		})
	}
}

// The text on the default branch is another than the one that was allowed.
func TestAScriptWhoseTextChangedIsNotStarted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.files.digest = "d2"
		stop := a.serve()
		defer stop()
		r := a.landed("a")
		settle()
		if got := a.script(r.ID); got.State != nodes.ScriptHeld || got.Held != nodes.HeldChanged || len(a.runner.starts()) != 0 {
			t.Errorf("%+v, started %d", got, len(a.runner.starts()))
		}
	})
}

// A daemon that died right after it wrote the start: whatever the script did, it is not done twice.
func TestAStartWithNoEndIsNotRepeated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		r := a.landed("a")
		e := a.engine(a.store)
		a.must(e.PlanScripts(a.ctx, r.ID, nodes.ScriptPlan{Commit: base, Digest: "d1", Scripts: []nodes.ScriptEntry{{Run: announce, Timeout: time.Hour}}}))
		_, ok, err := e.StartScript(a.ctx, r.ID, announce, a.script(r.ID).Seq, "hook-lost")
		a.must(err)
		if !ok {
			t.Fatal("not started")
		}
		stop := a.serve()
		defer stop()
		settle()
		if got := a.script(r.ID); got.State != nodes.ScriptUnknown || len(a.runner.starts()) != 0 {
			t.Errorf("%+v, started %d", got, len(a.runner.starts()))
		}
		if !slices.Contains(a.runner.stopped, "hook-lost") {
			t.Errorf("its processes are not stopped: %v", a.runner.stopped)
		}
	})
}

func TestRunAgainWaitsForTheEarlierProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.runner.code = 1
		l := a.scripting()
		stop := run(a.world, l)
		defer stop()
		r := a.landed("a")
		settle()
		first := a.script(r.ID)
		if first.State != nodes.ScriptFailed || first.Note != "exited 1" {
			t.Fatalf("%+v", first)
		}
		for name, set := range map[string]func(*runner){
			"alive":   func(x *runner) { x.alive = map[string]bool{first.ID: true} },
			"unknown": func(x *runner) { x.alive, x.aliveErr = nil, workspace.ErrAlive },
		} {
			a.runner.set(set)
			if err := l.AskScript(a.ctx, a.project, r.ID, announce, first.Seq); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%s: %v", name, err)
			}
		}
		a.runner.set(func(x *runner) { x.alive, x.aliveErr, x.code = nil, nil, 0 })
		a.must(l.AskScript(a.ctx, a.project, r.ID, announce, first.Seq))
		settle()
		starts := a.runner.starts()
		if len(starts) != 2 || !slices.Contains(starts[1].Env, "REEL_TRY=2") || a.script(r.ID).State != nodes.ScriptDone {
			t.Errorf("started %d, %+v", len(starts), a.script(r.ID))
		}
	})
}

func TestAScriptDoesNotStartADayAfterTheMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		r := a.landed("a")
		time.Sleep(25 * time.Hour)
		stop := a.serve()
		defer stop()
		settle()
		if got := a.script(r.ID); got.State != nodes.ScriptHeld || got.Held != nodes.HeldOld || len(a.runner.starts()) != 0 {
			t.Errorf("%+v, started %d", got, len(a.runner.starts()))
		}
	})
}

// A script that takes its time holds no merge back, and one that is under way when Reel stops is
// unknown.
func TestALongScriptHoldsNoMergeBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.runner.hold = true
		a.outbox.state.Passed = 1
		// Start the daemon, and each run once the one before has given its place back.
		stop := sync.OnceFunc(a.serve())
		defer stop()
		var runs []nodes.Run
		for _, task := range []string{"a", "b"} {
			r := a.auto(task, nodes.Free)
			settle()
			if len(a.events(r.ID, lead.PullMerged)) != 1 {
				t.Fatalf("%s is not merged: %s %v", task, a.state(r.ID), a.events(r.ID, "pull."))
			}
			runs = append(runs, r)
		}
		first, second := a.script(runs[0].ID), a.script(runs[1].ID)
		if first.State != nodes.ScriptRunning || second.State != nodes.ScriptDue {
			t.Errorf("one script of a project at a time: %+v, %+v", first, second)
		}
		stop()
		if got := a.script(runs[0].ID); got.State != nodes.ScriptUnknown || len(a.runner.starts()) != 1 {
			t.Errorf("after the stop: %+v", got)
		}
	})
}

func TestWhatAScriptPrintsHasNoKeyInIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		key := "ghp_" + strings.Repeat("a1B2", 9)
		a.runner.out = strings.Repeat("x", 40<<10) + "\nthe token is " + key + "\n"
		stop := a.serve()
		defer stop()
		r := a.landed("a")
		settle()
		got := a.script(r.ID)
		text, err := a.content.Get(a.ctx, got.Output)
		if err != nil {
			t.Fatalf("%+v: %v", got, err)
		}
		if strings.Contains(string(text), key) || !strings.Contains(string(text), "the token is") || len(text) > 32<<10 {
			t.Errorf("%d bytes: …%s", len(text), text[max(0, len(text)-100):])
		}
		for _, e := range a.events(r.ID, "script.") {
			if strings.Contains(e.Reason, key) {
				t.Errorf("the key is in the journal: %s", e.Type)
			}
		}
	})
}

// A tree left by an earlier daemon goes only once nothing of its script runs.
func TestTheSweepLeavesTheTreeOfAScriptThatMayRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		tree := workspace.Tree{Run: "hook-old", Path: "/work/trees/hook-old"}
		a.trees.list = []workspace.Tree{tree}
		a.runner.stopErr = workspace.ErrAlive
		stop := a.serve()
		settle()
		stop()
		if gone := a.trees.gone(); len(gone) != 0 {
			t.Fatalf("removed under a process that may run: %v", gone)
		}
		a.runner.stopErr = nil
		stop = a.serve()
		defer stop()
		settle()
		if !slices.Contains(a.trees.gone(), tree.Path) || !slices.Contains(a.runner.stopped, tree.Run) {
			t.Errorf("left: %v, %v", a.trees.gone(), a.runner.stopped)
		}
	})
}

// A script ends at a person's Stop and at its time limit, and nothing of it is left either way.
func TestAScriptEndsAtAStopAndAtItsLimit(t *testing.T) {
	for name, one := range map[string]struct {
		do    func(after, string, nodes.Script)
		state nodes.ScriptState
		note  string
	}{
		"stopped": {func(a after, run string, s nodes.Script) {
			a.must(a.engine(a.store).StopScript(a.ctx, run, announce, s.Seq))
		}, nodes.ScriptStopped, ""},
		"out of time": {func(after, string, nodes.Script) { time.Sleep(time.Hour) }, nodes.ScriptFailed, "ran out of its time"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newAfter(t)
				a.runner.hold = true
				stop := sync.OnceFunc(a.serve())
				defer stop()
				r := a.landed("a")
				settle()
				s := a.script(r.ID)
				if s.State != nodes.ScriptRunning {
					t.Fatalf("%+v", s)
				}
				one.do(a, r.ID, s)
				settle()
				if got := a.script(r.ID); got.State != one.state || got.Note != one.note {
					t.Errorf("%+v", got)
				}
				if !slices.Contains(a.runner.stopped, s.ID) {
					t.Errorf("not stopped: %v", a.runner.stopped)
				}
			})
		})
	}
}

// While the tree of a script is made nothing of it runs yet, and the page shows its Stop already: a word
// of the person in that time keeps it from starting at all.
func TestAWordWhileTheTreeIsMadeKeepsAScriptFromStarting(t *testing.T) {
	for name, one := range map[string]struct {
		do    func(after, string)
		state nodes.ScriptState
	}{
		"stop": {func(a after, run string) {
			a.must(a.engine(a.store).StopScript(a.ctx, run, announce, a.script(run).Seq))
		}, nodes.ScriptStopped},
		"turn off": {func(a after, _ string) {
			a.must(a.engine(a.store).TurnScriptsOff(a.ctx, a.project))
		}, nodes.ScriptFailed},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newAfter(t)
				var r nodes.Run
				a.trees.creating = func() { one.do(a, r.ID) }
				r = a.landed("a")
				stop := a.serve()
				defer stop()
				settle()
				s := a.script(r.ID)
				if s.State != one.state || len(a.runner.starts()) != 0 {
					t.Errorf("%+v, started %d", s, len(a.runner.starts()))
				}
				if !slices.Contains(a.trees.gone(), "/work/trees/"+s.ID) {
					t.Errorf("its tree is left: %v", a.trees.gone())
				}
			})
		})
	}
}

// Where the sandbox cannot tell what runs, a lost start is neither ended nor its tree taken.
func TestALostStartWaitsForASandboxThatCanTell(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		r := a.landed("a")
		e := a.engine(a.store)
		a.must(e.PlanScripts(a.ctx, r.ID, nodes.ScriptPlan{Commit: base, Digest: "d1", Scripts: []nodes.ScriptEntry{{Run: announce, Timeout: time.Hour}}}))
		_, ok, err := e.StartScript(a.ctx, r.ID, announce, a.script(r.ID).Seq, "hook-lost")
		a.must(err)
		if !ok {
			t.Fatal("not started")
		}
		a.trees.list = append(a.trees.list, workspace.Tree{Run: "hook-lost", Path: "/work/trees/hook-lost"})
		a.box.check = errors.New("no sandbox")
		stop := a.serve()
		defer stop()
		settle()
		if got := a.script(r.ID); got.State != nodes.ScriptRunning || slices.Contains(a.trees.gone(), "/work/trees/hook-lost") {
			t.Errorf("%+v, gone %v", got, a.trees.gone())
		}
	})
}

// ran are the scripts that started, each with its moment.
func (a after) ran() (out []string) {
	for _, s := range a.runner.starts() {
		for _, v := range s.Env {
			if moment, found := strings.CutPrefix(v, "REEL_MOMENT="); found {
				out = append(out, moment+" "+s.Path)
			}
		}
	}
	return out
}

// A script of the moment a pull request is opened runs once, the daemon at work when it is opened, and
// not again after a restart; a script of one moment never runs at the other, and the plan of the one
// keeps the other from having none.
func TestAScriptRunsOnceAPullRequestIsOpened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.files.opened = true
		a.reach(reach.PullRequest)
		stop := a.serve()
		settle()
		r := a.auto("a", nodes.Free)
		settle()
		stop()
		if got := a.ran(); !slices.Equal(got, []string{"opened " + mention}) {
			t.Fatalf("%v, %s", got, a.state(r.ID))
		}
		if starts := a.runner.starts(); !slices.Contains(starts[0].Env, "REEL_COMMIT="+base) {
			t.Errorf("not the default branch's text: %v", starts[0].Env)
		}
		a.outbox.set(byHand)
		a.watched()
		stop = a.serve()
		defer stop()
		settle()
		if got := a.ran(); !slices.Equal(got, []string{"opened " + mention, "merged " + announce}) {
			t.Errorf("%v, %+v", got, a.events(r.ID, "script."))
		}
	})
}

// A run whose pull request was opened before there was the moment has nothing to run for it.
func TestNoScriptOfOpenedRunsForAnOldRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.files.opened = true
		r := a.landed("a")
		stop := a.serve()
		defer stop()
		settle()
		if got := a.ran(); !slices.Equal(got, []string{"merged " + announce}) || len(a.events(r.ID, nodes.PullOpened)) != 0 {
			t.Errorf("%v", got)
		}
	})
}

// A run that did not complete runs nothing for the pull request it opened.
func TestNoScriptOfOpenedRunsForACancelledRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.files.opened = true
		r := a.manual("a")
		a.must(a.store.Write(a.ctx, func(tx nodes.Tx) error {
			r.Status = nodes.RunCancelled
			if err := tx.UpdateRun(r); err != nil {
				return err
			}
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: a.project, Task: r.Task, Run: r.ID},
				Type: nodes.PullOpened, Actor: journal.Reel, Version: "t", OccurredAt: time.Now(), RecordedAt: time.Now()})
		}))
		stop := a.serve()
		defer stop()
		settle()
		if got := a.ran(); len(got) != 0 || len(a.events(r.ID, nodes.ScriptPlanned)) != 0 {
			t.Errorf("%v, %+v", got, a.events(r.ID, "script."))
		}
	})
}
