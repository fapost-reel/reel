package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// second is another project with its autopilot on. The fakes give both the same task folders and
// queue.
func (w *world) second(mode nodes.Switch) nodes.Project {
	w.t.Helper()
	p, err := w.engine(w.store).AddProject(w.ctx, "/work/other")
	w.must(err)
	w.must(w.engine(w.store).SetTrust(w.ctx, p.ID, "", true))
	w.must(w.engine(w.store).SetAccount(w.ctx, p.ID, "octocat"))
	w.must(w.engine(w.store).SetAutopilot(w.ctx, p.ID, mode))
	return p
}

func (w *world) parallel(project string, n int) {
	w.t.Helper()
	w.must(w.engine(w.store).SetParallel(w.ctx, project, n))
}

func (w *world) running() (out map[string]int) {
	w.t.Helper()
	out = map[string]int{}
	for _, r := range w.runs() {
		if r.Status == nodes.RunRunning && r.Mode.Autopilot() {
			out[r.Project]++
		}
	}
	return out
}

func TestTheMachineLimitHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		other := w.second(nodes.Free)
		w.parallel(w.project, 5)
		w.parallel(other.ID, 5)
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 3))
		// A manual run is not counted.
		w.manual("hand")
		for i, id := range []string{"a", "b", "c", "d"} {
			w.queue(id, i)
		}
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		total := func() int {
			got := w.running()
			return got[w.project] + got[other.ID]
		}
		if got := w.running(); total() != 3 || got[w.project] == 0 || got[other.ID] == 0 {
			t.Fatalf("running %v", got)
		}
		if n := len(w.trees.made()); n != 3 {
			t.Errorf("%d trees for three places", n)
		}
		// A place that frees is filled once, and a higher limit at once.
		w.must(w.engine(w.store).Cancel(w.ctx, w.runs()[1].ID, "enough"))
		settle()
		if total() != 3 || len(w.trees.made()) != 4 {
			t.Errorf("running %v, trees %d", w.running(), len(w.trees.made()))
		}
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 5))
		settle()
		if total() != 5 {
			t.Errorf("running %v", w.running())
		}
	})
}

