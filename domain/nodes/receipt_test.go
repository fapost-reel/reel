package nodes_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// mirror are the tasks of the harness with a ledger and a receipt.
type mirror struct {
	tasks
	files *nodestest.Tasks
	// dies says that the daemon ends where a file would be written.
	dies *bool
	// signed are the receipts that were handed to be written.
	signed *[]jigformat.Receipt
}

func (f mirror) Create(root string, n nodes.NewTask) error {
	return errors.Join(f.tasks.Create(root, n), f.files.Create(root, n))
}

func (f mirror) WriteReview(root, id string, findings []jigformat.LedgerFinding, receipt *jigformat.Receipt) ([]string, error) {
	if *f.dies {
		panic("the daemon dies")
	}
	if receipt != nil {
		*f.signed = append(*f.signed, *receipt)
	}
	return f.files.WriteReview(root, id, findings, receipt)
}

func (f mirror) LastFinding(root, id string) (int, error) { return f.files.LastFinding(root, id) }

func (f mirror) Ledgers(root string) (map[string][]jigformat.LedgerRow, error) {
	return f.files.Ledgers(root)
}

// Close asks the folder, where the receipt is.
func (f mirror) Close(root, id string) error {
	if err := f.files.Close(root, id); err != nil {
		return err
	}
	held := f.tasks[id]
	held.Status = "consolidated"
	f.tasks[id] = held
	return nil
}

// readChanges reads a change as the fixtures write it: its tree is the number of the change.
type readChanges struct{}

func (readChanges) Reading(ctx context.Context, _, _, tree, _ string) (nodes.Reading, error) {
	// Other runs wait for their files meanwhile.
	if end, bounded := ctx.Deadline(); !bounded || time.Until(end) > time.Minute {
		return nodes.Reading{}, errors.New("the reading is not bounded by a minute")
	}
	return nodes.Reading{Tree: tree, Diff: "diff-" + strings.TrimLeft(tree, "0"), Files: []string{"a.go"}}, nil
}

func mirrored(t *testing.T, mode nodes.Switch) (*harness, mirror) {
	h := newHarness(t, mode)
	f := mirror{h.files, &nodestest.Tasks{}, new(bool), new([]jigformat.Receipt)}
	h.engine.Tasks, h.engine.Reader = f, readChanges{}
	return h, f
}

func (f mirror) ledger() string  { ledger, _ := f.files.Files("a"); return string(ledger) }
func (f mirror) receipt() string { _, receipt := f.files.Files("a"); return string(receipt) }

// receiptOf says that the receipt read the change of the number, with the ledger there is.
func (h *harness) receiptOf(f mirror, tree int) {
	h.Helper()
	ledger, receipt := f.files.Files("a")
	findings := "-"
	if ledger != nil {
		findings = jigformat.BlobHash(strings.Repeat("0", 40), ledger)
	}
	for _, want := range []string{"diff: diff-" + string(rune('0'+tree)), "findings: " + findings, "review_session: -", "signed_at: 2026-12-22T12:00:00Z"} {
		if !strings.Contains(string(receipt), want+"\n") {
			h.Fatalf("the receipt lacks %q:\n%s\nledger:\n%s", want, receipt, ledger)
		}
	}
}

func (h *harness) unsigned(f mirror) {
	h.Helper()
	if got := f.receipt(); got != "" {
		h.Fatalf("signed at %s:\n%s", h.stage(), got)
	}
}

