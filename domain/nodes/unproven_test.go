package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

const (
	noUI      = "## Not proven\n\n- the page in a browser | no browser runs here\n"
	aFault    = "## Faults\n\n- criterion | AC-01 | the page shows nothing for an empty list\n"
	noFault   = "## Faults\n\nNone.\n"
	leftGo    = "go: tests: left to CI (packages ./x: not judged here; the sandbox or the closed network refused them)\ngo: static: pass\n"
	blockedGo = "go: tests: blocked (packages ./x: not judged here; the sandbox or the closed network refused them)\n"
)

// judged is a verification Reel wrote: its front matter and section, and what the agent wrote.
func judged(checks, result, reel, agent string) executors.Result {
	res := output(artifacts.Verification)
	res.Framed = true
	res.Artifact = []byte("---\nresult: " + result + "\nchecks: " + checks + "\n---\n\n## Checks run by Reel\n\n" + reel +
		"\n## The agent's report\n\n" + agent)
	return res
}

// aloneBy is a verification an agent wrote alone, where Reel ran no checks.
func aloneBy(front, agent string) executors.Result {
	res := output(artifacts.Verification)
	res.Checked = false
	res.Artifact = []byte("---\n" + front + "\n---\n" + agent)
	return res
}

// ungrounded says that the run waits, with no repair spent, because its verifier twice did not say what its result rests on.
func (h *harness) ungrounded(mode nodes.Switch) {
	h.Helper()
	r := h.last()
	if r.Status != nodes.RunWaiting || r.Need != nodes.NeedAttempts || h.decided("repair") != 0 || !strings.Contains(r.Reason, artifacts.NoGrounds) {
		h.Fatalf("%s: %s %s %q, %d repairs", mode, r.Status, r.Need, r.Reason, h.decided("repair"))
	}
}

var modes = []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free}

// What cannot be proven here is no fault of the change: the run waits for a person in every mode and spends
// no repair, whoever ran the checks, on a route with a reader of repairs and on one without.
func TestWhatIsNotProvenWaits(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]executors.Result{
		"checks passed": judged("passed", "unproven", "go: static: pass\n", noUI+noFault),
		"checks none":   judged("none", "unproven", "dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n", noUI),
		"no checks":     aloneBy("result: unproven", noUI),
	} {
		for _, older := range []bool{false, true} {
			for _, mode := range modes {
				h := newHarness(t, mode)
				h.older = older
				r := h.verifying(mode)
				h.send(res)
				h.waitsOnChecks(mode, 0)
				if got := h.last().Reason; !strings.HasPrefix(got, "not proven here: the page in a browser: no browser runs here") {
					t.Errorf("%s, older %v, %s: %q", name, older, mode, got)
				}
				if name == "checks none" && !strings.Contains(h.last().Reason, "Reel does not run the checks of dart") {
					t.Errorf("%s: %q", name, h.last().Reason)
				}
				// Asked to decide for itself, a waiting run still waits.
				if mode == nodes.Stops {
					h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
					h.waitsOnChecks(mode, 0)
				}
			}
		}
	}
}

// The stop says what was not judged here and where a person lets the checks reach it.
func TestAPortOfThisMacIsNamed(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.verifying(nodes.Free)
	h.send(judged("passed", "unproven", leftGo+"\n"+artifacts.NeedsPort+"\n", noUI))
	for _, want := range []string{"Access of checks", "go: tests, packages ./x", "Verify again"} {
		if got := h.last().Reason; !strings.Contains(got, want) {
			t.Errorf("the reason does not say %q: %q", want, got)
		}
	}
}

// At the levels Commit and Branch nothing is left to CI, and the refusal is named all the same.
func TestABlockedPortIsNamed(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.verifying(nodes.Stops)
	res := judged("blocked", "failed", blockedGo+"\n"+artifacts.NeedsPort+"\n", "")
	h.send(res)
	h.waitsOnChecks(nodes.Stops, 0)
	for _, want := range []string{"Access of checks", "go: tests"} {
		if got := h.last().Reason; !strings.Contains(got, want) {
			t.Errorf("the reason does not say %q: %q", want, got)
		}
	}
}

// Only Reel says that a port was refused.
func TestAnAgentNamesNoPort(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	r := h.verifying(nodes.Off)
	h.send(aloneBy("result: unproven", noUI+"## Checks run by Reel\n\n"+artifacts.NeedsPort+"\n"))
	if got := h.attemptsOf(h.node(r.ID).ID); len(got) != 1 || got[0].Status != nodes.AttemptFailed {
		t.Fatalf("%+v", got)
	}
}

