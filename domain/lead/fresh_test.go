package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// redElsewhere is a verification with a red check of what the change does not touch.
var redElsewhere = &executors.Result{Status: executors.Completed, Kind: artifacts.Verification, Framed: true, Checked: true, Usage: usage,
	Artifact: []byte("---\nresult: failed\nchecks: blocked\njudged: 1\n---\n# Verification\n## Checks run by Reel\ngo: tests (go test): blocked (red without the change too: old TestA: a_test.go:1: no Node)\n\n## The agent's report\n\n## Judged\n\n- fault | the brief | go test\n")}

// brokenOnce has the first verification of a task red with what is not the change's, and every later
// one green: the default branch was mended in between.
func (w *world) brokenOnce() {
	red := true
	w.agent.do = func(req executors.Request) turn {
		if req.Output != artifacts.Verification || !red {
			return turn{}
		}
		red = false
		return turn{result: redElsewhere}
	}
}

// classes gives the world routes of T1, T2 and T3 with a reader of repairs that end in ship.
func (w *world) classes() {
	gated := processtest.Gated()
	ship := processtest.Shipping(process.T1).Stages
	last := ship[len(ship)-1]
	for class, route := range map[process.Class]process.Route{
		process.T1: gated.Depths[process.Lean][process.T1], process.T2: gated.Routes[process.T2], process.T3: gated.Routes[process.T3],
	} {
		route.Depth = ""
		ships := last
		// What is sent is what the route writes.
		ships.Inputs = slices.DeleteFunc(slices.Clone(last.Inputs), func(k artifacts.Kind) bool {
			return k != artifacts.Brief && !slices.ContainsFunc(route.Stages, func(s process.Stage) bool { return s.Output == k })
		})
		route.Stages = append(slices.Clone(route.Stages), ships)
		w.source.Proc.Routes[class] = route
	}
	for id, text := range gated.Instructions {
		w.source.Proc.Instructions[id] = text
	}
	agent := w.agent.do
	w.agent.do = func(req executors.Request) turn {
		if req.Output == artifacts.Design {
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Design, Usage: usage,
				Artifact: []byte("# Design\n\nThe shape.\n\n## Gate questions\n\nNone.\n")}}
		}
		if req.Output == artifacts.PlanCheck {
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.PlanCheck, Usage: usage,
				Artifact: []byte("---\nfindings: 0\n---\n# Check\n")}}
		}
		return agent(req)
	}
}

// fresh presses "Continue on fresh main" as the page does.
func (w *world) fresh(run string) (nodes.Run, error) {
	return w.fixer().ContinueOnFresh(w.ctx, run, nil)
}

// waitsRed leads a run of the class until its verification holds it.
func (w *world) waitsRed(mode nodes.Switch, class process.Class) nodes.Run {
	w.t.Helper()
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: "a", Title: "a", Class: class}))
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, mode))
	w.trees.list = append(w.trees.list, workspace.Tree{Run: "tree-a", Path: "/work/trees/a"})
	r, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, "a", head, "/work/trees/a")
	w.must(err)
	stop := w.daemon(w.store)
	settle()
	stop()
	if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification {
		w.t.Fatal(w.state(r.ID))
	}
	return r
}

// waitsRedInCheckout is a manual run whose verification holds it, with its change in the checkout.
func (w *world) waitsRedInCheckout() nodes.Run {
	w.t.Helper()
	r := w.manual("a")
	stop := w.daemon(w.store)
	settle()
	stop()
	if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification {
		w.t.Fatal(w.state(r.ID))
	}
	w.trees.changes = []string{"a.go"}
	return r
}

func (w *world) newest(task string) (r nodes.Run) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: w.project, Task: task})
		if len(runs) > 0 {
			r = runs[len(runs)-1]
		}
		return err
	})
	return r
}

// AC-01: once the default branch is mended, a run goes on to sending and writes nothing again.
func TestARunIsContinuedAndSentWithoutAnotherImplement(t *testing.T) {
	for _, class := range []process.Class{process.T1, process.T2, process.T3} {
		t.Run(string(class), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.brokenOnce()
				w.classes()
				old := w.waitsRed(nodes.Free, class)
				wrote := len(w.agent.stages())
				next, err := w.fresh(old.ID)
				w.must(err)
				if next.BaseCommit != base || next.Tree == old.Tree || !next.OwnTree || next.Status != nodes.RunReady {
					t.Fatalf("%+v", next)
				}
				stop := w.daemon(w.store)
				settle()
				stop()
				if got := w.run(next.ID); got.Status != nodes.RunCompleted {
					t.Fatal(w.state(next.ID))
				}
				after := w.agent.stages()[wrote:]
				if slices.Contains(after, "implement") || !slices.Contains(after, process.Ship) || after[0] != "verify" {
					t.Errorf("started after the press: %v", after)
				}
				if got := w.trees.patches; len(got) != 1 || got[0] != "patch of change" {
					t.Errorf("put: %q", got)
				}
				if w.trees.was != old.BaseCommit {
					t.Errorf("the patch was made from %s, Put was told %s", old.BaseCommit, w.trees.was)
				}
				for _, tree := range []string{old.Tree, next.Tree} {
					if !slices.Contains(w.trees.gone(), tree) {
						t.Errorf("the tree %s is left: %q", tree, w.trees.gone())
					}
				}
			})
		})
	}
}