// A free place goes to a run that was answered, whichever project it is of, before any new task.
func TestAnAnsweredRunOfAnotherProjectGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		asked := false
		w.agent.do = func(executors.Request) turn {
			if asked {
				return turn{hold: true}
			}
			asked = true
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
				`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
		}
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
		r := w.auto("first", nodes.Stops)
		stop := w.daemon(w.store)
		settle()
		stop()
		other := w.second(nodes.Off)
		w.autopilot(nodes.Off)
		w.queue("new", 0)
		w.queue("newer", 1)
		w.must(w.engine(w.store).SetAutopilot(w.ctx, other.ID, nodes.Free))
		stop = w.daemon(w.store)
		settle()
		stop()
		w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		if got := w.run(r.ID); got.Status != nodes.RunReady {
			t.Fatal(w.state(r.ID))
		}
		// The place frees: the answered run gets it, though the other project has a task to take.
		for _, x := range w.runs() {
			if x.Project == other.ID {
				w.must(w.engine(w.store).Cancel(w.ctx, x.ID, "enough"))
			}
		}
		made := len(w.trees.made())
		stop = w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunRunning || len(w.trees.made()) != made {
			t.Errorf("%s, trees %d after %d", w.state(r.ID), len(w.trees.made()), made)
		}
	})
}

// With one place and two queues the projects take it in turn: the first in the list does not keep it.
func TestProjectsTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		other := w.second(nodes.Free)
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
		for _, id := range []string{w.project, other.ID} {
			w.must(w.engine(w.store).SetReach(w.ctx, id, reach.Commit))
		}
		for i, id := range []string{"a", "b", "c"} {
			w.queue(id, i)
		}
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		var order []string
		for _, r := range w.runs() {
			order = append(order, r.Project)
		}
		want := []string{w.project, other.ID, w.project, other.ID, w.project, other.ID}
		if !slices.Equal(order, want) {
			t.Errorf("places went to %q, want %q", order, want)
		}
	})
}

// How long a pull request is waited for is the project's setting.
func TestTheWaitForChecksIsTheProjects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.set(func(o *outbox) { o.state = forge.State{Head: o.state.Head, Pending: 1} })
		w.must(w.engine(w.store).SetChecksWait(w.ctx, w.project, 90))
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		r := w.runs()[0]
		time.Sleep(70 * time.Minute)
		synctest.Wait()
		if len(w.events(r.ID, nodes.PullLeft)) != 0 {
			t.Fatal("left within the wait")
		}
		time.Sleep(20 * time.Minute)
		synctest.Wait()
		if got := w.events(r.ID, nodes.PullLeft); len(got) != 1 || got[0].Reason != "it could not be merged within 90 minutes" {
			t.Errorf("%+v", got)
		}
	})
}

// Nothing is spent on a run whose pull request the team's settings do not allow, and at the levels
// that open none the run goes on.
func TestATeamRuleStopsThePullRequest(t *testing.T) {
	for name, c := range map[string]struct {
		team settings.Team
		says string
		// every level is refused, not only those that open a pull request
		always bool
	}{
		"staging":      {team: settings.Team{Flow: "staging"}, says: "git.flow", always: true},
		"no forge":     {team: settings.Team{Forge: "none"}, says: "forge: none"},
		"another base": {team: settings.Team{BaseBranch: "develop"}, says: "develop"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, level := range []reach.Level{reach.Ask, reach.PullRequest, reach.Merge, reach.Commit, reach.Branch} {
				allowed := !c.always && (level == reach.Commit || level == reach.Branch)
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					w.source.Settings = c.team
					w.reach(level)
					w.task("manual")
					_, err := w.leader(w.store).StartManual(w.ctx, w.project, "manual")
					if allowed {
						w.must(err)
					} else if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) || len(w.runs()) != 0 {
						t.Errorf("by hand at %s: %v, %d runs", level, err, len(w.runs()))
					}

					w.queue("a", 0)
					w.autopilot(nodes.Free)
					stop := w.daemon(w.store)
					defer stop()
					settle()
					p := w.projectNow()
					if allowed && (p.Suspended != "" || len(w.trees.made()) != 1) {
						t.Errorf("at %s: suspended %q, trees %q", level, p.Suspended, w.trees.made())
					}
					if !allowed && (!strings.Contains(p.Suspended, c.says) || len(w.trees.made()) != 0) {
						t.Errorf("at %s: suspended %q, trees %q", level, p.Suspended, w.trees.made())
					}
				})
			}
		})
	}
}

// A route that sends nothing opens no pull request, so only a flow Reel cannot follow stops it.
func TestARouteWithoutShipIsNotHeldByTheRulesOfPullRequests(t *testing.T) {
	w := newWorld(t)
	w.source.Proc.Routes[process.T1] = processtest.Route(process.T1)
	w.source.Settings = settings.Team{HooksShip: []string{"a.sh"}, Forge: "none", BaseBranch: "develop"}
	w.task("a")
	_, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
	w.must(err)
}

// The forge is asked for its default branch only when the team names one, and an answer that does
// not come is no leave to go on.
func TestAnUnknownDefaultBranchStartsNothing(t *testing.T) {
	w := newWorld(t)
	w.task("a")
	_, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
	w.must(err)
	if w.outbox.basesFor != 0 {
		t.Errorf("asked %d times with no git.base_branch", w.outbox.basesFor)
	}
	w = newWorld(t)
	w.source.Settings = settings.Team{BaseBranch: "main"}
	w.outbox.baseErr = errors.New("GitHub does not answer")
	w.task("a")
	if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "a"); !errors.Is(err, nodes.ErrRefused) || len(w.runs()) != 0 {
		t.Errorf("%v", err)
	}
}

func TestTeamSettingsNobodyCanReadStartNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.TeamErr = fmt.Errorf("%w: git.flow is wrong", settings.ErrInvalid)
		w.task("manual")
		if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "manual"); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "git.flow") {
			t.Errorf("%v", err)
		}
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if p := w.projectNow(); !strings.Contains(p.Suspended, "git.flow") || len(w.trees.made()) != 0 {
			t.Errorf("suspended %q, trees %q", p.Suspended, w.trees.made())
		}
	})
}

// A template without an id would give every task one branch.
func TestATemplateWithoutAnIDSuspendsBeforeATree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.source.Settings = settings.Team{BranchTemplate: "next"}
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if p := w.projectNow(); !strings.Contains(p.Suspended, "git.branch_template") || len(w.trees.made()) != 0 {
			t.Errorf("suspended %q, trees %q", p.Suspended, w.trees.made())
		}
	})
}

func TestATreeCarriesWhatTheTeamNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		w.source.Settings = settings.Team{Carry: []string{"node_modules"}}
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if len(w.trees.carried) != 1 || !slices.Equal(w.trees.carried[0], []string{"node_modules"}) {
			t.Errorf("carried %q", w.trees.carried)
		}
		// The stage that sends is told the branch the run was given when it started.
		if r := w.runs(); len(r) != 1 || r[0].Branch != "task/a" || w.agent.requests()[0].Run.Branch != "task/a" {
			t.Errorf("%+v", r)
		}
	})
}

// A project that cannot start does not keep the turn: the one place goes to one that can.
func TestAProjectThatCannotFetchHoldsNoOtherUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		other := w.second(nodes.Free)
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
		w.queue("a", 0)
		w.queue("b", 1)
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		// The first in the list has never started, so the turn is its.
		l.Bases, l.Pause = &bases{commit: freshTip, fail: map[string]error{root: fault{executors.Network}}}, time.Hour
		stop := run(w, l)
		defer stop()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		var order []string
		for _, r := range w.runs() {
			order = append(order, r.Project)
		}
		if !slices.Equal(order, []string{other.ID, other.ID}) {
			t.Errorf("runs of %q", order)
		}
	})
}

// A pull request that waits to be merged takes nothing from the machine.
func TestTheMachineDoesNotCountAWaitingMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state = forge.State{Head: o.state.Head, Pending: 1} })
		other := w.second(nodes.Free)
		w.must(w.engine(w.store).SetReach(w.ctx, other.ID, reach.Merge))
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
		w.queue("a", 0)
		w.queue("b", 1)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		got := map[string]int{}
		for _, r := range w.runs() {
			got[r.Project]++
		}
		// Each project waits for its own merge alone.
		if got[w.project] != 1 || got[other.ID] != 1 {
			t.Errorf("runs %v", got)
		}
	})
}

// A run that was answered has its base already, so no merge holds it.
func TestAnAnsweredRunDoesNotWaitForAMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state = forge.State{Head: o.state.Head, Pending: 1} })
		asked := false
		w.agent.do = func(req executors.Request) turn {
			if asked || req.Run.Task != "first" {
				return turn{}
			}
			asked = true
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
				`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
		}
		r := w.auto("first", nodes.Stops)
		w.queue("second", 1)
		stop := w.daemon(w.store)
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		w.expectTaken("first", "second")
		w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		stop = w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := w.run(r.ID); got.Status != nodes.RunCompleted {
			t.Error(w.state(r.ID))
		}
	})
}

