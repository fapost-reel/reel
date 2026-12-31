package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	failedA  = "    FAIL\texample/a\t0.3s"
	failedB  = "    FAIL\texample/b\t0.3s"
	leftOut  = "    [900 bytes left out]"
	testX    = "    --- FAIL: TestX (0.01s)"
	testY    = "    --- FAIL: TestY (0.02s)"
	ownPHP   = "php: tests (phpunit): fail (PHPUnit 11.5.3)"
	ownVue   = "interface: tests (vitest): fail"
	ownPy    = "python: tests (pytest): fail"
	ownTests = "go: tests (go test): fail (go version go1.27.5)"

	// Reel names only some of the packages that it set aside, and all of them print FAIL.
	oldOfMany  = "go: tests (go test): blocked (red without the change too: example/jig TestP: no; example/old TestQ: no; and 2 more)"
	oldCut     = "go: tests (go test): blocked (red without the change too: example/jig TestP: no Node 24.15 or…)"
	ciOfMany   = "go: tests (go test): left to CI (the sandbox refused it, packages example/jig example/old and 2 more)"
	failedOld  = "    FAIL\texample/jig\t0.3s"
	failedSet  = "    FAIL\texample/settings\t0.3s"
	failedMore = "    FAIL\texample/more\t0.3s"

	// ofTheRedBefore ends the reason: the person is told whose red the word was of, and what is not compared.
	ofTheRedBefore = ". The author said it of the red before. Reel compares the checks, and packages and files where it can read their names, but not each test, so this may be another red: see the output."
)

// saidNothing leads a run to the verification after its author said that there is nothing to repair for red.
func (h *harness) saidNothing(mode nodes.Switch, red executors.Result) nodes.Run {
	h.Helper()
	r := h.verifying(mode)
	h.send(red)
	h.goTo("implement")
	h.send(changing(1, nothing))
	h.goTo("verify")
	return r
}

// The word of an author is of the red they saw: another one goes back to be repaired, and nobody is told
// that a repair missed it.
func TestANewRedAfterNothingToRepairIsRepaired(t *testing.T) {
	t.Parallel()
	red := func(lines ...string) executors.Result { return checked("failed", "failed", lines...) }
	for name, c := range map[string]struct{ before, now executors.Result }{
		"another check":                           {red("own: types: fail"), red("own: tests: fail")},
		"one more check":                          {red("own: types: fail"), red("own: types: fail", "own: tests: fail")},
		"another note":                            {red("own: types: fail (no node_modules)"), red("own: types: fail (vue-tsc)")},
		"another number":                          {red("own: verify.sh: fail (exit 1)"), red("own: verify.sh: fail (exit 2)")},
		"another package":                         {red(ownTests, failedA), red(ownTests, failedB)},
		"another package beside many old ones":    {red(ownTests, oldOfMany, failedOld, failedA), red(ownTests, oldOfMany, failedOld, failedB)},
		"another package beside a cut old one":    {red(ownTests, oldCut, failedOld, failedA), red(ownTests, oldCut, failedOld, failedB)},
		"one more package beside many left to CI": {red(ownTests, ciOfMany, failedOld, failedA), red(ownTests, ciOfMany, failedOld, failedA, failedB)},
		"a package set aside before, of many":     {red(ownTests, oldOfMany, failedOld, failedA), red(ownTests, failedOld)},
		"a package left to CI before, of many":    {red(ownTests, ciOfMany, failedOld, failedA), red(ownTests, failedOld)},
		"a package set aside before":              {red(ownTests, oldLine, failedSet, failedA), red(ownTests, failedSet)},
		"another file of vitest":                  {red(ownVue, "     FAIL  js/Board.test.ts > board > says one"), red(ownVue, "     FAIL  js/Run.test.ts > run > says one")},
		"another test of pytest":                  {red(ownPy, "    FAILED tests/test_a.py::test_one - assert 3 == 5"), red(ownPy, "    FAILED tests/test_a.py::test_two - assert 3 == 5")},
		"a name with a colon":                     {red("own: lint:js: fail"), red("own: test:unit: fail (2 of 9)")},
		"nothing to read of it":                   {red("own: types: fail"), red()},
		"cut only now":                            {red(ownTests, failedA), red(ownTests, failedA, leftOut)},
		// What the run of REEL-47 met: the checks passed at last, and the agent found the fault.
		"found by the agent": {red("own: types: fail"), checked("passed", "failed", "own: types: pass")},
	} {
		h := newHarness(t, nodes.Free)
		h.saidNothing(nodes.Free, c.before)
		h.send(c.now)
		if h.stage() != "implement" || h.decided("repair") != 2 || h.reason("run.stuck") != "" {
			t.Errorf("%s: at %s, %d repairs, sign %q", name, h.stage(), h.decided("repair"), h.reason("run.stuck"))
		}
	}
}

