package nodes_test

import (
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
		res := wrote1(taskLine + strings.Repeat(" ", i))
		h.send(res)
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

// A loss that an agent names holds the work as one that Reel counts, as Reel counts it.
func TestALossAnAgentNamesHoldsTheWork(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.oneLine(old.ID)
	res := wrote1(bothLine)
	c, _ := artifacts.ParseChange(res.Artifact)
	c.Summary += "\n## Lost\n- a.go | the order of the two\n"
	res.Artifact, _ = artifacts.EncodeChange(c)
	h.send(res)
	h.goTo(process.ReReview)
	if got := h.lossesOf(); len(got) != 1 || got[0].Status != nodes.FindingOpen || !strings.Contains(got[0].Summary, "the order of the two") {
		t.Errorf("%+v", got)
	}
	h.send(clean())
	h.goTo("implement")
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

// What the writer names hides nothing of what Reel counts, and a person's word is on one of them.
func TestANamedLossHidesNoOther(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	next := h.oneLine(old.ID)
	for i := range 3 {
		h.send(adding(wrote1(taskLine+strings.Repeat(" ", i)), namesOne))
		h.goTo(process.ReReview)
		h.send(clean())
		h.onward()
	}
	lost := h.lossesOf()
	if len(lost) != 2 || !strings.Contains(lost[0].Summary, "the order of the two") || !strings.Contains(lost[1].Summary, mainLine) {
		t.Fatalf("%+v", lost)
	}
	h.must(h.engine.Dismiss(h.ctx, next.ID, lost[0].ID, "it is no matter"))
	if got := h.run(next.ID); got.Status != nodes.RunWaiting {
		t.Errorf("%s: the other loss holds nothing", got.Status)
	}
}

// A loss that is named with no change of the tree holds the work, though there is nothing new to read.
func TestALossNamedOnTheSameTreeHoldsTheWork(t *testing.T) {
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
	if got := h.lossesOf(); len(got) != 1 || !got[0].Blocks() || h.stage() == "verify" {
		t.Errorf("at %s: %+v", h.stage(), got)
	}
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
	h.send(wrote1(taskLine + " "))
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

// What the knowledge stage writes nobody reads, so what the resolution wrote stays as it was read: a
// document is put back, and anything else is refused, in a project with no knowledge too.
func TestKnowledgeLeavesTheResolutionAsItWasRead(t *testing.T) {
	t.Parallel()
	const other = ".ai/knowledge/features/b.md"
	named := func(res executors.Result, path string) executors.Result {
		c, err := artifacts.ParseChange(res.Artifact)
		if err != nil {
			panic(err)
		}
		c.Patch += strings.ReplaceAll(lineEdit(mainLine, taskLine), "a.go", path)
		res.Artifact, _ = artifacts.EncodeChange(c)
		return res
	}
	for name, c := range map[string]struct {
		known   bool
		more    string
		writes  string
		refused string
		putBack bool
	}{
		"a document of the resolution is put back": {known: true, more: doc, writes: bothLine, putBack: true},
		"a file of the resolution is refused":      {known: true, writes: taskLine, refused: "a.go: it is part of the resolved conflict"},
		"with no knowledge in the project too":     {writes: taskLine, refused: "a.go: it is part of the resolved conflict"},
		"another document is written":              {known: true, more: other, writes: bothLine},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			k := &keeper{left: knows(map[string]string{doc: sound("") + "Both.\n"}), after: knows(map[string]string{doc: sound("") + "One.\n", other: strings.ReplaceAll(sound(""), "id: a", "id: b")})}
			h.engine.Keeper = k
			if c.known {
				h.source.Knows = knows(map[string]string{doc: sound("") + "Main.\n"})
			}
			h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
			h.started(nodes.Free, process.T1, "", func(p *process.Process) {
				for _, route := range p.Routes {
					for i := range route.Stages {
						route.Stages[i].Knowledge = false
					}
				}
			})
			h.finishes(1)
			old := h.last()
			if old.Status != nodes.RunCompleted {
				t.Fatalf("%s %s at %s: %+v", old.Status, old.Reason, h.stage(), h.attemptsOf(h.node(old.ID).ID))
			}
			conflict := collision()
			conflict.Both = []artifacts.BothChanged{{Path: "a.go", Task: lineEdit(plainLine, taskLine), Main: lineEdit(plainLine, mainLine)}}
			conflict.Joined = []artifacts.JoinedFile{{Path: doc, Mark: "m"}}
			next, err := h.tryResolve(old.ID, conflict)
			h.must(err)
			h.onward()
			h.send(named(wrote1(bothLine), doc))
			h.goTo(process.ReReview)
			h.send(clean())
			h.send(proved())
			h.goTo("consolidate")
			node := h.node(next.ID)
			res := wrote1(c.writes)
			if c.more != doc {
				res = named(res, doc)
			}
			if c.more != "" {
				// Of the document itself the stage writes another line than the resolution did.
				res = named(res, c.more)
			}
			if c.more == doc {
				p, _ := artifacts.ParseChange(res.Artifact)
				p.Patch = strings.Replace(p.Patch, "+"+taskLine+"\n", "+"+plainLine+"\n", 1)
				res.Artifact, _ = artifacts.EncodeChange(p)
			}
			res.Kind = artifacts.Knowledge
			h.send(res)
			if c.refused != "" {
				if tried := h.attemptsOf(node.ID); !strings.Contains(tried[0].Failure.Message, c.refused) {
					t.Errorf("%+v", tried)
				}
				return
			}
			if tried := h.attemptsOf(node.ID); tried[0].Failure.Message != "" {
				t.Fatal(tried[0].Failure.Message)
			}
			h.goTo("ship")
			if got := string(k.edits[doc]); strings.Contains(got, "Both.") != c.putBack {
				t.Errorf("put back: %q", got)
			}
			if said := strings.Join(h.saidOf(next.ID, "knowledge.settled"), ""); strings.Contains(said, doc+": not updated") != c.putBack {
				t.Errorf("%s", said)
			}
		})
	}
}