// teamRead keeps the commits the team's file was read at.
type teamRead struct {
	nodes.Source
	mu *sync.Mutex
	at *[]string
}

func (s teamRead) Team(ctx context.Context, root, commit string) (settings.Team, error) {
	s.mu.Lock()
	*s.at = append(*s.at, commit)
	s.mu.Unlock()
	return s.Source.Team(ctx, root, commit)
}

// The team's rules are those of the base that was fetched, and their fix belongs where it was
// fetched from. A copy that does not give them is made anew, as for the process.
func TestTheTeamsRulesAreThoseOfTheFetchedBase(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		says   string
		mended int
	}{
		"invalid": {err: fmt.Errorf("%w: git.flow is wrong", settings.ErrInvalid), says: "default branch on GitHub"},
		"damaged": {err: errors.New("unable to read a blob"), mended: 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.source.TeamErr = c.err
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				b := &bases{commit: freshTip, mend: func() bool { return true }}
				var read []string
				l := w.leader(w.store)
				l.Bases, l.Pause = b, time.Hour
				l.Engine.Source = teamRead{w.source, &sync.Mutex{}, &read}
				stop := run(w, l)
				defer stop()
				time.Sleep(time.Minute)
				synctest.Wait()
				p := w.projectNow()
				if len(read) == 0 || read[0] != freshTip || b.mended != c.mended || !strings.Contains(p.Suspended, c.says) || len(w.trees.made()) != 0 {
					t.Errorf("read at %q, mended %d times, suspended %q", read, b.mended, p.Suspended)
				}
			})
		})
	}
}

