package nodes_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	aFault    = "## Judged\n\n" + faultRow + "\n"
	proofRow  = "- proven | AC-01 | the test of the list passes"
	faultRow  = "- broken | AC-01 | the page shows nothing for an empty list"
	noUIRow   = "- unproven | the page in a browser | no browser runs here"
	ciRow     = "- ci | AC-02 | go: tests, packages ./x | checks"
	agreedRow = "- accepted | AC-03 | I looked at it myself"
	leftGo    = "go: tests: left to CI (packages ./x: not judged here; the sandbox or the closed network refused them)\ngo: static: pass\n"
	seenGo    = leftGo + "\ncheck seen in CI: checks\n"
	blockedGo = "go: tests: blocked (packages ./x: not judged here; the sandbox or the closed network refused them)\n"
)

// judged is a verification Reel wrote: its front matter and section, and the rows the agent wrote.
func judged(checks, result, reel string, rows ...string) executors.Result {
	res := output(artifacts.Verification)
	res.Framed = true
	res.Artifact = []byte(fmt.Sprintf("---\nresult: %s\nchecks: %s\njudged: %d\n---\n\n## Checks run by Reel\n\n%s\n## The agent's report\n\n## Judged\n\n%s\n",
		result, checks, len(rows), reel, strings.Join(rows, "\n")))
	return res
}

// aloneBy is a verification an agent wrote alone, where Reel ran no checks.
func aloneBy(front, agent string) executors.Result {
	res := output(artifacts.Verification)
	res.Checked = false
	res.Artifact = []byte("---\n" + front + "\n---\n" + agent)
	return res
}