func (h *harness) journaled(kind string) (out []journal.Event) {
	h.Helper()
	for _, e := range h.events() {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

// The receipt is signed once the last reader of the round is done, not before.
func TestTheReceiptIsSignedAfterTheLastReader(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.reading(nodes.Stops)
	h.send(clean())
	h.goTo("review-standards")
	h.unsigned(f)
	h.send(clean())
	h.goTo("verify")
	h.receiptOf(f, 1)
	if got := f.receipt(); !strings.Contains(got, "stage: review\nstages: review\n") || f.ledger() != "" {
		t.Errorf("%s%q", got, f.ledger())
	}
	written := h.journaled("task.review_written")
	if len(written) != 1 || !strings.Contains(written[0].Reason, "receipt of ") {
		t.Fatalf("%+v", written)
	}
	// A stage that moves nothing of it writes nothing again.
	h.done("")
	h.goTo("consolidate")
	if got := h.journaled("task.review_written"); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

// Nothing is signed while a P0 or a P1 stands, and a repaired change only after it was read.
func TestNoReceiptBeforeTheRepairWasRead(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.repairing(nodes.Stops, p1)
	h.unsigned(f)
	if !strings.Contains(f.ledger(), "F1\tP1\topen\ta.go:1\tone\t") {
		t.Fatalf("%q", f.ledger())
	}
	h.send(changing(2, ""))
	h.goTo("re-review")
	h.unsigned(f)
	h.send(reviewed(nil, "F1 | repaired | the test is green"))
	h.goTo("verify")
	h.receiptOf(f, 2)
	if !strings.Contains(f.ledger(), "F1\tP1\tclosed\t") {
		t.Errorf("%q", f.ledger())
	}
	// A change written after the reading keeps the receipt of the one that was read.
	failed := output(artifacts.Verification)
	failed.Artifact = []byte("---\nresult: failed\njudged: 1\n---\nred\n" + aFault)
	h.send(failed)
	h.must(h.engine.Rework(h.ctx, h.last().ID, ""))
	_, _, err := h.engine.Activate(h.ctx, h.project)
	h.must(err)
	h.send(changing(3, ""))
	h.goTo("re-review")
	h.receiptOf(f, 2)
	h.send(clean())
	h.receiptOf(f, 3)
}

// A route without a reader of the change gets a ledger at most, and a run begun before the ledger
// gets no file.
func TestARouteWithoutReadersGetsNoReceipt(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	h.classed(nodes.Off, process.T1, process.Lean)
	h.done("")
	h.send(changing(1, "## Noticed\n- P2 | b.go | a retry never ends"))
	h.unsigned(f)
	if !strings.Contains(f.ledger(), "F1\tP2\tdeferred\tb.go\ta retry never ends\t") {
		t.Fatalf("%q", f.ledger())
	}
	h.done("")
	h.done("")
	h.unsigned(f)

	older, g := mirrored(t, nodes.Off)
	older.older = true
	older.reading(nodes.Off)
	older.send(reviewed([]string{"P2 | a.go | minor"}))
	older.send(clean())
	if g.ledger() != "" || g.receipt() != "" || len(older.journaled("task.review_written")) != 0 {
		t.Errorf("%q %q", g.ledger(), g.receipt())
	}
}

// A file that cannot be written stops no run: the journal says so once, without the person's path,
// and the next start writes it.
func TestAWriteThatFailsStopsNoRun(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	f.files.FailReview(errors.New("open /Users/somebody/app/.ai/workspace/tasks/a/receipt: permission denied"))
	h.reading(nodes.Stops)
	h.send(reviewed([]string{"P2 | a.go | minor"}))
	h.send(clean())
	h.goTo("verify")
	h.unsigned(f)
	warned := h.journaled("task.review_not_written")
	if len(warned) == 0 || slices.ContainsFunc(warned, func(e journal.Event) bool { return strings.Contains(e.Reason, "/") || e.Reason == "" }) {
		t.Fatalf("%+v", warned)
	}
	// The same again is not told twice.
	n := len(warned)
	h.must(h.engine.Recover(h.ctx, nil))
	if got := h.journaled("task.review_not_written"); len(got) != n {
		t.Errorf("%+v", got)
	}
	f.files.FailReview(nil)
	h.must(h.engine.Recover(h.ctx, nil))
	h.receiptOf(f, 1)
}

// The daemon that dies between the database and the file writes it when it starts again, for a run
// that has ended too.
func TestRecoverWritesWhatACrashKeptFromTheFiles(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.reading(nodes.Stops)
	h.send(reviewed([]string{"P2 | a.go | minor"}))
	h.send(clean())
	h.done("")
	h.goTo("consolidate")
	before := f.ledger()
	*f.dies = true
	// The run ends, its minor finding is deferred, and the daemon dies before the file.
	a := h.claim(h.last().ID)
	func() {
		defer func() { _ = recover() }()
		h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Knowledge)))
	}()
	if h.last().Status != nodes.RunCompleted || f.ledger() != before || !strings.Contains(before, "\topen\t") {
		t.Fatalf("%s %q", h.last().Status, f.ledger())
	}
	*f.dies = false
	h.must(h.engine.Recover(h.ctx, nil))
	if !strings.Contains(f.ledger(), "F1\tP2\tdeferred\t") {
		t.Fatalf("%q", f.ledger())
	}
	h.receiptOf(f, 1)
}

