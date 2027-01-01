package nodes_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// newBase is the commit the tests continue on, and newTree the hash of the tree made there.
const (
	newBase = "dddddddddddddddddddddddddddddddddddddddd"
	newTree = "0000000000000000000000000000000000000101"
	// thirdBase and thirdTree are those of a second continuation.
	thirdBase = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	thirdTree = "0000000000000000000000000000000000000102"
)

// ofItsBase reads a change as the adapter does: a patch gives its tree on the commit it was made on
// alone.
type ofItsBase struct{ readChanges }

func (r ofItsBase) Reading(ctx context.Context, root, base, tree, patch string) (nodes.Reading, error) {
	on := "abc"
	switch tree {
	case newTree:
		on = newBase
	case thirdTree:
		on = thirdBase
	}
	if base != on {
		return nodes.Reading{}, fmt.Errorf("the patch does not give its tree %s on %s", tree, base)
	}
	return r.readChanges.Reading(ctx, root, base, tree, patch)
}

// redElsewhere is a red verification of what the change does not touch: nothing to repair, so it waits.
func redElsewhere() executors.Result {
	return checked("blocked", "failed", "go: tests (go test): blocked (red without the change too: old TestA: a_test.go:1: no Node)")
}

func ownRed() executors.Result { return checked("failed", "failed", "go: test: fail") }

// byCommit gives each commit its knowledge.
type byCommit struct {
	*processtest.Source
	at map[string]knowledge.Base
}

func (s byCommit) Knowledge(_ context.Context, _, commit string) (knowledge.Base, error) {
	return s.at[commit], nil
}

// rules is the knowledge every project must have, whose rules have the hash.
func rules(object string) knowledge.Base {
	k := knowledge.Base{Docs: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for _, doc := range []string{".ai/knowledge/GLOSSARY.md", ".ai/knowledge/ARCHITECTURE.md", ".ai/knowledge/RULES.md"} {
		k.Docs[doc], k.Tree[doc] = []byte("# Doc\n"), knowledge.File{Object: "1"}
	}
	k.Tree[".ai/knowledge/RULES.md"] = knowledge.File{Object: object}
	return k
}

// rulesAt gives the old base and the new one their rules.
func (h *harness) rulesAt(before, after string) {
	h.engine.Source = byCommit{h.source, map[string]knowledge.Base{"abc": rules(before), newBase: rules(after)}}
	h.engine.Reader = ofItsBase{}
}

// stuck leads a lean T2 run past both readers to a red verification that waits.
func (h *harness) stuck(mode nodes.Switch) nodes.Run {
	h.Helper()
	r := h.reading(mode)
	h.send(clean())
	h.send(clean())
	h.goTo("verify")
	h.send(redElsewhere())
	if got := h.last(); got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification {
		h.Fatalf("%s %s at %s", got.Status, got.Need, h.stage())
	}
	return r
}

// tryContinue presses "Continue on fresh main" on the newest run.
func (h *harness) tryContinue(ctx context.Context) (nodes.Run, error) {
	stop, err := h.engine.MayContinue(ctx, h.last().ID)
	if err != nil {
		return nodes.Run{}, err
	}
	return h.engine.ContinueOnFresh(ctx, stop, newBase, "/work/trees/next", newTree)
}

func (h *harness) continued() nodes.Run {
	h.Helper()
	if h.engine.Reader == nil {
		h.engine.Reader = ofItsBase{}
	}
	r, err := h.tryContinue(h.ctx)
	h.must(err)
	return r
}

// changeAt is the change the node gave.
func (h *harness) changeAt(n nodes.Node) (artifacts.Envelope, artifacts.ChangeContent) {
	h.Helper()
	a, text := h.art(n.Output)
	c, err := artifacts.ParseChange([]byte(text))
	h.must(err)
	return a, c
}

// again is the change of a node as its author would give it back, with the report.
func (h *harness) again(n nodes.Node, summary string) executors.Result {
	h.Helper()
	_, c := h.changeAt(n)
	res := output(artifacts.Change)
	c.Summary = "report\n" + summary
	res.Artifact, _ = artifacts.EncodeChange(c)
	return res
}

// wroteIn is the last node of the run that gave a change.
func (h *harness) wroteIn(run string) (found nodes.Node) {
	h.Helper()
	for _, n := range h.nodesOf(run) {
		if n.Stage == "implement" && n.Output != "" {
			found = n
		}
	}
	return found
}

func TestARunContinuesOnAFreshBase(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		h := newHarness(t, mode)
		old := h.stuck(mode)
		next := h.continued()
		was := h.run(old.ID)
		if was.Status != nodes.RunSuperseded || was.BaseCommit != "abc" {
			t.Fatalf("%s: the old run is %s on %s", mode, was.Status, was.BaseCommit)
		}
		said := h.decisions(old.ID)
		if d := said[len(said)-1]; d.Kind != "fresh_base" || d.By != journal.Person {
			t.Errorf("%s: %+v", mode, d)
		}
		want := nodes.RunRunning
		if mode != nodes.Off {
			want = nodes.RunReady
		}
		if next.Status != want || next.Previous != old.ID || !next.OwnTree || next.InCheckout() || next.BaseCommit != newBase ||
			next.Tree != "/work/trees/next" || next.Mode != was.Mode || next.Branch != was.Branch || next.Brief != was.Brief || next.Reach != was.Reach {
			t.Errorf("%s: %+v", mode, next)
		}
		if got := h.walked(); !slices.Equal(got, []string{"implement", "verify"}) {
			t.Fatalf("%s: %v", mode, got)
		}
		wrote, before := h.wroteIn(next.ID), h.wroteIn(old.ID)
		if wrote.Status != nodes.NodeCompleted || len(h.attemptsOf(wrote.ID)) != 0 {
			t.Errorf("%s: %s, %d attempts", mode, wrote.Status, len(h.attemptsOf(wrote.ID)))
		}
		a, now := h.changeAt(wrote)
		_, then := h.changeAt(before)
		if now.Base != newBase || now.Tree != newTree || now.Patch != then.Patch || now.Summary != then.Summary ||
			a.Producer.Node != wrote.ID || a.Producer.Actor != journal.Reel {
			t.Errorf("%s: %+v by %+v", mode, now, a.Producer)
		}
		if !slices.Equal(wrote.Inputs, before.Inputs) {
			t.Errorf("%s: the node has %v, the one before %v", mode, wrote.Inputs, before.Inputs)
		}
		if got := h.given(artifacts.Change); len(got) != 1 || !strings.Contains(got[0], newTree) {
			t.Errorf("%s: verify is given %v", mode, got)
		}
		h.onward()
		h.done("")
		h.goTo("consolidate")
		h.done("")
		if got := h.last().Status; got != nodes.RunCompleted {
			t.Errorf("%s: %s at %s", mode, got, h.stage())
		}
	}
}

