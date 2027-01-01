package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// refusal is what Reel writes when scripts of a gate refused.
func refusal(checks string, lines ...string) executors.Result {
	return executors.Result{Status: executors.Completed, Kind: artifacts.Refusal,
		Artifact: []byte("---\nresult: failed\nchecks: " + checks + "\n---\n\n## Checks run by Reel\n\n" + strings.Join(lines, "\n") + "\n")}
}

// scripted is a harness whose T1 route has its reader of repairs and ends in Reel's own stage, each
// guarded by the project's scripts.
func scripted(t *testing.T, position nodes.Switch) *harness {
	h := newHarness(t, position)
	h.source.Proc = processtest.Classes()
	route := h.source.Proc.Routes[process.T1]
	ship := processtest.Shipping(process.T1).Stages[4]
	ship.Hooks = true
	route.Stages = append(slices.Clone(route.Stages), ship)
	h.source.Proc.Routes[process.T1] = route
	return h
}

// to leads a run to the stage, each stage before it with its output.
func (h *harness) to(mode nodes.Switch, stage string) nodes.Run {
	h.Helper()
	start := h.auto
	if mode == nodes.Off {
		start = h.manual
	}
	r := start("a")
	h.reach(r.ID, stage)
	return r
}

func (h *harness) reach(run, stage string) {
	h.Helper()
	for range 10 {
		now := h.node(run).Stage
		if now == stage {
			return
		}
		s, _ := h.run(run).Route.Stage(now)
		h.end(run, output(s.Output))
	}
	h.Fatalf("%s is never reached", stage)
}

// kindsOf are the kinds of a node's inputs.
func (h *harness) kindsOf(n nodes.Node) (out []artifacts.Kind) {
	h.Helper()
	all := h.artifacts("a")
	for _, id := range n.Inputs {
		if i := slices.IndexFunc(all, func(a artifacts.Envelope) bool { return a.ID == id }); i >= 0 {
			out = append(out, all[i].Kind)
		}
	}
	return out
}

func refusals(kinds []artifacts.Kind) (n int) {
	for _, k := range kinds {
		if k == artifacts.Refusal {
			n++
		}
	}
	return n
}

var atConsolidate = refusal("failed", "hooks.consolidate: a.sh: fail (exited 1)")

// A refused consolidation tries itself, then the change goes back, then a person is asked: two
// repairs in all, in every mode.
func TestARefusedConsolidationIsRepairedTwice(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := scripted(t, mode)
		r := h.to(mode, "consolidate")
		first := h.node(r.ID)
		h.end(r.ID, atConsolidate)
		again := h.node(r.ID)
		if again.Stage != "consolidate" || again.From != first.ID || refusals(h.kindsOf(again)) != 1 || h.run(r.ID).Status == nodes.RunWaiting {
			t.Fatalf("%s: first: %s %v, %s", mode, again.Stage, h.kindsOf(again), h.run(r.ID).Status)
		}
		h.end(r.ID, atConsolidate)
		back := h.node(r.ID)
		// A consolidation's own try wrote no change, so nothing is told of a change that stayed.
		if back.Stage != "implement" || refusals(h.kindsOf(back)) != 1 || !slices.Contains(h.kindsOf(back), artifacts.Change) {
			t.Fatalf("%s: second: %s %v", mode, back.Stage, h.kindsOf(back))
		}
		// The script is red again, and that is told; a change that stayed is not.
		var signs []string
		for _, e := range h.events() {
			if e.Run == r.ID && e.Type == "run.stuck" {
				signs = append(signs, e.Reason)
			}
		}
		if len(signs) != 1 || !strings.Contains(signs[0], "hooks.consolidate: a.sh: fail is red again after repair 1") {
			t.Fatalf("%s: signs %q", mode, signs)
		}
		h.reach(r.ID, "consolidate")
		if refusals(h.kindsOf(h.node(r.ID))) != 0 {
			t.Fatalf("%s: the next round is given an old refusal: %v", mode, h.kindsOf(h.node(r.ID)))
		}
		h.end(r.ID, atConsolidate)
		got := h.run(r.ID)
		if got.Status != nodes.RunWaiting || got.Need != nodes.NeedHooks {
			t.Fatalf("%s: third: %s %s %q", mode, got.Status, got.Need, got.Reason)
		}
		// Counted as a failed run of the autopilot, once.
		if want := map[nodes.Switch]int{nodes.Off: 0, nodes.Stops: 1, nodes.Free: 1}[mode]; h.projectNow().Failures != want {
			t.Errorf("%s: %d failures, want %d", mode, h.projectNow().Failures, want)
		}
	}
}