// The same red waits for a person, who reads the author's word and what is red now.
func TestTheSameRedAfterNothingToRepairSaysWhatIsRed(t *testing.T) {
	t.Parallel()
	agent := checked("passed", "failed", "own: types: pass")
	for name, c := range map[string]struct {
		before, now executors.Result
		want        string
	}{
		"a check":        {ownRed(), ownRed(), "Red now: go: test: fail"},
		"one is mended":  {checked("failed", "failed", "own: a: fail", "own: b: fail (x)"), checked("failed", "failed", "own: a: pass", "own: b: fail (x)"), "Red now: own: b: fail (x)"},
		"cut both times": {checked("failed", "failed", ownTests, leftOut, "    of a line", failedA), checked("failed", "failed", ownTests, "    [901 bytes left out]", "     a line", failedA), "Red now: " + ownTests},
		"by the agent":   {agent, agent, "Red now: AC-01"},
		// example/more is one of the "2 more": Reel cannot tell it from a fault, and it is there both times.
		"beside one that no line names": {checked("failed", "failed", ownTests, oldOfMany, failedOld, failedMore, failedA), checked("failed", "failed", ownTests, oldOfMany, failedOld, failedMore, failedA), "Red now: " + ownTests},
		"the old ones are mended":       {checked("failed", "failed", ownTests, oldOfMany, failedOld, failedMore, failedA), checked("failed", "failed", ownTests, failedA), "Red now: " + ownTests},
		"beside many old ones":          {checked("failed", "failed", ownTests, oldOfMany, failedOld, failedA), checked("failed", "failed", ownTests, oldOfMany, failedA, failedOld), "Red now: " + ownTests},
		"written anew": {
			checked("failed", "failed", ownVue, "     FAIL  js/Board.test.ts > board > says one", "     FAIL  js/Run.test.ts > run > says one", "       Start at  22:33:55", "       Duration  386ms (transform 32ms, setup 0ms)"),
			checked("failed", "failed", ownVue, "     FAIL  js/Run.test.ts > run > says one", "     FAIL  js/Board.test.ts > board > says one", "       Start at  22:35:01", "       Duration  1.29s (transform 41ms, setup 1ms)"),
			"Red now: " + ownVue},
		// The limit of the comparison, which the end of the reason tells.
		"another test of the same package": {checked("failed", "failed", ownTests, testX, failedA), checked("failed", "failed", ownTests, testY, strings.Replace(failedA, "0.3", "2.25", 1)), "Red now: " + ownTests},
		"another test of PHPUnit":          {checked("failed", "failed", ownPHP, `    1) Tests\Feature\ATest::test_one`), checked("failed", "failed", ownPHP, `    1) Tests\Feature\BTest::test_two`), "Red now: " + ownPHP},
	} {
		h := newHarness(t, nodes.Stops)
		r := h.saidNothing(nodes.Stops, c.before)
		h.send(c.now)
		h.waitsOnChecks(nodes.Stops, 1)
		if got := h.run(r.ID).Reason; !strings.Contains(got, reason) || !strings.HasSuffix(got, c.want+ofTheRedBefore) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// What blocks the checks now is told, not a word about a red that is gone.
func TestWhatIsBlockedAfterNothingToRepairIsTold(t *testing.T) {
	t.Parallel()
	for _, line := range []string{oldLine, "own: tests: blocked (a port it needs is busy)", "own: test:unit: blocked (it could not start, exit 127)"} {
		h := newHarness(t, nodes.Stops)
		r := h.saidNothing(nodes.Stops, ownRed())
		h.send(checked("blocked", "failed", "own: types: pass", line))
		h.waitsOnChecks(nodes.Stops, 1)
		if got := h.run(r.ID).Reason; got != line {
			t.Errorf("%q", got)
		}
	}
}

// An author who says it of every red goes round no longer than any other.
func TestNothingToRepairTwiceEndsAtTheLimit(t *testing.T) {
	t.Parallel()
	for last, want := range map[string]string{"own: b: fail": "Red now: own: b: fail" + ofTheRedBefore, "own: c: fail": ""} {
		h := newHarness(t, nodes.Free)
		r := h.saidNothing(nodes.Free, checked("failed", "failed", "own: a: fail"))
		h.send(checked("failed", "failed", "own: b: fail"))
		h.goTo("implement")
		h.send(changing(1, nothing))
		h.goTo("verify")
		h.send(checked("failed", "failed", last))
		h.waitsOnChecks(nodes.Free, 2)
		got := h.run(r.ID).Reason
		if !strings.HasSuffix(got, want) || (want == "") == strings.Contains(got, reason) {
			t.Errorf("%s: %q", last, got)
		}
	}
}