// AC-03, and a repair of the carried change is read again as any other.
func TestARedOfTheChangeIsRepairedAfterAContinuation(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	next := h.continued()
	h.send(ownRed())
	h.goTo("implement")
	if got := h.given(artifacts.Change); len(got) != 1 || !strings.Contains(got[0], newTree) {
		t.Fatalf("the repair is given %v", got)
	}
	h.send(changing(2, ""))
	h.goTo("re-review")
	if got := h.given(artifacts.Change); len(got) != 2 || got[0] == got[1] {
		t.Fatalf("the reader is given %d changes", len(got))
	}
	h.send(clean())
	h.goTo("verify")
	if got := h.walked(); h.last().ID != next.ID || !slices.Equal(got, []string{"implement", "verify", "implement", "re-review", "verify"}) {
		t.Errorf("%v", got)
	}
}

// "Nothing to repair" was said of the old base, and says nothing of a red on the new one.
func TestAnOldNothingToRepairStopsNoRepair(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	h.send(clean())
	h.send(clean())
	h.send(ownRed())
	h.goTo("implement")
	h.send(changing(1, nothing))
	h.goTo("verify")
	h.send(ownRed())
	h.continued()
	h.send(ownRed())
	h.goTo("implement")
}

// What the knowledge sends back and comes back unchanged was read: no reader reads it again.
func TestACarriedChangeThatComesBackAsItWasIsNotReadAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	next := h.continued()
	h.send(redElsewhere())
	h.must(h.engine.Rework(h.ctx, next.ID, ""))
	h.goTo("implement")
	h.send(h.again(h.wroteIn(next.ID), ""))
	h.goTo("verify")
}