// A repair of a verification counts in the same two.
func TestTheRepairsOfAGateAreTheSameTwo(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	r := h.to(nodes.Stops, "verify")
	h.end(r.ID, checked("failed", "failed", "hooks.ready: a.sh: fail (exited 1)"))
	if h.node(r.ID).Stage != "implement" {
		t.Fatalf("%s", h.node(r.ID).Stage)
	}
	h.reach(r.ID, "consolidate")
	h.end(r.ID, atConsolidate)
	h.end(r.ID, atConsolidate)
	if got := h.run(r.ID); got.Need != nodes.NeedHooks {
		t.Fatalf("a third repair: %s %s at %s", got.Status, got.Need, h.node(r.ID).Stage)
	}
}

// What is refused at the sending is never sent back by Reel, and what was blocked at either gate is
// no change's to mend: neither spends a repair, and no run is closed for it.
func TestARefusalThatWaitsAtOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stage string
		res   executors.Result
	}{
		"ship":                  {"ship", refusal("failed", "hooks.ship: a.sh: fail (exited 1)")},
		"blocked consolidation": {"consolidate", refusal("blocked", "hooks.consolidate: a.sh: blocked (did not finish in 5m and was stopped)")},
		"blocked verification":  {"verify", checked("blocked", "failed", "hooks.ready: a.sh: blocked (it could not start, exit 127)")},
	} {
		for _, mode := range []nodes.Switch{nodes.Stops, nodes.Free} {
			h := scripted(t, mode)
			r := h.to(mode, c.stage)
			before := len(h.nodesOf(r.ID))
			h.end(r.ID, c.res)
			got := h.run(r.ID)
			want := nodes.NeedHooks
			if c.stage == "verify" {
				want = nodes.NeedVerification
			}
			if got.Status != nodes.RunWaiting || got.Need != want || len(h.nodesOf(r.ID)) != before || h.projectNow().Failures != 1 {
				t.Errorf("%s %s: %s %s, %d nodes", name, mode, got.Status, got.Need, len(h.nodesOf(r.ID)))
			}
			if slices.ContainsFunc(h.decisions(r.ID), func(d nodes.Decision) bool { return d.Kind == "repair" }) {
				t.Errorf("%s %s: a repair was spent", name, mode)
			}
		}
	}
}

// Turned free while it waits on a refusal, a run is not closed, and nothing is set aside for it.
func TestAFreeRunDoesNotGoPastARefusal(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	r := h.to(nodes.Stops, "ship")
	h.end(r.ID, refusal("failed", "hooks.ship: a.sh: fail (exited 1)"))
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedHooks || h.node(r.ID).Stage != "ship" {
		t.Errorf("%s %s", got.Status, got.Need)
	}
}

// Only a stage the scripts guard may answer with a refusal.
func TestARefusalOfAStageNoScriptGuards(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stage string
		plain bool
	}{"implement": {"implement", false}, "verify": {"verify", false}, "a run begun before": {"consolidate", true}} {
		h := scripted(t, nodes.Stops)
		if c.plain {
			route := h.source.Proc.Routes[process.T1]
			for i := range route.Stages {
				route.Stages[i].Hooks = false
			}
		}
		r := h.to(nodes.Stops, c.stage)
		h.end(r.ID, atConsolidate)
		a := h.attemptsOf(h.node(r.ID).ID)
		if h.node(r.ID).Stage != c.stage || a[len(a)-1].Status != nodes.AttemptFailed || a[len(a)-1].Failure.Kind != executors.Validation {
			t.Errorf("%s: %s %+v", name, h.node(r.ID).Stage, a[len(a)-1])
		}
	}
}

// A person repeats the stage or sends the change back, which starts the count of repairs anew.
func TestAPersonAtARefusal(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	r := h.to(nodes.Stops, "ship")
	h.end(r.ID, refusal("failed", "hooks.ship: a.sh: fail (exited 1)"))
	at := h.node(r.ID)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if n := h.node(r.ID); n.Stage != "ship" || n.From != at.ID || !slices.Equal(n.Inputs, at.Inputs) || h.run(r.ID).Status != nodes.RunReady {
		t.Fatalf("repeat: %+v", n)
	}
	if _, ok, err := h.engine.Activate(h.ctx, h.project, r.ID); err != nil || !ok {
		t.Fatalf("activate: %v %v", ok, err)
	}
	h.end(r.ID, refusal("failed", "hooks.ship: a.sh: fail (exited 1)"))
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	back := h.node(r.ID)
	if back.Stage != "implement" || refusals(h.kindsOf(back)) != 1 || !slices.Contains(h.kindsOf(back), artifacts.Change) {
		t.Fatalf("rework: %s %v", back.Stage, h.kindsOf(back))
	}
	if d := h.decisions(r.ID); d[len(d)-1].Kind != "rework" || d[len(d)-1].By != journal.Person {
		t.Errorf("%+v", d[len(d)-1])
	}
}