// A run that was cancelled or failed signs nothing, and its findings stand in the ledger. A new run
// whose review is clean leaves its P1 open, for only a reader of its repair or a person ends one: it
// is signed all the same, and its task is a person's to close.
func TestARunThatWasGivenUp(t *testing.T) {
	for _, way := range []string{"cancelled", "failed"} {
		h, f := mirrored(t, nodes.Free)
		old := h.repairing(nodes.Free, p1)
		if way == "cancelled" {
			h.must(h.engine.Cancel(h.ctx, old.ID, "not now"))
		} else {
			h.end(old.ID, failure(executors.Crash))
			h.end(old.ID, failure(executors.Crash))
		}
		if got := h.run(old.ID).Status; string(got) != way {
			t.Fatalf("%s: %s", way, got)
		}
		h.unsigned(f)
		if !strings.Contains(f.ledger(), "F1\tP1\topen\t") {
			t.Fatalf("%s: %q", way, f.ledger())
		}
		ledger := f.ledger()
		_, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
		h.must(err)
		h.done("")
		h.send(changing(4, ""))
		h.send(clean())
		h.unsigned(f)
		h.send(clean())
		h.receiptOf(f, 4)
		h.done("")
		h.done("")
		if h.last().Status != nodes.RunCompleted || f.ledger() != ledger {
			t.Fatalf("%s: %s %q", way, h.last().Status, f.ledger())
		}
		h.receiptOf(f, 4)
		if got := h.ledger(); got != nil {
			t.Errorf("%s: %v", way, got)
		}
		// The old run writes no receipt over the new one's.
		receipt := f.receipt()
		h.must(h.engine.Recover(h.ctx, nil))
		if f.receipt() != receipt {
			t.Errorf("%s:\n%s\n%s", way, receipt, f.receipt())
		}
		// Its task is not closed over it, and the refusal names it.
		if err := f.Close("", "a"); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "P1 F1") {
			t.Errorf("%s: %v", way, err)
		}
	}
}

// A run moved by a person and not by the end of an attempt has its files follow.
func TestADismissalMovesTheFiles(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.repairing(nodes.Stops, p1)
	for tree := 2; tree <= 3; tree++ {
		h.send(changing(tree, ""))
		h.send(reviewed(nil, "F1 | not repaired | it is still there"))
	}
	if h.last().Need != nodes.NeedReview {
		t.Fatalf("%s %s at %s", h.last().Status, h.last().Need, h.stage())
	}
	h.unsigned(f)
	h.must(h.engine.Dismiss(h.ctx, h.last().ID, "F1", "it is not one"))
	h.goTo("verify")
	if !strings.Contains(f.ledger(), "F1\tP1\tdismissed\t") || !strings.Contains(f.ledger(), "it is not one") {
		t.Fatalf("%q", f.ledger())
	}
	h.receiptOf(f, 3)
}