// Documents that bind the change are others on the new base: one reader reads it by them.
func TestAChangeReadByOtherDocumentsIsReadOnceMore(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.rulesAt("1", "2")
	h.continued()
	h.goTo("re-review")
	if got := h.given(artifacts.Change); len(got) != 1 {
		t.Fatalf("the reader is given %d changes", len(got))
	}
	h.send(clean())
	h.goTo("verify")
	if got := h.walked(); !slices.Equal(got, []string{"implement", "re-review", "verify"}) {
		t.Errorf("%v", got)
	}
}

func TestARunIsNotContinued(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		at  func(h *harness)
		ctx func(h *harness) context.Context
	}{
		"under a conversation": {at: func(h *harness) {
			h.stuck(nodes.Off)
			h.engine.Talking = func(string) bool { return true }
		}},
		"with a draft that waits": {at: func(h *harness) {
			h.stuck(nodes.Off)
			r := h.last()
			at := h.node(r.ID).ID
			h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
				return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID, Node: at},
					Type: "talk.drafted", Actor: journal.Person, Reason: "talk " + strings.Repeat("0", 64)})
			}))
		}},
		"by an agent": {at: func(h *harness) { h.stuck(nodes.Off) }, ctx: func(h *harness) context.Context {
			return nodes.As(h.ctx, journal.Who{Actor: journal.Agent})
		}},
		"away from a verification": {at: func(h *harness) { h.reading(nodes.Off) }},
		"with no red check of Reel's": {at: func(h *harness) {
			h.reading(nodes.Off)
			h.send(clean())
			h.send(clean())
			failed := output(artifacts.Verification)
			failed.Artifact = []byte("---\nresult: failed\njudged: 1\n---\nred\n" + aFault)
			h.send(failed)
		}},
		"once cancelled": {at: func(h *harness) {
			h.stuck(nodes.Off)
			h.must(h.engine.Cancel(h.ctx, h.last().ID, "no"))
		}},
	} {
		h := newHarness(t, nodes.Off)
		c.at(h)
		h.rulesAt("1", "1")
		ctx := h.ctx
		if c.ctx != nil {
			ctx = c.ctx(h)
		}
		before := fmt.Sprint(h.last(), len(h.nodesOf(h.last().ID)))
		if _, err := h.tryContinue(ctx); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
		if after := fmt.Sprint(h.last(), len(h.nodesOf(h.last().ID))); after != before {
			t.Errorf("%s: the run moved", name)
		}
	}
}

// The stop that was seen is the one that is continued: another answer in between wins.
func TestAContinuationOfAnotherStopIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.rulesAt("1", "1")
	stop, err := h.engine.MayContinue(h.ctx, h.last().ID)
	h.must(err)
	h.must(h.engine.Repeat(h.ctx, h.last().ID))
	h.send(redElsewhere())
	if _, err := h.engine.ContinueOnFresh(h.ctx, stop, newBase, "/work/trees/next", newTree); !refused(err) {
		t.Errorf("%v", err)
	}
}

// A second continuation reads the reviews and the documents of all the runs it continues, the
// documents as they are on the base of the run whose reader had the change.
func TestARunIsContinuedTwice(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.continued()
	h.send(redElsewhere())
	stop, err := h.engine.MayContinue(h.ctx, h.last().ID)
	h.must(err)
	next, err := h.engine.ContinueOnFresh(h.ctx, stop, thirdBase, "/work/trees/third", thirdTree)
	h.must(err)
	if got := h.walked(); h.last().ID != next.ID || !slices.Equal(got, []string{"implement", "verify"}) {
		t.Errorf("%v", got)
	}
}

// Repairs spent before the press do not count after it.
func TestAContinuedRunIsRepairedTwiceAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.reading(nodes.Off)
	h.send(clean())
	h.send(clean())
	for tree := 2; tree <= 3; tree++ {
		h.send(ownRed())
		h.goTo("implement")
		h.send(changing(tree, ""))
		h.send(clean())
		h.goTo("verify")
	}
	h.send(ownRed())
	if got := h.last(); got.Status != nodes.RunWaiting {
		t.Fatalf("%s at %s", got.Status, h.stage())
	}
	h.continued()
	for range 2 {
		h.send(ownRed())
		h.goTo("implement")
		h.send(h.again(h.wroteIn(h.last().ID), ""))
		h.goTo("verify")
	}
}