// A ready run whose base no repository gives takes nothing from the machine, so that it stops no
// other project.
func TestARunWhoseBaseIsLostTakesNoPlaceOfTheMachine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		asked := false
		w.agent.do = func(req executors.Request) turn {
			if asked {
				return turn{}
			}
			asked = true
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: []byte(
				`{"questions":[{"id":"q1","text":"Which store?","options":["sqlite"],"recommended":"sqlite","reason":"one machine"}]}`)}}
		}
		w.must(w.engine(w.store).SetMachineParallel(w.ctx, 1))
		r := w.auto("first", nodes.Stops)
		stop := w.daemon(w.store)
		settle()
		stop()
		other := w.second(nodes.Off)
		w.autopilot(nodes.Off)
		w.must(w.engine(w.store).Answer(w.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
		w.queue("second", 0)
		w.must(w.engine(w.store).SetAutopilot(w.ctx, other.ID, nodes.Free))

		b := &bases{commit: freshTip, lost: map[string]bool{head: true}, fail: map[string]error{root: fault{executors.Network}}}
		l := w.leader(w.store)
		l.Bases = b
		stop = run(w, l)
		defer stop()
		settle()
		var taken []string
		for _, x := range w.runs() {
			if x.Project == other.ID {
				taken = append(taken, x.Task)
			}
		}
		// Both tasks of the queue, one after the other in the one place.
		if got := w.run(r.ID); got.Status != nodes.RunReady || len(taken) == 0 {
			t.Errorf("%s; the other project took %q", w.state(r.ID), taken)
		}
	})
}

// elsewhere is a forge that is asked for a branch name.
type elsewhere struct {
	mu    sync.Mutex
	taken bool
	err   error
	asked []string
}

func (f *elsewhere) BranchTipsOnForge(context.Context, string, string, string) ([]nodes.Tip, error) {
	return nil, f.err
}

func (f *elsewhere) BranchOnForge(_ context.Context, _, _, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, name)
	return f.taken, f.err
}

// The forge is asked for the branch of a new run only where something is asked of it anyway; a name
// it has gives the run another, and a forge that does not answer starts nothing and suspends nothing.
func TestTheForgeIsAskedForABranchBeforeARun(t *testing.T) {
	for _, level := range []reach.Level{reach.Commit, reach.Merge} {
		w := newWorld(t)
		w.reach(level)
		w.task("a")
		forge := &elsewhere{taken: true}
		l := w.leader(w.store)
		l.Engine.Forge = forge
		r, err := l.StartManual(w.ctx, w.project, "a")
		w.must(err)
		if asked := level != reach.Commit; (len(forge.asked) == 1) != asked || (r.Branch != "task/a") != asked {
			t.Errorf("at %s: asked %q, branch %q", level, forge.asked, r.Branch)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		forge := &elsewhere{err: fault{executors.Network}}
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Engine.Forge = forge
		stop := run(w, l)
		defer stop()
		// Asked again after a pause, and the task is not set aside for the ten minutes a refused one is.
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		forge.mu.Lock()
		asked := len(forge.asked)
		forge.err = nil
		forge.mu.Unlock()
		if p := w.projectNow(); asked < 2 || p.Suspended != "" || len(w.runs()) != 0 {
			t.Fatalf("asked %d times, suspended %q, %d runs", asked, p.Suspended, len(w.runs()))
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(w.runs()) != 1 {
			t.Errorf("%d runs once the forge answers", len(w.runs()))
		}
	})
	// What no repeat would get past stops the autopilot.
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		l := w.leader(w.store)
		l.Engine.Forge = &elsewhere{err: fault{executors.Authentication}}
		stop := run(w, l)
		defer stop()
		settle()
		if p := w.projectNow(); !strings.Contains(p.Suspended, "authentication") || len(w.runs()) != 0 {
			t.Errorf("suspended %q, %d runs", p.Suspended, len(w.runs()))
		}
	})
}

