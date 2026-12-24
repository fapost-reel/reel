package nodes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

// record puts a finding of another task into the database.
func (h *harness) record(task, id, severity, where, summary, date string, status ...nodes.FindingStatus) {
	h.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", date+" 12:00", time.Local)
	h.must(err)
	f := nodes.Finding{Scope: journal.Scope{Project: h.project, Task: task, Run: "r-" + task, Node: "n", Attempt: "a"}, ID: id,
		Severity: severity, Status: nodes.FindingOpen, Where: where, Summary: summary, FoundBy: "review", Round: 1, At: at}
	if len(status) > 0 {
		f.Status = status[0]
	}
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.AppendFinding(f) }))
}

// past are the finding lines of what a stage of the run is told of the files.
func (h *harness) past(run, stage string, files ...string) (lines []string, told nodes.Told) {
	h.Helper()
	patch := ""
	for _, name := range files {
		patch += fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n+x\n", name, name, name, name)
	}
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "s", Base: strings.Repeat("0", 40), Tree: strings.Repeat("0", 40), Patch: patch})
	h.must(err)
	told, err = h.engine.Knowledge(h.ctx, run, stage, []executors.Input{{Kind: artifacts.Change, Content: content}})
	h.must(err)
	for line := range strings.SplitSeq(string(told.Text), "\n") {
		if strings.HasPrefix(line, "finding:") {
			lines = append(lines, line)
		}
	}
	return lines, told
}

func is(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Another task's findings in the files of a stage are named to the four stages that are to check
// them, from the database and from the task folders, with no knowledge in the project.
func TestPastFindingsReachTheFourStages(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	r := h.manual("a")
	h.record("old", "F1", "P1", "src/x.go:371", "a lock is taken twice", "2026-12-01")
	f.files.SetLedger("live", []byte("F5\tP2\topen\t./src\\x.go:12:3\ta retry never ends\t2026-12-20\t\treview\t1\n"))
	want := []string{
		"finding:   P1 src/x.go:371  a lock is taken twice  [old F1, 2026-12-01]",
		"finding:   P2 ./src/x.go:12:3  a retry never ends  [live F5, 2026-12-20]",
	}
	for _, stage := range []string{"analyze", "discover", "plan", "implement"} {
		got, told := h.past(r.ID, stage, "src/x.go")
		is(t, got, want...)
		if !strings.Contains(string(told.Text), "## Past findings\n\n") {
			t.Errorf("%s: %s", stage, told.Text)
		}
	}
	for _, stage := range []string{"plan-check", "review-behaviour", "re-review", "verify", "consolidate"} {
		got, _ := h.past(r.ID, stage, "src/x.go")
		is(t, got)
	}
	if got, told := h.past(r.ID, "implement", "src/other.go", "x.go"); got != nil || strings.Contains(string(told.Text), "Past findings") {
		t.Errorf("%v", got)
	}
	// The journal says which were named, on a line of its own.
	_, told := h.past(r.ID, "analyze", "src/x.go")
	a := h.claim(r.ID)
	h.must(h.engine.Gave(h.ctx, a.ID, told))
	lines := strings.Split(h.reason("knowledge.given"), "\n")
	if !slices.Contains(lines, "findings\told F1, live F5") {
		t.Errorf("%q", lines)
	}
	// Named files of a brief count too.
	h.source.Knows = knowledge.Base{Tree: map[string]knowledge.File{"src/x.go": {Object: "1", Regular: true}}}
	named, err := h.engine.Knowledge(h.ctx, r.ID, "analyze", []executors.Input{{Kind: artifacts.Brief, Content: []byte("Mend src/x.go.\n")}})
	h.must(err)
	if !strings.Contains(string(named.Text), want[0]) {
		t.Errorf("%s", named.Text)
	}
}

// What is left out, how many are named and how long each is.
func TestPastFindingsAreChosen(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	r := h.manual("a")
	h.record("a", "F1", "P0", "x.go", "my own", "2026-12-20")
	h.record("b", "F1", "P1", "x.go", "dismissed", "2026-12-20", nodes.FindingDismissed)
	h.record("b", "F2", "P3", "x.go", "minor", "2026-12-20")
	h.record("b", "F3", "P1", "x.go", "too old", "2026-09-22")
	h.record("b", "F4", "P1", "-", "no place", "2026-12-20")
	f.files.SetLedger("broken", []byte("garbage\n\t\t\t\t\nF9\tP1\nF2\tP1\topen\tx.go\tundated\t\t\treview\t1\nF3\tP1\topen\tx.go\tnot a date\tsoon\n"))
	got, _ := h.past(r.ID, "plan", "x.go")
	is(t, got)

	long := strings.Repeat("a", 200)
	h.record("t1", "F1", "P2", "x.go", "p2 newest", "2026-12-21")
	h.record("t1", "F2", "P1", "x.go", "p1 older", "2026-12-01")
	h.record("t1", "F3", "P1", "x.go", "p1 newer\nsecond line", "2026-12-10")
	h.record("t1", "F4", "P0", "x.go", long, "2026-09-23")
	h.record("t1", "F5", "P2", "x.go", "p2 dropped", "2026-12-02")
	got, _ = h.past(r.ID, "plan", "x.go")
	is(t, got,
		"finding:   P0 x.go  "+long[:159]+"…  [t1 F4, 2026-09-23]",
		"finding:   P1 x.go  p1 newer second line  [t1 F3, 2026-12-10]",
		"finding:   P1 x.go  p1 older  [t1 F2, 2026-12-01]",
		"finding:   2 more not shown")

	var files []string
	for n := range 4 {
		name := fmt.Sprintf("f%d.go", n)
		files = append(files, name)
		for k := range 3 {
			h.record("t2", fmt.Sprintf("F%d%d", n, k), "P1", name, fmt.Sprintf("s%d%d", n, k), "2026-12-05")
		}
	}
	got, _ = h.past(r.ID, "plan", files...)
	if len(got) != 11 || got[10] != "finding:   2 more not shown" {
		t.Errorf("%d: %s", len(got), strings.Join(got, "\n"))
	}
}

// One finding in the database and in its file is named once, as the file says it, also under another
// number; a row Jig wrote beside it stays its own.
func TestPastFindingsAreNamedOnce(t *testing.T) {
	h, f := mirrored(t, nodes.Off)
	r := h.manual("a")
	h.record("live", "F1", "P1", "x.go", "from review", "2026-12-20")
	h.record("live", "F2", "P1", "x.go", "dismissed by hand", "2026-12-20")
	f.files.SetLedger("live", []byte("F1\tP2\topen\tx.go\twritten in Jig\t2026-12-19\t\treview\t1\n"+
		"F3\tP1\tfixed\tx.go\tfrom review\t2026-12-21\t\treview\t1\n"+
		"F2\tP1\tdismissed\tx.go\tdismissed by hand\t2026-12-21\tno\treview\t1\n"))
	got, _ := h.past(r.ID, "implement", "x.go")
	is(t, got,
		"finding:   P1 x.go  from review  [live F3, 2026-12-21]",
		"finding:   P2 x.go  written in Jig  [live F1, 2026-12-19]")
}