// A pause asked before the press holds the new run before its verification.
func TestAContinuedRunHoldsThePause(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.must(h.engine.Pause(h.ctx, h.last().ID, "look first"))
	next := h.continued()
	if got := h.run(next.ID); got.Status != nodes.RunWaiting || got.Need == nodes.NeedVerification || h.stage() != "verify" {
		t.Errorf("%s %s at %s", got.Status, got.Need, h.stage())
	}
}

// What the run has said yes to and written goes with it: its later stages read the design.
func TestTheStagesOfAContinuedRunReadItsDocuments(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		class process.Class
		kinds []artifacts.Kind
	}{
		"T3": {process.T3, []artifacts.Kind{artifacts.Design}},
		"T4": {process.T4, []artifacts.Kind{artifacts.Specification, artifacts.Design}},
	} {
		h := newHarness(t, nodes.Off)
		if c.class == process.T3 {
			h.atTheGate(nodes.Off, asked)
		} else {
			h.atThree(nodes.Off)
		}
		h.approve()
		h.goTo("implement")
		h.send(changing(1, ""))
		for h.stage() != "verify" {
			h.send(clean())
		}
		h.send(redElsewhere())
		h.continued()
		h.done("")
		h.goTo("consolidate")
		h.done("")
		if h.last().Status != nodes.RunCompleted {
			t.Fatalf("%s: %s at %s", name, h.last().Status, h.stage())
		}
		// A repair in a continued run is read against the design too.
		h2 := newHarness(t, nodes.Off)
		if c.class == process.T3 {
			h2.atTheGate(nodes.Off, asked)
		} else {
			h2.atThree(nodes.Off)
		}
		h2.approve()
		h2.send(changing(1, ""))
		for h2.stage() != "verify" {
			h2.send(clean())
		}
		h2.send(redElsewhere())
		h2.continued()
		h2.send(ownRed())
		h2.goTo("implement")
		h2.send(changing(2, ""))
		h2.goTo("re-review")
		for _, kind := range c.kinds {
			if got := h2.given(kind); len(got) != 1 {
				t.Errorf("%s: re-review is given %d of %s", name, len(got), kind)
			}
		}
	}
}

// A document only the writing stage reads that is another on the new base sends the change back to its
// author once, as before any continuation; what the other stages were given does not.
func TestADocumentOfTheAuthorAloneThatChangedSendsTheChangeBackOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.rulesAt("1", "1")
	h.continued()
	h.done("")
	h.goTo("implement")
	if got := h.ledgerGiven(); !strings.Contains(got, ".ai/knowledge/RULES.md") {
		t.Errorf("%s", got)
	}
	h.send(h.again(h.wroteIn(h.last().ID), ""))
	h.goTo("verify")
}

// The run that continues another is of its class: a start of the daemon writes none into the task.
func TestAContinuationWritesNoClass(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	h.stuck(nodes.Off)
	h.continued()
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{} }))
	if got := append(h.journaled("task.class_written"), h.journaled("task.class_not_written")...); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// A class the person said no to is not asked about again in the run that continues theirs.
func TestADeclinedClassStaysDeclinedInAContinuedRun(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Off)
	r := h.classed(nodes.Off, process.T2, process.Lean)
	h.done("class: T3")
	h.must(h.engine.ConfirmClass(h.ctx, r.ID, false))
	h.send(changing(1, ""))
	h.send(clean())
	h.send(clean())
	h.goTo("verify")
	h.send(redElsewhere())
	h.continued()
	h.send(ownRed())
	h.goTo("implement")
	h.done("class: T3")
	if got := h.last(); got.Need == nodes.NeedClass {
		t.Errorf("asked again: %s %s", got.Status, got.Need)
	}
}