// shipping is what the ship stage of the only run came to: its attempts, and how often a runtime was
// started for it.
func (w *world) shipping() (run nodes.Run, attempts []nodes.Attempt, started int) {
	w.t.Helper()
	run = w.runs()[0]
	w.read(func(tx nodes.Tx) error {
		list, err := tx.Nodes(run.ID)
		for _, n := range list {
			if n.Stage == process.Ship && err == nil {
				attempts, err = tx.Attempts(n.ID)
			}
		}
		return err
	})
	return run, attempts, len(w.shipped())
}

// The team's rules are asked again when the work is to be sent, at the run's own base: a run from
// before Reel read them, or one moved onto a route that sends, sends nothing they forbid. It waits
// for the person with the reason, once.
func TestTheTeamsRulesAreAskedAgainBeforeShip(t *testing.T) {
	for name, c := range map[string]struct {
		team  settings.Team
		level reach.Level
		says  string
	}{
		"a hook":       {settings.Team{HooksShip: []string{"a.sh"}}, reach.Merge, "hooks.ship"},
		"staging":      {settings.Team{Flow: "staging"}, reach.Commit, "git.flow"},
		"no forge":     {settings.Team{Forge: "none"}, reach.Ask, "forge: none"},
		"another base": {settings.Team{BaseBranch: "develop"}, reach.PullRequest, "develop"},
		"unreadable":   {settings.Team{}, reach.Merge, "git.flow is wrong"},
	} {
		for _, mode := range []nodes.Switch{nodes.Off, nodes.Free} {
			t.Run(name+" "+string(mode), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					// The verification would meet a file that cannot be read before ship does.
					w.unmarked()
					w.reach(c.level)
					if mode == nodes.Off {
						w.manual("a")
					} else {
						w.auto("a", mode)
					}
					// What the base says was not asked when the run started.
					w.source.Settings = c.team
					if name == "unreadable" {
						w.source.TeamErr = fmt.Errorf("%w: git.flow is wrong", settings.ErrInvalid)
					}
					stop := w.daemon(w.store)
					defer stop()
					settle()
					settle()
					run, attempts, started := w.shipping()
					if run.Status != nodes.RunWaiting || run.Need != nodes.NeedAccess || started != 0 || len(attempts) != 1 ||
						attempts[0].Failure.Kind != executors.Configuration || !strings.Contains(attempts[0].Failure.Message, c.says) {
						t.Errorf("%s %s, %d started, %+v", run.Status, run.Need, started, attempts)
					}
					if p := w.projectNow(); (p.Suspended != "") != (mode != nodes.Off) {
						t.Errorf("suspended %q", p.Suspended)
					}
				})
			})
		}
	}
}