// The notes of a release that are written again have no stage of the knowledge: its run closes the task
// without a report of it.
func TestARunWithoutAStageOfTheKnowledgeClosesItsTask(t *testing.T) {
	t.Parallel()
	for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
		h, f := mirrored(t, mode)
		h.source.Proc = processtest.Gated()
		route := h.source.Proc.Routes[process.T2]
		route.NoKnowledge = true
		route.Stages = slices.DeleteFunc(slices.Clone(route.Stages), func(s process.Stage) bool { return s.Output == artifacts.Knowledge })
		for i := range route.Stages {
			route.Stages[i].Inputs = slices.DeleteFunc(slices.Clone(route.Stages[i].Inputs), func(k artifacts.Kind) bool { return k == artifacts.Knowledge })
		}
		h.source.Proc.Routes[process.T2] = route
		h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2}))
		var r nodes.Run
		var err error
		if mode == nodes.Off {
			r, err = h.engine.StartManual(h.ctx, h.project, "a", "abc")
		} else {
			r, err = h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		}
		h.must(err)
		h.follow(r.ID)
		if got := h.run(r.ID).Status; got != nodes.RunCompleted {
			t.Fatal(mode, got)
		}
		h.merged(r.ID)
		h.closing()
		if len(h.journaled(nodes.TaskClosed)) != 1 {
			t.Errorf("%s: %+v %s", mode, h.journaled(nodes.TaskLeftOpen), f.receipt())
		}
	}
}

// Reel closes a T2 that was merged, of the autopilot or of a person, now that its receipt names the review, and not while a P1
// of the task stands open in the ledger.
func TestAReviewedTaskIsClosedAfterTheMerge(t *testing.T) {
	for _, theirs := range []string{"", "F9\tP1\topen\t-\ttheirs\t2026-12-20\t\treview\t1\n"} {
		for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
			h, f := mirrored(t, mode)
			r := h.classed(mode, process.T2, "")
			h.follow(r.ID)
			if got := h.run(r.ID).Status; got != nodes.RunCompleted {
				t.Fatal(mode, got)
			}
			if theirs != "" {
				f.files.SetLedger("a", []byte(theirs))
			}
			h.merged(r.ID)
			h.closing()
			want := nodes.TaskClosed
			if theirs != "" {
				want = nodes.TaskLeftOpen
			}
			if len(h.journaled(want)) != 1 {
				t.Errorf("%s %q: %+v %s", mode, theirs, h.journaled(nodes.TaskLeftOpen), f.receipt())
			}
		}
	}
}

// A new finding takes a number above what stands in the file, so that the two numbers agree.
func TestAFindingIsNumberedAboveTheFile(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.reading(nodes.Stops)
	f.files.SetLedger("a", []byte("F7\tP2\topen\t-\ttheirs\t2026-12-20\t\treview\t1\n"))
	h.send(reviewed([]string{p1}))
	h.holds("F8 P1 open a.go:1 one")
	if got := f.ledger(); !strings.Contains(got, "F7\tP2\topen\t-\ttheirs\t") || !strings.Contains(got, "F8\tP1\topen\ta.go:1\tone\t") {
		t.Errorf("%q", got)
	}
}

// A gated route is signed as its architecture review, with the design that was approved.
func TestTheReceiptOfAGatedRunPinsTheApprovedDesign(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	h.source.Proc = processtest.Gated()
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T3}))
	_, err := h.engine.StartManual(h.ctx, h.project, "a", "abc")
	h.must(err)
	h.done("")
	h.goTo("design")
	h.send(designed("# Design\n\nThe shape.\n\n## Gate questions\n\nNone\n"))
	h.goTo("plan-check")
	h.done("findings: 0")
	_, approved, _ := h.shown()
	h.approve()
	h.goTo("implement")
	h.send(changing(1, ""))
	h.goTo("architecture-review")
	h.send(clean())
	h.goTo("verify")
	h.receiptOf(f, 1)
	want := "design: " + jigformat.BlobHash(strings.Repeat("0", 40), []byte(approved)) + "\n"
	if got := f.receipt(); !strings.Contains(got, "stages: architecture-review\n") || !strings.Contains(got, want) {
		t.Errorf("want %q in\n%s", want, got)
	}
}

