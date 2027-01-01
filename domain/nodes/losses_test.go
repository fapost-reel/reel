package nodes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	plainLine = "// Level is one answer."
	taskLine  = plainLine + " It is kept as text."
	mainLine  = plainLine + " The empty one is no level."
	bothLine  = taskLine + " The empty one is no level."
	otherLine = "// Level is one answer, kept as text, and an empty one is no level."
)

func lineEdit(from, to string) string {
	return "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-" + from + "\n+" + to + "\n"
}

// oneLine is the conflict of two edits of one line, and wrote a resolution of it.
func (h *harness) oneLine(run string) nodes.Run {
	h.Helper()
	c := collision()
	c.Both = []artifacts.BothChanged{{Path: "a.go", Task: lineEdit(plainLine, taskLine), Main: lineEdit(plainLine, mainLine)}}
	next, err := h.tryResolve(run, c)
	h.must(err)
	h.onward()
	return next
}

func wrote1(line string) executors.Result {
	res := resolution(len(line))
	c, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		panic(err)
	}
	c.Patch = lineEdit(mainLine, line)
	res.Artifact, _ = artifacts.EncodeChange(c)
	return res
}

// beside is a resolution that also adds a file, so that it is another change than the one before.
func beside(res executors.Result, i int) executors.Result {
	c, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		panic(err)
	}
	c.Tree = fmt.Sprintf("%040d", 9000+i)
	c.Patch += fmt.Sprintf("diff --git a/new.go b/new.go\nnew file mode 100644\n--- /dev/null\n+++ b/new.go\n@@ -0,0 +1 @@\n+try %d\n", i)
	res.Artifact, _ = artifacts.EncodeChange(c)
	return res
}

func (h *harness) lossesOf() (out []nodes.Finding) {
	h.Helper()
	for _, f := range h.findings() {
		if f.FoundBy == "count" {
			out = append(out, f)
		}
	}
	return out
}

func judging(id, verdict string) executors.Result {
	return reviewed(nil, id+" | "+verdict+" | its words")
}