// A run that already waits to be seen offers nothing that would be refused: the preview gives the
// reason. Where the rule is one of pull requests, a lower level lets the work be shown and sent; under
// a flow Reel cannot follow the run can only be closed.
func TestARunThatWaitsToBeShownIsHeldByTheRules(t *testing.T) {
	for name, c := range map[string]struct {
		team settings.Team
		says string
		// the level Commit is refused too
		always bool
	}{
		"a hook":       {team: settings.Team{HooksShip: []string{"a.sh"}}, says: "hooks.ship"},
		"no forge":     {team: settings.Team{Forge: "none"}, says: "forge: none"},
		"another base": {team: settings.Team{BaseBranch: "develop"}, says: "develop"},
		"staging":      {team: settings.Team{Flow: "staging"}, says: "git.flow", always: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				run := w.runs()[0]
				if run.Need != nodes.NeedSend {
					t.Fatalf("%s %s", run.Status, run.Need)
				}
				w.source.Settings = c.team
				preview := func() error {
					_, err := w.leader(w.store).Preview(w.ctx, run.ID)
					return err
				}
				refused := func() {
					t.Helper()
					if err := preview(); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) {
						t.Errorf("the preview: %v", err)
					}
				}
				refused()
				w.reach(reach.Commit)
				if c.always {
					refused()
					w.must(w.engine(w.store).Cancel(w.ctx, run.ID, "closed"))
					settle()
					if got, _, started := w.shipping(); got.Status != nodes.RunCancelled || started != 0 {
						t.Errorf("%s, %d started", got.Status, started)
					}
					return
				}
				w.must(preview())
				w.must(w.engine(w.store).Send(w.ctx, run.ID, digest, false))
				settle()
				if got, _, started := w.shipping(); got.Status != nodes.RunCompleted || started != 1 || w.shipped()[0].Run.Reach != reach.Commit {
					t.Errorf("%s %s, %d started", got.Status, got.Need, started)
				}
			})
		})
	}
}

// The access of the checks is the project's at the start of each attempt: a change leaves the one
// under way alone. Only a person sets it, a project begins closed, and whether somebody waits for CI
// goes with it.
func TestTheAccessOfTheChecksIsReadAtEachAttempt(t *testing.T) {
	for level, ci := range map[reach.Level]bool{reach.Commit: false, reach.Branch: false, reach.PullRequest: true, reach.Merge: true} {
		t.Run(string(level), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.source.Settings = settings.Team{Profiles: []string{"go"}}
				w.reach(level)
				e := w.engine(w.store)
				var told []executors.Checks
				w.agent.do = func(req executors.Request) turn {
					if req.Stage != "verify" {
						return turn{}
					}
					told = append(told, *req.Checks)
					if len(told) == 1 {
						w.must(e.SetCheckAccess(w.ctx, w.project, nodes.Closed))
						return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Crash, Message: "no"}}}
					}
					return turn{}
				}
				var p nodes.Project
				w.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(w.project); return err })
				if p.Access != nodes.Closed {
					t.Fatalf("a new project is %q", p.Access)
				}
				if err := e.SetCheckAccess(w.ctx, w.project, "wide"); !errors.Is(err, nodes.ErrRefused) {
					t.Errorf("wide: %v", err)
				}
				w.must(e.SetCheckAccess(w.ctx, w.project, nodes.Open))
				w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if len(told) != 2 || told[0].Access != "open" || told[1].Access != "closed" || told[0].ToCI != ci || told[1].ToCI != ci {
					t.Fatalf("told %+v", told)
				}
				var said []string
				w.read(func(tx nodes.Tx) error {
					events, err := tx.Events(0, 0)
					for _, ev := range events {
						if ev.Type == "project.check_access" {
							said = append(said, string(ev.Actor)+" "+ev.Reason)
						}
					}
					return err
				})
				if !slices.Equal(said, []string{"person open", "person closed"}) {
					t.Errorf("the journal says %q", said)
				}
			})
		})
	}
}

// The names of the checks seen on pull requests are asked for at each attempt of a verification whose checks
// may be left to CI, and a forge that does not answer gives none and fails no attempt.
func TestTheChecksOfPullRequestsAreNamed(t *testing.T) {
	for name, failing := range map[string]error{"answered": nil, "silent": errors.New("no answer")} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.source.Settings = settings.Team{Profiles: []string{"go"}}
				w.reach(reach.Merge)
				w.outbox.names, w.outbox.namesErr = []string{"checks"}, failing
				var told []executors.Checks
				w.agent.do = func(req executors.Request) turn {
					if req.Stage == "verify" {
						told = append(told, *req.Checks)
					}
					return turn{}
				}
				w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				want := []string{"checks"}
				if failing != nil {
					want = nil
				}
				if len(told) != 1 || !slices.Equal(told[0].Seen, want) {
					t.Errorf("told %+v", told)
				}
			})
		})
	}
}