// What the old tree was not given says nothing of the new one, which is told of by its own word alone.
func TestTheNotesOfAContinuedRunTellOfItsOwnTree(t *testing.T) {
	t.Parallel()
	for name, without := range map[string][]string{"a full tree": nil, "a tree that lacks something else": {"node_modules is not there"}} {
		h := newHarness(t, nodes.Free)
		old := h.stuck(nodes.Free)
		h.must(h.engine.LeftOut(h.ctx, old.ID, []string{"vendor is not there"}))
		next := h.continued()
		if len(without) > 0 {
			h.must(h.engine.LeftOut(h.ctx, next.ID, without))
		}
		got, err := h.engine.Notes(h.ctx, next.ID)
		h.must(err)
		if slices.Contains(got, "vendor is not there") {
			t.Errorf("%s: %q tells of the old tree", name, got)
		}
		for _, line := range without {
			if !slices.Contains(got, line) {
				t.Errorf("%s: %q lacks %q", name, got, line)
			}
		}
	}
}

// One red of others is one failure, however often its run is continued before the mend is there.
func TestAContinuedRunIsOneFailure(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.stuck(nodes.Free)
	if p := h.projectNow(); p.Failures != 1 {
		t.Fatalf("control: %d failures", p.Failures)
	}
	h.continued()
	h.onward()
	h.send(redElsewhere())
	if got := h.last(); got.Status != nodes.RunWaiting || got.Need != nodes.NeedVerification {
		t.Fatalf("%s %s", got.Status, got.Need)
	}
	if p := h.projectNow(); p.Failures != 1 || p.Suspended != "" {
		t.Errorf("%d failures, suspended %q", p.Failures, p.Suspended)
	}
}

// What puts the continuation before a repair is what was seen of the red, and only a stop at one offers it.
func TestWhatOffersAContinuation(t *testing.T) {
	t.Parallel()
	at := func(h *harness) nodes.Fresh {
		h.Helper()
		r := h.last()
		_, content := h.art(h.node(r.ID).Output)
		return nodes.FreshAt(r, []byte(content))
	}
	h := newHarness(t, nodes.Stops)
	h.stuck(nodes.Stops)
	if got := at(h); got != nodes.FreshOld {
		t.Errorf("red without the change too: %q", got)
	}
	h = newHarness(t, nodes.Stops)
	h.verifying(nodes.Stops)
	h.send(ownRed())
	h.goTo("implement")
	h.send(changing(1, nothing))
	h.goTo("verify")
	h.send(ownRed())
	if got := at(h); got != nodes.FreshAuthor {
		t.Errorf("nothing to repair: %q", got)
	}
	waits := nodes.Run{Status: nodes.RunWaiting, Need: nodes.NeedVerification, Reason: "verification"}
	content := ownRed().Artifact
	release, goes := waits, waits
	release.Release, goes.Status = true, nodes.RunRunning
	mixed := append(append([]byte{}, content...), "go: old (go test): blocked (red without the change too: old)\n"...)
	for name, c := range map[string]struct {
		run     nodes.Run
		content []byte
		want    nodes.Fresh
	}{
		"a red of the change":     {waits, content, nodes.FreshOffered},
		"beside one of others":    {waits, mixed, nodes.FreshOffered},
		"a release":               {release, content, ""},
		"a run that goes on":      {goes, content, ""},
		"no check of Reel is red": {waits, checked("passed", "failed", "go: test: pass").Artifact, ""},
		"the verification passed": {waits, checked("passed", "passed", "go: test: pass").Artifact, ""},
	} {
		if got := nodes.FreshAt(c.run, c.content); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A criterion the person accepted stays accepted: the verification on the newer commit is given their word
// and has to say it back.
func TestWhatAPersonAcceptedGoesAlong(t *testing.T) {
	t.Parallel()
	h, r := twoOpen(t, nodes.Off)
	h.accept(r.ID, "AC-01", "")
	h.accept(r.ID, "AC-02", "")
	h.send(redElsewhere())
	next := h.continued()
	if h.stage() != "verify" || len(h.given(artifacts.Answers)) != 2 {
		t.Fatalf("%s is given %v", h.stage(), h.given(artifacts.Answers))
	}
	if told := h.toldNext(next.ID, "verify"); !strings.Contains(told, firstRow) || !strings.Contains(told, secondRow) {
		t.Errorf("told %q", told)
	}
	h.refusedRows(byAgent("passed", secondRow))
	h.send(byAgent("passed", firstRow, secondRow))
	if h.stage() == "verify" {
		t.Errorf("%s %q", h.last().Need, h.last().Reason)
	}
}