// byAgent is a verification an agent wrote alone with these rows.
func byAgent(result string, rows ...string) executors.Result {
	return aloneBy(fmt.Sprintf("result: %s\njudged: %d", result, len(rows)), "## Judged\n\n"+strings.Join(rows, "\n")+"\n")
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
// no repair, whoever ran the checks, on a route with a reader of repairs and on one without. A row that only CI
// proves waits with it.
func TestWhatIsNotProvenWaits(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]executors.Result{
		"checks passed": judged("passed", "unproven", "go: static: pass\n", proofRow, noUIRow),
		"checks none":   judged("none", "unproven", "dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n", noUIRow),
		"beside ci":     judged("none", "unproven", seenGo, ciRow, noUIRow),
		"no checks":     byAgent("unproven", noUIRow),
	} {
		for _, older := range []bool{false, true} {
			for _, mode := range modes {
				h := newHarness(t, mode)
				h.older = older
				r := h.verifying(mode)
				h.send(res)
				// Without stops a row Reel's records do not bear out is sent back once.
				if mode == nodes.Free {
					h.send(res)
				}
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
	res := judged("passed", "unproven", leftGo+"\n"+artifacts.NeedsPort+"\n", noUIRow)
	h.send(res)
	h.send(res)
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
	res := judged("blocked", "failed", blockedGo+"\n"+artifacts.NeedsPort+"\n")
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
	res := byAgent("unproven", noUIRow)
	res.Artifact = append(res.Artifact, "\n## Checks run by Reel\n\n"+artifacts.NeedsPort+"\n"...)
	h.send(res)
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
		"a fault of the agent":   judged("passed", "failed", "go: static: pass\n", faultRow),
		"a fault beside others":  judged("passed", "failed", seenGo, ciRow, noUIRow, faultRow),
		"a fault it wrote alone": byAgent("failed", faultRow),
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
// person in every mode. So is a person's word that nobody gave, and a row for CI with a check Reel did not
// leave or a name it did not see.
func TestAResultWithoutGroundsIsRefused(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]executors.Result{
		"failed for nothing":     byAgent("failed", proofRow),
		"the agent's own checks": aloneBy("result: failed\nchecks: failed", "# V\n"),
		"no rows":                aloneBy("result: passed", "# V\n"),
		"passed and not proven":  byAgent("passed", noUIRow),
		"accepted by nobody":     byAgent("passed", agreedRow),
		"a check not left":       judged("passed", "unproven", seenGo, "- ci | AC-02 | go: vet | checks"),
		"a name not seen":        judged("passed", "unproven", seenGo, "- ci | AC-02 | go: tests, packages ./x | lint"),
		"nobody left it to CI":   byAgent("unproven", ciRow),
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

// A person's word said in a conversation about the step lets a row say accepted.
func TestAWordOfThePersonIsAccepted(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	talk := talking(h)
	r := h.verifying(nodes.Off)
	h.send(byAgent("unproven", noUIRow))
	h.waitsOnChecks(nodes.Off, 0)
	talk.confirm(r.ID, "verify", "The page needs no look.")
	h.goTo("verify")
	h.send(byAgent("passed", agreedRow))
	if got := h.run(r.ID); got.Need != nodes.NeedNothing || h.stage() == "verify" {
		t.Errorf("%s %s %q at %s", got.Status, got.Need, got.Reason, h.stage())
	}
}

// Where nothing but checks of the pull request is open the work goes on as passed work does.
func TestOnlyCIGoesOn(t *testing.T) {
	t.Parallel()
	for _, mode := range modes {
		h := newHarness(t, mode)
		h.started(mode, process.T1, "")
		h.until("verify")
		h.send(judged("none", "unproven", seenGo, proofRow, ciRow))
		if got := h.stage(); got == "verify" || h.decided("repair") != 0 || h.projectNow().Failures != 0 {
			t.Errorf("%s: at %s, %s %q", mode, got, h.last().Need, h.last().Reason)
		}
		if mode != nodes.Off && h.files["a"].Status != "ready" {
			t.Errorf("%s: %s", mode, h.files["a"].Status)
		}
	}
}

// Work with a row for CI passes the same last gates as passed work: knowledge that no stage was given holds it.
func TestOnlyCIPassesTheSameGates(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.source.Knows = commit(map[string]string{goDoc: document("")})
	h.toVerify(nodes.Stops)
	h.fed(judged("none", "unproven", seenGo, ciRow), goDoc)
	h.goTo("implement")
	if h.decided("repair") != 1 {
		t.Errorf("%d repairs", h.decided("repair"))
	}
}

// Jig's file is told that the work is ready only for one that was proven.
func TestUnprovenWorkIsNotReady(t *testing.T) {
	t.Parallel()
	for res, want := range map[string]bool{"passed": true, "unproven": false} {
		h := newHarness(t, nodes.Stops)
		h.started(nodes.Stops, process.T1, "")
		h.until("verify")
		row := proofRow
		if res == "unproven" {
			row = noUIRow
		}
		h.send(judged("passed", res, "go: test: pass\n", row))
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
	h.end(r.ID, aloneBy("result: unproven", "# V\n"))
	got := h.attemptsOf(h.node(r.ID).ID)
	if len(got) != 1 || got[0].Status != nodes.AttemptFailed || got[0].Failure.Message != "artifacts: the verification names no result, passed or failed, in its front matter" {
		t.Errorf("unproven: %+v", got)
	}
}

// loweredAtShip leads a run with a row for CI to ship, lowers the level and has ship claimed.
func loweredAtShip(t *testing.T, mode nodes.Switch, level reach.Level) (*harness, nodes.Run) {
	h := newHarness(t, mode)
	h.shipping()
	r := h.started(mode, process.T1, "")
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	h.until("verify")
	h.send(judged("none", "unproven", seenGo, ciRow))
	h.until(process.Ship)
	h.must(h.engine.SetReach(h.ctx, h.project, level))
	node := h.node(r.ID)
	_, _, held, err := h.engine.ClaimShip(h.ctx, node.ID, nodes.Previewed{})
	h.must(err)
	got := h.last()
	if !held || got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification || len(h.attemptsOf(node.ID)) != 0 || h.projectNow().Failures != 0 {
		t.Fatalf("%s %s: %v %s %s %q", mode, level, held, got.Status, got.Need, got.Reason)
	}
	return h, got
}

// A level lowered below the pull request after the verification sends nothing that waits for its check: no yes
// is asked and no attempt spent, the run waits at its verification in every mode, and raising the level wakes
// nothing. Verify again makes a new node of the verification, and the run goes on to be sent.
func TestALoweredLevelHoldsWhatOnlyCIProves(t *testing.T) {
	t.Parallel()
	for _, mode := range modes {
		for _, level := range []reach.Level{reach.Commit, reach.Branch} {
			h, r := loweredAtShip(t, mode, level)
			for _, want := range []string{"AC-02", "checks", string(level)} {
				if !strings.Contains(r.Reason, want) {
					t.Errorf("no %q in %q", want, r.Reason)
				}
			}
			if err := h.engine.Send(h.ctx, r.ID, artifacts.Digest([]byte("x")), false); !refused(err) {
				t.Errorf("sent: %v", err)
			}
			if mode == nodes.Stops {
				h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
			}
			h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
			if got := h.last(); got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification {
				t.Fatalf("%s %s: woken: %s %s", mode, level, got.Status, got.Need)
			}
			h.must(h.engine.Repeat(h.ctx, r.ID))
			if got := h.stage(); got != "verify" {
				t.Fatalf("%s %s: at %s", mode, level, got)
			}
			if mode != nodes.Off {
				_, _, err := h.engine.Activate(h.ctx, h.project)
				h.must(err)
			}
			h.send(judged("none", "unproven", seenGo, ciRow))
			h.until(process.Ship)
			_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
			h.must(err)
			if held && h.last().Need == nodes.NeedVerification {
				t.Errorf("%s %s: held again: %q", mode, level, h.last().Reason)
			}
		}
	}
}

// Rework and a conversation about the verification work at that stop as at the verification.
func TestALoweredLevelIsReworkedAndTalkedAbout(t *testing.T) {
	t.Parallel()
	h, r := loweredAtShip(t, nodes.Off, reach.Commit)
	h.must(h.engine.Rework(h.ctx, r.ID, ""))
	h.goTo("implement")

	h, r = loweredAtShip(t, nodes.Off, reach.Commit)
	talk := talking(h)
	talk.confirm(r.ID, "verify", "The criterion is not needed.")
	h.goTo("verify")
	h.send(byAgent("passed", agreedRow))
	if got := h.run(r.ID); got.Need != nodes.NeedNothing {
		t.Errorf("%s %s %q", got.Status, got.Need, got.Reason)
	}
}

// Work with a check left to CI and no criterion resting on it asks for a yes at the lower level, as before.
func TestALoweredLevelWithoutSuchACriterionAsks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Stops)
	h.shipping()
	r := h.started(nodes.Stops, process.T1, "")
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	h.until("verify")
	h.send(judged("none", "passed", seenGo, proofRow))
	for h.stage() != process.Ship {
		stage, _ := h.last().Route.Stage(h.stage())
		h.send(output(stage.Output))
	}
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Commit))
	_, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.must(err)
	if got := h.last(); !held || got.Need != nodes.NeedSend {
		t.Errorf("%v %s %s", held, got.Status, got.Need)
	}
}

// The row a verifying agent added of its own in the trial of 2026-12-28.
const fullSetRow = "- unproven | the full set of checks and `make mac` | left to CI"

// A row open about what no document named is refused, and the next attempt is told the names. Without it
// the run goes on by itself, the full set left under Not checked.
func TestTheFullSetLeftToCIDoesNotStopARun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	r := h.verifying(nodes.Free)
	h.send(judged("passed", "unproven", leftGo, proofRow, fullSetRow))
	h.goTo("verify")
	for _, want := range []string{artifacts.NoGrounds, "## Not checked", `"AC-01: the list"`} {
		if got := h.toldNext(r.ID, "verify"); !strings.Contains(got, want) {
			t.Errorf("the next attempt is not told %q: %q", want, got)
		}
	}
	h.send(judged("passed", "passed", leftGo, proofRow+"\n\n## Not checked\n\nThe full set is left to CI."))
	if got := h.stage(); got == "verify" || h.last().Status != nodes.RunRunning && h.last().Status != nodes.RunReady {
		t.Errorf("at %s, %s %q", got, h.last().Status, h.last().Reason)
	}
}

// A run begun before holds no row to a name.
func TestARunBegunBeforeNamesTakesAnyRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.source.Proc = processtest.Gated()
	for i := range h.source.Proc.Routes[process.T1].Stages {
		h.source.Proc.Routes[process.T1].Stages[i].Named = false
	}
	r := h.manual("a")
	h.end(r.ID, output(artifacts.Specification))
	h.end(r.ID, changing(1, ""))
	h.send(byAgent("unproven", fullSetRow))
	h.waitsOnChecks(nodes.Off, 0)
}