func TestASupersededRunIsNotSigned(t *testing.T) {
	h, _ := mirrored(t, nodes.Stops)
	r := h.reading(nodes.Stops)
	h.send(clean())
	h.send(clean())
	h.goTo("verify")
	signs := func() bool {
		got, err := h.engine.Signs(h.ctx, r.ID)
		h.must(err)
		return got
	}
	if !signs() {
		t.Fatal("not signed while it stands")
	}
	run := h.run(r.ID)
	run.Status = nodes.RunSuperseded
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.UpdateRun(run) }))
	if signs() {
		t.Error("a superseded run is signed")
	}
}

// A person's decision on a class moves the run without an attempt ending, and the files follow it.
func TestTheFilesFollowAPersonsDecision(t *testing.T) {
	for _, way := range []string{"the class", "the mode"} {
		h, f := mirrored(t, nodes.Stops)
		r := h.reading(nodes.Stops)
		f.files.FailReview(errors.New("not now"))
		h.send(reviewed([]string{p1}))
		h.send(clean())
		h.goTo("implement")
		h.send(changing(2, "---\nclass: T3\nclass_reason: wider than it looked\n---"))
		if h.run(r.ID).Need != nodes.NeedClass || f.ledger() != "" {
			t.Fatalf("%s: %s %q", way, h.run(r.ID).Need, f.ledger())
		}
		f.files.FailReview(nil)
		if way == "the class" {
			h.must(h.engine.ConfirmClass(h.ctx, r.ID, true))
		} else {
			h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
		}
		if h.last().ID == r.ID || !strings.Contains(f.ledger(), "F1\tP1\tfixed\t") {
			t.Errorf("%s: %q", way, f.ledger())
		}
	}
}

// A task whose run read its change closes on the receipt of that reading alone: not on an earlier
// one left in the folder, not on one signed in Jig since. A hotfix has no review to ask for.
func TestATaskIsNotClosedOnAnOlderReceipt(t *testing.T) {
	older := jigformat.Receipt{Stage: "review", Stages: []string{"review"}, Tree: strings.Repeat("0", 40), SignedAt: "2000-01-01T00:00:00Z"}
	theirs := older
	theirs.SignedAt = "2030-01-01T00:00:00Z"
	for way, why := range map[string]string{
		"not written": "cannot be written",
		"mended":      "",
		"no base":     "cannot be taken",
		"Jig's":       "not in the task's folder",
		"hotfix":      "",
		"no reader":   "no reviewer",
	} {
		for _, mode := range []nodes.Switch{nodes.Free, nodes.Off} {
			h, f := mirrored(t, mode)
			depth := process.Depth("")
			if way == "hotfix" || way == "no reader" {
				depth = process.Hotfix
			}
			r := h.classed(mode, process.T2, depth)
			held := older
			if way == "Jig's" {
				held = theirs
			}
			_, err := f.files.WriteReview("", "a", nil, &held)
			h.must(err)
			if way == "not written" || way == "mended" {
				f.files.FailReview(errors.New("the disk is full"))
			}
			if way == "no base" {
				h.engine.Reader = noBase{}
			}
			h.follow(r.ID)
			if got := h.run(r.ID).Status; got != nodes.RunCompleted {
				t.Fatal(mode, way, got)
			}
			switch way {
			case "mended":
				f.files.FailReview(nil)
			case "no reader":
				// A person took the hotfix back: the task is asked for a review its run never had.
				task := f.tasks["a"]
				task.Depth = ""
				f.tasks["a"] = task
			}
			if way == "no base" || way == "Jig's" {
				// The journal claims no receipt that does not stand in the folder.
				for _, e := range h.journaled(nodes.ReviewWritten) {
					if strings.Contains(e.Reason, "receipt of ") {
						t.Errorf("%s %s: %s", mode, way, e.Reason)
					}
				}
			}
			h.merged(r.ID)
			h.closing()
			left, closed := h.journaled(nodes.TaskLeftOpen), h.journaled(nodes.TaskClosed)
			if why == "" && len(closed) != 1 {
				t.Errorf("%s %s: %+v", mode, way, left)
			}
			if why != "" && (len(closed) != 0 || len(left) != 1 || !strings.Contains(left[0].Reason, why)) {
				t.Errorf("%s %s: %+v %+v", mode, way, closed, left)
			}
			// What failed to be written is signed whole when it is written again.
			if way == "mended" && (len(*f.signed) == 0 || !(*f.signed)[len(*f.signed)-1].Anew) {
				t.Errorf("%s %s: %+v", mode, way, *f.signed)
			}
		}
	}
}