// Only a person sets a refusal aside, with a reason, only one the run waits on; when nothing else
// stands the stage is taken again.
func TestSettingARefusalAside(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	r := h.to(nodes.Stops, "ship")
	waive := func(gate, path, reason string) error { return h.engine.Waive(h.ctx, r.ID, gate, path, reason) }
	if err := waive("ship", "a.sh", "early"); !refused(err) {
		t.Fatalf("on a running run: %v", err)
	}
	h.end(r.ID, refusal("failed", "hooks.ship: a.sh: fail (exited 1)", "hooks.ship: b c.sh: blocked (is absolute)", "hooks.ship: ok.sh: pass"))
	at := h.node(r.ID)
	for name, err := range map[string]error{
		"no reason":      waive("ship", "a.sh", " \n "),
		"a key":          waive("ship", "a.sh", "ghp_"+strings.Repeat("a1", 18)),
		"another gate":   waive("ready", "a.sh", "x"),
		"another script": waive("ship", "z.sh", "x"),
		"a passed one":   waive("ship", "ok.sh", "x"),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.must(waive("ship", "a.sh", "not\ntoday"))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || h.node(r.ID).ID != at.ID {
		t.Fatalf("one of two: %s", got.Status)
	}
	h.must(waive("ship", "a.sh", `still not, see a\b`))
	var waived []nodes.Waiver
	read := func() {
		now := h.run(r.ID)
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
			waived, err = nodes.Waivers(tx, now)
			return err
		}))
	}
	read()
	if !slices.Equal(waived, []nodes.Waiver{{Gate: "ship", Path: "a.sh", Reason: `still not, see a\b`}}) {
		t.Fatalf("%+v", waived)
	}
	h.must(waive("ship", "b c.sh", "gone"))
	n := h.node(r.ID)
	if n.Stage != "ship" || n.From != at.ID || h.run(r.ID).Status != nodes.RunReady {
		t.Fatalf("%+v %s", n, h.run(r.ID).Status)
	}
	read()
	if len(waived) != 2 || waived[1] != (nodes.Waiver{Gate: "ship", Path: "b c.sh", Reason: "gone"}) {
		t.Errorf("%+v", waived)
	}
	for _, d := range h.decisions(r.ID) {
		if d.Kind == "waive" && d.By != journal.Person {
			t.Errorf("%+v", d)
		}
	}
}

// While something else is red, setting every script aside starts nothing.
func TestARefusalBesideARedCheckStillStands(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Off)
	r := h.to(nodes.Off, "verify")
	for range 3 {
		h.reach(r.ID, "verify")
		h.end(r.ID, checked("failed", "failed", "hooks.ready: a.sh: fail (exited 1)", "tree: files changed by the project's scripts: fail (x)"))
	}
	at := h.node(r.ID)
	if h.run(r.ID).Need != nodes.NeedVerification {
		t.Fatalf("%s", h.run(r.ID).Need)
	}
	h.must(h.engine.Waive(h.ctx, r.ID, "ready", "a.sh", "because"))
	if h.run(r.ID).Status != nodes.RunWaiting || h.node(r.ID).ID != at.ID {
		t.Errorf("%s", h.run(r.ID).Status)
	}
}

// A refusal sent nothing: its run holds no place for a merge.
func TestARefusalTakesNoPlaceOfAMerge(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	h.must(h.engine.SetReach(h.ctx, h.project, "merge"))
	r := h.to(nodes.Stops, "ship")
	h.end(r.ID, refusal("failed", "hooks.ship: a.sh: fail (exited 1)"))
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	taken := -1
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { taken, err = nodes.PlacesTaken(tx, h.project); return err }))
	if taken != 0 {
		t.Errorf("%d", taken)
	}
}

// A project whose scripts say nothing goes as before.
func TestARunWithNothingRefused(t *testing.T) {
	t.Parallel()
	h := scripted(t, nodes.Stops)
	r := h.to(nodes.Stops, "ship")
	h.end(r.ID, output(artifacts.PullRequest))
	if got := h.run(r.ID); got.Status != nodes.RunCompleted {
		t.Errorf("%s", got.Status)
	}
}