// Whatever fails before the run is replaced leaves it as it was, and no tree.
func TestAContinuationThatFailsChangesNothing(t *testing.T) {
	no := errors.New("no")
	for name, c := range map[string]struct {
		set  func(w *world)
		says string
	}{
		"nothing new":          {set: func(w *world) { w.parted = forge.Apart{} }, says: "nothing new"},
		"unpushed commits":     {set: func(w *world) { w.parted = forge.Apart{Only: 2, New: 3} }, says: "lacks"},
		"the question fails":   {set: func(w *world) { w.partErr = no }},
		"no tree":              {set: func(w *world) { w.trees.createErr = no }},
		"filling fails":        {set: func(w *world) { w.trees.fillErr = no }},
		"the patch is another": {set: func(w *world) { w.trees.putErr = workspace.ErrMoved }, says: "does not fit"},
		"the settings":         {set: func(w *world) { w.source.TeamErr = no }},
		"it cannot be sent":    {set: func(w *world) { w.outbox.refuse = no }},
		"answered meanwhile": {set: func(w *world) {
			w.trees.putting = func() {
				w.must(w.engine(w.store).Cancel(w.ctx, w.newest("a").ID, "no"))
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.brokenOnce()
				old := w.waitsRed(nodes.Stops, process.T1)
				c.set(w)
				made := len(w.trees.made())
				_, err := w.fresh(old.ID)
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Fatalf("%v", err)
				}
				now := w.newest("a")
				want := nodes.RunWaiting
				if name == "answered meanwhile" {
					want = nodes.RunCancelled
				}
				if now.ID != old.ID || now.Status != want {
					t.Errorf("the run is %s %s", now.ID, now.Status)
				}
				for _, tree := range w.trees.made()[made:] {
					if !slices.Contains(w.trees.gone(), tree) {
						t.Errorf("the tree %s is left", tree)
					}
				}
			})
		})
	}
}

// The change a manual run left in the checkout goes with it, and what a person changed since stays.
func TestAContinuedRunGivesTheCheckoutBack(t *testing.T) {
	for name, c := range map[string]struct {
		set      func(w *world)
		restored bool
		said     string
		// crash is a daemon that ended before it looked at the checkout.
		crash bool
	}{
		"given back":        {restored: true, said: nodes.CheckoutRestored},
		"a file was edited": {set: func(w *world) { w.trees.restoreErr = workspace.ErrBusy }, said: nodes.CheckoutLeft},
		"on another commit": {set: func(w *world) { w.checkedOut = "4444444444444444444444444444444444444444" }, said: nodes.CheckoutLeft},
		"after a crash":     {restored: true, said: nodes.CheckoutRestored, crash: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.brokenOnce()
				old := w.waitsRedInCheckout()
				if c.set != nil {
					c.set(w)
				}
				if c.crash {
					e := w.engine(w.store)
					e.Reader = nil
					stopped, err := e.MayContinue(w.ctx, old.ID)
					w.must(err)
					_, err = e.ContinueOnFresh(w.ctx, stopped, base, "/work/trees/next", strings.Repeat("3", 40))
					w.must(err)
					stop := w.daemon(w.store)
					settle()
					stop()
				} else {
					next, err := w.fresh(old.ID)
					w.must(err)
					// The new run is manual still, and is led in its own tree past the checkout.
					stop := w.daemon(w.store)
					settle()
					stop()
					if got := w.run(next.ID); got.Mode != nodes.Manual || got.InCheckout() || got.Need == nodes.NeedVerification {
						t.Fatal(w.state(next.ID))
					}
				}
				if got := w.events(old.ID, c.said); len(got) != 1 {
					t.Fatalf("%s: %v", c.said, w.events(old.ID, "checkout."))
				}
				if got := len(w.trees.restored) == 1; got != c.restored {
					t.Errorf("restored %q", w.trees.restored)
				}
				if c.restored && w.trees.restored[0] != "patch of change" {
					t.Errorf("restored %q", w.trees.restored)
				}
			})
		})
	}
}

// The tree of a replaced run goes where the run that replaced it has another, and stays where a
// later run of another class works in it.
func TestTheTreeOfAContinuedRunIsRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.brokenOnce()
		old := w.waitsRed(nodes.Stops, process.T1)
		next, err := w.fresh(old.ID)
		w.must(err)
		if got := w.trees.gone(); !slices.Contains(got, old.Tree) || slices.Contains(got, next.Tree) {
			t.Fatalf("removed %q", got)
		}
		// A run of another class takes the tree over.
		later := next
		later.ID, later.Previous, later.Class = "later", next.ID, process.T2
		w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
			replaced := next
			replaced.Status = nodes.RunSuperseded
			if err := tx.UpdateRun(replaced); err != nil {
				return err
			}
			return tx.InsertRun(later)
		}))
		stop := w.daemon(w.store)
		settle()
		stop()
		if got := w.trees.gone(); slices.Contains(got, next.Tree) {
			t.Errorf("the shared tree was removed: %q", got)
		}
	})
}

// The step of a carried change is talked about on the model that wrote it, not on the one chosen since:
// its node has no attempt of its own, but a model did answer.
func TestAConversationAboutACarriedChangeKeepsItsModel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.brokenOnce()
		d.classes()
		engine := d.engine(d.store)
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("opus")))
		old := d.waitsRed(nodes.Free, process.T1)
		d.choose(engine.SetStageModel(d.ctx, d.project, "implement", claude("fable")))
		next, err := d.fresh(old.ID)
		d.must(err)
		defer run(d.world, l)()
		settle()
		for _, stage := range []string{"implement", process.Ship} {
			talk, _ := d.discuss(l, next.ID, stage)
			if got := d.heard().Executor; got != claude("opus") {
				t.Errorf("about %s: %+v", stage, got)
			}
			d.must(talk.Close(d.ctx))
			settle()
		}
	})
}