// noBase is a reading of a commit that neither the repository nor Reel's copy has.
type noBase struct{}

func (noBase) Reading(context.Context, string, string, string, string) (nodes.Reading, error) {
	return nodes.Reading{}, fmt.Errorf("%w: there is no such commit", nodes.ErrNotFound)
}

// A status set back through Jig to one the finding had before stays, and the journal names it.
func TestAStatusSetInJigIsNotPutBack(t *testing.T) {
	h, f := mirrored(t, nodes.Stops)
	h.repairing(nodes.Stops, p1)
	h.send(changing(2, ""))
	h.goTo("re-review")
	h.send(reviewed(nil, "F1 | not repaired | it is still there"))
	h.goTo("implement")
	if !strings.Contains(f.ledger(), "F1\tP1\topen\t") {
		t.Fatalf("%q", f.ledger())
	}
	fields := strings.Split(strings.TrimSuffix(f.ledger(), "\n"), "\t")
	fields[2], fields[6] = "fixed", ""
	f.files.SetLedger("a", []byte(strings.Join(fields, "\t")+"\n"))
	h.must(h.engine.Recover(h.ctx, nil))
	written := h.journaled(nodes.ReviewWritten)
	if !strings.Contains(f.ledger(), "F1\tP1\tfixed\t") || !strings.Contains(written[len(written)-1].Reason, "left as edited in Jig: F1") {
		t.Errorf("%q %+v", f.ledger(), written[len(written)-1])
	}
}

// onBase are the receipts that were written for the commit.
func (f mirror) onBase(commit string) (out []jigformat.Receipt) {
	for _, r := range *f.signed {
		if r.BaseCommit == commit {
			out = append(out, r)
		}
	}
	return out
}

// A receipt of a continued run pins the tree and the documents of the new base, and says nothing
// until a reader has read by documents that are others there.
func TestTheReceiptOfAContinuedRun(t *testing.T) {
	const doc = ".ai/knowledge/RULES.md "
	for name, c := range map[string]struct {
		after string
		// want is the hash of the rules in the receipt on the new base.
		want string
	}{
		"the same documents":          {after: "1", want: "1"},
		"other documents, read again": {after: "2", want: "2"},
	} {
		h, f := mirrored(t, nodes.Off)
		h.stuck(nodes.Off)
		h.rulesAt("1", c.after)
		h.continued()
		if c.after != "1" {
			h.goTo("re-review")
			if got := f.onBase(newBase); len(got) != 0 {
				t.Fatalf("%s: signed before it was read: %+v", name, got)
			}
			h.send(clean())
		}
		h.goTo("verify")
		got := f.onBase(newBase)
		if len(got) == 0 {
			t.Fatalf("%s: no receipt on the new base", name)
		}
		last := got[len(got)-1]
		if last.Tree != newTree || last.Head != newBase || !slices.Contains(last.ContextDocs, doc+c.want) {
			t.Errorf("%s: %+v", name, last)
		}
	}
}

// A continuation reads anew where the documents differ, so they are alike when it is made. What binds
// the change may still come to differ before a receipt is written again, as with a domain the task takes:
// none is written then.
func TestNoReceiptForDocumentsTheReadersOfAContinuedRunDidNotSee(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	h.stuck(nodes.Off)
	h.rulesAt("1", "1")
	h.continued()
	signed := len(f.onBase(newBase))
	h.rulesAt("1", "2")
	h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof { return nodes.Proof{} }))
	if got := f.onBase(newBase); len(got) != signed {
		t.Errorf("signed for readers who did not see these documents: %+v", got[signed:])
	}
	said := h.journaled("task.review_not_written")
	if len(said) == 0 || !strings.Contains(said[len(said)-1].Reason, "documents that bind") {
		t.Errorf("%+v", said)
	}
}