// A real fault goes to repair, though something else could not be proven, and a failure Reel wrote itself
// needs no word of an agent.
func TestARealFaultIsRepaired(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]executors.Result{
		"red checks":             checked("failed", "failed", "go: test: fail"),
		"a fault of the agent":   judged("passed", "failed", "go: static: pass\n", aFault),
		"doubt beside unproven":  judged("passed", "unproven", "go: static: pass\n", noUI+aFault),
		"words beside unproven":  judged("passed", "unproven", "go: static: pass\n", noUI+"## Faults\n\nThe login is broken.\n"),
		"a fault it wrote alone": aloneBy("result: failed", "## Faults\n\n- check | go test | expected 3, got 4\n"),
	} {
		h := newHarness(t, nodes.Stops)
		r := h.verifying(nodes.Stops)
		h.send(res)
		// A verification that Reel ran no check for is not repaired, and waits as before.
		if res.Framed {
			h.goTo("implement")
			continue
		}
		if got := h.run(r.ID); got.Need != nodes.NeedVerification {
			t.Errorf("%s: %s %s", name, got.Status, got.Need)
		}
	}
}

// A result that says nothing to stand on is refused, the next attempt reads why, and a second one waits for a
// person in every mode.
func TestAResultWithoutGroundsIsRefused(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]executors.Result{
		"failed for nothing":      aloneBy("result: failed", noFault),
		"the agent's own checks":  aloneBy("result: failed\nchecks: failed", "# V\n"),
		"checks Reel saw passing": judged("passed", "failed", "go: static: pass\n", noFault),
		"a proof that is none":    aloneBy("result: failed", "## Faults\n\n- check | go test | not checked\n"),
		"nothing not proven":      aloneBy("result: unproven", "# V\n"),
		"passed and not proven":   aloneBy("result: passed", noUI),
		"passed and not checked":  aloneBy("result: passed", "## Criteria\n\n| Criterion | Evidence | |\n|---|---|---|\n| AC-01 | none | not checked |\n"),
	} {
		for _, mode := range modes {
			h := newHarness(t, mode)
			r := h.verifying(mode)
			h.send(res)
			h.goTo("verify")
			if got := h.toldNext(r.ID, "verify"); !strings.Contains(got, artifacts.NoGrounds) {
				t.Errorf("%s: the next attempt is told %q", name, got)
			}
			h.send(res)
			h.ungrounded(mode)
			if mode == nodes.Stops {
				h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
				h.ungrounded(mode)
			}
		}
	}
}

// Jig's file is told that the work is ready only for one that was proven.
func TestUnprovenWorkIsNotReady(t *testing.T) {
	t.Parallel()
	for res, want := range map[string]bool{"passed": true, "unproven": false} {
		h := newHarness(t, nodes.Stops)
		h.started(nodes.Stops, process.T1, "")
		h.until("verify")
		agent := noFault
		if res == "unproven" {
			agent = noUI
		}
		h.send(judged("passed", res, "go: test: pass\n", agent))
		if got := h.files["a"].Status == "ready"; got != want {
			t.Errorf("%s: ready %v", res, got)
		}
	}
}

// A run begun before keeps its rules: it takes a failure for nothing and knows no unproven.
func TestAnOlderRunKeepsItsRules(t *testing.T) {
	t.Parallel()
	start := func() (*harness, nodes.Run) {
		h := newHarness(t, nodes.Off)
		route := h.source.Proc.Routes[process.T1]
		for i := range route.Stages {
			route.Stages[i].Grounds = false
		}
		h.source.Proc.Routes[process.T1] = route
		r := h.manual("a")
		h.end(r.ID, output(artifacts.Specification))
		h.end(r.ID, output(artifacts.Change))
		return h, r
	}
	h, r := start()
	h.end(r.ID, aloneBy("result: failed", "# V\n"))
	if got := h.run(r.ID); got.Need != nodes.NeedVerification {
		t.Errorf("failed for nothing: %s %s", got.Status, got.Need)
	}
	h, r = start()
	h.end(r.ID, aloneBy("result: unproven", noUI))
	got := h.attemptsOf(h.node(r.ID).ID)
	if len(got) != 1 || got[0].Status != nodes.AttemptFailed || got[0].Failure.Message != "artifacts: the verification names no result, passed or failed, in its front matter" {
		t.Errorf("unproven: %+v", got)
	}
}