// AC-04: a right resolution goes its way, and whoever checks it is told of the conflict.
func TestAResolutionThatKeepsBothEditsGoesOn(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	h.send(clean())
	h.goTo("verify")
	if got := h.given(artifacts.Conflict); len(got) != 1 {
		t.Errorf("verify is given %d conflicts", len(got))
	}
	h.send(proved())
	h.goTo("consolidate")
	if got := h.lossesOf(); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// AC-01 and AC-03: the repair of a red verification that drops the edit of main is not sent, whatever
// its reader says; the repair after it brings the edit back.
func TestARepairThatDropsAnEditIsRepaired(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	h.send(clean())
	h.goTo("verify")
	h.send(ownRed())
	h.goTo("implement")
	h.send(wrote1(taskLine))
	h.goTo(process.ReReview)
	lost := h.lossesOf()
	if len(lost) != 1 || lost[0].Status != nodes.FindingOpen || lost[0].Severity != "P1" || !strings.Contains(lost[0].Summary, mainLine) {
		t.Fatalf("%+v", lost)
	}
	h.send(clean())
	h.goTo("implement")
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	h.send(judging(lost[0].ID, "repaired"))
	h.goTo("verify")
	if got := h.lossesOf(); len(got) != 1 || got[0].Status != nodes.FindingClosed {
		t.Errorf("%+v", got)
	}
}

// AC-02: with the repairs used up the run waits with the lost line named, and nothing is sent.
func TestALostEditIsNotSent(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	next := h.oneLine(old.ID)
	for i := range 3 {
		h.send(beside(wrote1(taskLine), i))
		h.goTo(process.ReReview)
		h.send(clean())
		h.onward()
	}
	got := h.run(next.ID)
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedReview {
		t.Fatalf("%s %s: %v", got.Status, got.Need, h.walked())
	}
	lost := h.lossesOf()
	if len(lost) != 1 || !lost[0].Blocks() || !strings.Contains(lost[0].Summary, mainLine) {
		t.Errorf("%+v", lost)
	}
	if said := h.said("conflict.edit_lost"); len(said) != 3 || !strings.Contains(said[0].Reason, mainLine) {
		t.Errorf("%+v", said)
	}
	// A person may say that it is none, and the run goes on.
	h.must(h.engine.Dismiss(h.ctx, next.ID, lost[0].ID, "the sentence is not true any more"))
	h.goTo("verify")
}

// An edit that may stand in other words is the reader's to judge: without a word the report is refused.
func TestAnEditInDoubtWaitsForAVerdict(t *testing.T) {
	t.Parallel()
	for verdict, goes := range map[string]string{"repaired": "verify", "not repaired": "implement"} {
		h, old := waitingMerge(t, nodes.Free, process.T1)
		next := h.oneLine(old.ID)
		h.send(wrote1(otherLine))
		h.goTo(process.ReReview)
		lost := h.lossesOf()
		if len(lost) != 1 || lost[0].Status != nodes.FindingFixed {
			t.Fatalf("%+v", lost)
		}
		node := h.node(next.ID)
		h.send(clean())
		if tried := h.attemptsOf(node.ID); !strings.Contains(tried[0].Failure.Message, "no verdict on "+lost[0].ID) {
			t.Errorf("%+v", tried)
		}
		h.onward()
		h.send(judging(lost[0].ID, verdict))
		h.goTo(goes)
	}
}

// A loss the writer names holds the work until another agent has judged it in words: what the writer
// takes for lost may be no edit at all, such as words the task only quotes.
func TestALossTheWriterNamesIsJudged(t *testing.T) {
	t.Parallel()
	for verdict, goes := range map[string]string{"repaired": "verify", "not repaired": "implement"} {
		h, old := waitingMerge(t, nodes.Free, process.T1)
		next := h.oneLine(old.ID)
		h.send(adding(wrote1(bothLine), namesOne))
		h.goTo(process.ReReview)
		got := h.lossesOf()
		if len(got) != 1 || got[0].Status != nodes.FindingFixed || !got[0].Blocks() || !strings.Contains(got[0].Summary, "the order of the two") {
			t.Fatalf("%+v", got)
		}
		node := h.node(next.ID)
		h.send(clean())
		if tried := h.attemptsOf(node.ID); !strings.Contains(tried[0].Failure.Message, "no verdict on "+got[0].ID) {
			t.Errorf("%+v", tried)
		}
		h.onward()
		h.send(judging(got[0].ID, verdict))
		h.goTo(goes)
		// The journal holds what the writer named and what the reader said of it.
		if named, said := h.said("conflict.edit_lost"), h.said("conflict.judged"); len(named) != 1 || !strings.Contains(named[0].Reason, "the order of the two") ||
			len(said) != 1 || !strings.Contains(said[0].Reason, got[0].ID+": repaired: "+map[string]string{"repaired": "true", "not repaired": "false"}[verdict]) || !strings.Contains(said[0].Reason, "its words") {
			t.Errorf("%+v, %+v", named, said)
		}
	}
}

// AC-05: somebody else's commit in the branch is the reason the run waits with.
func TestACommitOfSomebodyElseIsTheReason(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	next := h.oneLine(old.ID)
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	h.send(clean())
	h.send(proved())
	h.done("")
	h.goTo("ship")
	for range 5 {
		if h.run(next.ID).Status != nodes.RunRunning {
			break
		}
		h.send(executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: executors.Validation,
			Message: "ship: " + artifacts.ForeignCommit + ", abc123: nothing is sent now"}})
		h.onward()
	}
	got := h.run(next.ID)
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedAttempts || !strings.HasPrefix(got.Reason, nodes.ForeignStop+": abc123 is in the branch of pull request 1,") {
		t.Errorf("%s %s %q", got.Status, got.Need, got.Reason)
	}
}

// adding is the same result with more in its report.
func adding(res executors.Result, more string) executors.Result {
	c, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		panic(err)
	}
	c.Summary += more
	res.Artifact, _ = artifacts.EncodeChange(c)
	return res
}

const namesOne = "\n## Lost\n- a.go | the order of the two\n"

// What the writer names hides nothing of what Reel counts: a reader's word on the one is none on the other.
func TestANamedLossHidesNoOther(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(adding(wrote1(taskLine), namesOne))
	h.goTo(process.ReReview)
	lost := h.lossesOf()
	if len(lost) != 2 || !strings.Contains(lost[0].Summary, "the order of the two") || !strings.Contains(lost[1].Summary, mainLine) {
		t.Fatalf("%+v", lost)
	}
	h.send(reviewed(nil, lost[0].ID+" | repaired | its words"))
	h.goTo("implement")
	if lost = h.lossesOf(); lost[0].Status != nodes.FindingClosed || lost[1].Status != nodes.FindingOpen {
		t.Errorf("%+v", lost)
	}
}

// A loss that is named with no change of the tree is judged all the same, and then the run goes on.
func TestALossNamedOnTheSameTreeIsJudged(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	h.send(clean())
	h.goTo("verify")
	h.send(ownRed())
	h.goTo("implement")
	h.send(adding(wrote1(bothLine), namesOne))
	h.goTo(process.ReReview)
	h.send(judging(h.lossesOf()[0].ID, "repaired"))
	h.goTo("verify")
}

// A reader's own finding at the same file stays the reader's.
func TestAReadersFindingIsNotTakenOver(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(wrote1(taskLine))
	h.goTo(process.ReReview)
	h.send(reviewed([]string{"P0 | a.go | it divides by zero"}))
	h.goTo("implement")
	h.send(beside(wrote1(taskLine), 1))
	h.goTo(process.ReReview)
	found := slices.DeleteFunc(h.findings(), func(f nodes.Finding) bool { return f.FoundBy == "count" })
	if len(found) != 1 || found[0].Severity != "P0" || found[0].Summary != "it divides by zero" || len(h.lossesOf()) != 1 {
		t.Errorf("%+v", h.findings())
	}
}

// What a person said of a file nobody can count holds for the file as it was then.
func TestAWordOnAnUncountedFileHoldsForItAsItWas(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	c := collision()
	c.Both = nil
	next, err := h.tryResolve(old.ID, c)
	h.must(err)
	h.onward()
	asked := func() nodes.Finding {
		t.Helper()
		got := h.lossesOf()
		if len(got) == 0 || !got[len(got)-1].Blocks() {
			t.Fatalf("at %s: %+v", h.stage(), got)
		}
		return got[len(got)-1]
	}
	for i := range 3 {
		h.send(resolution(2 + i))
		h.goTo(process.ReReview)
		h.send(judging(asked().ID, "not repaired"))
		h.onward()
	}
	h.must(h.engine.Dismiss(h.ctx, next.ID, asked().ID, "both stand"))
	h.onward()
	h.goTo("verify")
	h.send(ownRed())
	h.must(h.engine.Rework(h.ctx, next.ID, nodes.FailedCheck))
	h.onward()
	h.send(resolution(9))
	h.goTo(process.ReReview)
	asked()
}

// What the reader asks holds nothing and is not lost: it stands among the findings and in the journal.
func TestAQuestionOfTheReaderIsKept(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	h.send(wrote1(bothLine))
	h.goTo(process.ReReview)
	asking := clean()
	asking.Artifact = append(asking.Artifact, "\n## Question for the person\nWhich wording is meant?\n"...)
	h.send(asking)
	h.goTo("verify")
	found := h.findings()
	if len(found) != 1 || found[0].Severity != "P2" || !strings.Contains(found[0].Summary, "Which wording is meant?") {
		t.Errorf("%+v", found)
	}
	if said := h.said("conflict.asked"); len(said) != 1 || !strings.Contains(said[0].Reason, "Which wording is meant?") {
		t.Errorf("%+v", said)
	}
}

// The knowledge of a resolution is the change as it was read. Where it does not hold, its writer mends
// it and it is read again; what a script refuses goes back to the writer at once.
func TestTheKnowledgeOfAResolutionIsWhatWasRead(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		left    string
		refused bool
	}{
		"it holds": {left: sound("")}, "a link leads nowhere": {left: sound("") + "[b](b.md)\n"}, "a script refuses": {left: sound(""), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			whole := knows(map[string]string{doc: sound("")})
			k := &keeper{left: whole, after: whole}
			h.engine.Keeper, h.source.Knows = k, knows(nil)
			h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
			h.started(nodes.Free, process.T1, "", func(p *process.Process) {
				for _, route := range p.Routes {
					for i := range route.Stages {
						route.Stages[i].Knowledge = false
					}
				}
			})
			h.finishes(1)
			next := h.oneLine(h.last().ID)
			h.send(wrote1(bothLine))
			h.goTo(process.ReReview)
			h.send(clean())
			h.send(proved())
			h.goTo("consolidate")
			k.after = knows(map[string]string{doc: c.left})
			given, err := h.engine.KnowledgeOfResolution(h.ctx, h.run(next.ID))
			h.must(err)
			made, err := artifacts.ParseChange(given)
			h.must(err)
			if want, _ := artifacts.ParseChange(wrote1(bothLine).Artifact); made.Patch != want.Patch || made.Tree != want.Tree || !strings.Contains(made.Summary, "nothing was written here") {
				t.Errorf("%+v", made)
			}
			if c.refused {
				h.send(refusal("failed", "hooks.consolidate: scripts/index.sh: fail (exited 1)"))
				h.goTo("implement")
				return
			}
			h.send(executors.Result{Status: executors.Completed, Kind: artifacts.Knowledge, Artifact: given})
			if said := h.saidOf(next.ID, "knowledge.settled"); len(said) != 1 || !strings.Contains(said[0], "the knowledge was not changed") || len(k.edits) != 0 {
				t.Errorf("%q, edits %v", said, k.edits)
			}
			if name == "it holds" {
				h.goTo("ship")
				return
			}
			h.goTo("implement")
			found := h.findings()
			if len(found) != 1 || found[0].Severity != "P1" || !strings.Contains(found[0].Summary, "b.md") {
				t.Fatalf("%+v", found)
			}
			h.send(beside(wrote1(bothLine), 1))
			h.goTo(process.ReReview)
			h.send(judging(found[0].ID, "repaired"))
			h.goTo("verify")
		})
	}
}
