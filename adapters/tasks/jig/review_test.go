package jig

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

func found(id, severity, status, where, summary string) jigformat.LedgerFinding {
	s := jigformat.LedgerState{Severity: severity, Status: "open", Where: where, Summary: summary, Date: "2026-12-23", Finder: "review", Round: "1"}
	states := []jigformat.LedgerState{s}
	if status != "open" {
		s.Status = status
		states = append(states, s)
	}
	return jigformat.LedgerFinding{ID: id, States: states}
}

func signed() *jigformat.Receipt {
	return &jigformat.Receipt{
		Stage: "review", Stages: []string{"review"}, ReviewedAt: "2026-12-23",
		Tree: strings.Repeat("a", 40), Diff: strings.Repeat("b", 40),
		MergeBase: "m", BaseCommit: "m", Head: "m", Session: "-", SignedAt: "2026-12-23T09:00:00Z",
	}
}

func reviewFile(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".ai", "workspace", "tasks", task.ID, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// pins reports whether the receipt names the ledger there is.
func pins(t *testing.T, root string) bool {
	t.Helper()
	ledger := reviewFile(t, root, "findings")
	return strings.Contains(reviewFile(t, root, "receipt"), "\nfindings: "+jigformat.BlobHash(strings.Repeat("0", 40), []byte(ledger))+"\n")
}

// Jig reads the ledger Reel writes, adds to it and changes it, and Reel keeps what Jig did.
func TestJigReadsTheLedger(t *testing.T) {
	t.Parallel()
	root, jig := project(t)
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	findings := []jigformat.LedgerFinding{
		found("F1", "P1", "closed", "a.go:1", "the lock is taken twice"),
		found("F2", "P2", "deferred", "b.go:2", "a retry never ends"),
		found("F3", "P2", "open", "-", "no test"),
	}
	if kept, err := tasks.WriteReview(root, task.ID, findings, nil); err != nil || kept != nil {
		t.Fatal(kept, err)
	}
	listed := jig("task", "findings", task.ID)
	for _, want := range []string{"F1", "F2", "F3", "the lock is taken twice", "closed", "deferred"} {
		if !strings.Contains(listed, want) {
			t.Errorf("jig task findings lacks %q:\n%s", want, listed)
		}
	}
	if out := jig("task", "findings", "--deferred"); !strings.Contains(out, task.ID+" F2 P2 b.go:2 a retry never ends") || !strings.Contains(out, "deferred: 1") {
		t.Errorf("jig task findings --deferred:\n%s", out)
	}
	if got := jig("task", "finding", "add", task.ID, "--severity", "P2", "--where", "c.go", "--summary", "found by hand"); strings.TrimSpace(got) != "F4" {
		t.Errorf("Jig numbers %q", got)
	}
	jig("task", "finding", "set", task.ID, "F3", "dismissed", "--reason", "it has one")
	kept, err := tasks.WriteReview(root, task.ID, findings, nil)
	ledger := reviewFile(t, root, "findings")
	if err != nil || strings.Join(kept, ",") != "F3" || !strings.Contains(ledger, "found by hand") || !strings.Contains(ledger, "\tdismissed\t") ||
		strings.Count(ledger, "\n") != 4 {
		t.Errorf("%v %v\n%s", kept, err, ledger)
	}
	if n, err := tasks.LastFinding(root, task.ID); n != 4 || err != nil {
		t.Errorf("%d %v", n, err)
	}
}

// The receipt is written before the ledger it names, so a crash in between reads as stale, and a
// repeat mends it without a second row.
func TestACrashBetweenTheTwoFilesIsStale(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	open := []jigformat.LedgerFinding{found("F1", "P2", "open", "a.go", "one")}
	if _, err := tasks.WriteReview(root, task.ID, open, signed()); err != nil || !pins(t, root) {
		t.Fatal(err, reviewFile(t, root, "receipt"))
	}
	deferred := []jigformat.LedgerFinding{found("F1", "P2", "deferred", "a.go", "one")}
	dying, claims := tasks, 0
	dying.beforeClaim = func() {
		if claims++; claims == 2 {
			panic("the daemon dies")
		}
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = dying.WriteReview(root, task.ID, deferred, signed())
	}()
	if claims != 2 || pins(t, root) || !strings.Contains(reviewFile(t, root, "findings"), "\topen\t") {
		t.Fatalf("%d claims:\n%s%s", claims, reviewFile(t, root, "findings"), reviewFile(t, root, "receipt"))
	}
	if _, err := tasks.WriteReview(root, task.ID, deferred, signed()); err != nil {
		t.Fatal(err)
	}
	if ledger := reviewFile(t, root, "findings"); !pins(t, root) || strings.Count(ledger, "\n") != 1 || !strings.Contains(ledger, "\tdeferred\t") {
		t.Errorf("%q", ledger)
	}
}

// A row Jig writes between the reading and the replacing is kept: the file is compared again after
// the claim, also where there was none.
func TestAWriteOfJigIsNotLost(t *testing.T) {
	t.Parallel()
	theirs := "F9\tP2\topen\t-\ttheirs\t2026-12-23\t\treview\t1\n"
	for _, before := range []string{"", "F8\tP3\topen\t-\tolder\n"} {
		root := t.TempDir()
		if err := tasks.Create(root, task); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(tasksDir(root), task.ID, "findings")
		if before != "" {
			if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		racing, writes := tasks, 0
		racing.beforeClaim = func() {
			if writes++; writes == 1 {
				if err := os.WriteFile(path, []byte(before+theirs), 0o644); err != nil {
					t.Error(err)
				}
			}
		}
		if _, err := racing.WriteReview(root, task.ID, []jigformat.LedgerFinding{found("F1", "P1", "open", "a.go", "one")}, nil); err != nil {
			t.Fatal(err)
		}
		if got := reviewFile(t, root, "findings"); !strings.HasPrefix(got, before+theirs) || !strings.Contains(got, "F1\tP1\topen\ta.go\tone\t") {
			t.Errorf("after %q: %q", before, got)
		}
		// One that writes each time is given up.
		racing.beforeClaim = func() {
			writes++
			if err := os.WriteFile(path, []byte(theirs+strings.Repeat("#\n", writes)), 0o644); err != nil {
				t.Error(err)
			}
		}
		_, err := racing.WriteReview(root, task.ID, []jigformat.LedgerFinding{found("F2", "P1", "open", "b.go", "two")}, nil)
		if !errors.Is(err, nodes.ErrFileChanged) || strings.Contains(reviewFile(t, root, "findings"), "two") {
			t.Errorf("%v", err)
		}
	}
}

// A task that is gone gets no folder again, a design is pinned as Jig pins it, and a task whose
// ledger cannot be read stops nobody else's.
func TestWriteReviewKeepsToTheFolder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	one := []jigformat.LedgerFinding{found("F1", "P1", "open", "a.go", "one")}
	if _, err := tasks.WriteReview(root, "gone", one, signed()); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("%v", err)
	}
	if _, err := os.Lstat(filepath.Join(tasksDir(root), "gone")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder was made: %v", err)
	}
	// Without a row there is no file, and the receipt says so.
	if _, err := tasks.WriteReview(root, task.ID, nil, signed()); err != nil {
		t.Fatal(err)
	}
	if got := reviewFile(t, root, "receipt"); reviewFile(t, root, "findings") != "" || !strings.Contains(got, "\ndesign: -\nfindings: -\n") {
		t.Errorf("%q", got)
	}
	if err := os.WriteFile(filepath.Join(tasksDir(root), task.ID, "design.md"), []byte("the design\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := signed()
	later.SignedAt = "2026-12-23T10:00:00Z"
	if _, err := tasks.WriteReview(root, task.ID, nil, later); err != nil {
		t.Fatal(err)
	}
	like := strings.Repeat("0", 40)
	design := jigformat.BlobHash(like, []byte("design.md "+jigformat.BlobHash(like, []byte("the design\n"))+"\n"))
	if got := reviewFile(t, root, "receipt"); !strings.Contains(got, "\ndesign: "+design+"\n") {
		t.Errorf("want design %s:\n%s", design, got)
	}

	if _, err := tasks.WriteReview(root, task.ID, one, nil); err != nil {
		t.Fatal(err)
	}
	put(t, root, "workspace/tasks/broken/findings/a-folder", "")
	put(t, root, "workspace/tasks/empty/task.md", "# empty\n")
	ledgers, err := tasks.Ledgers(root)
	if err != nil || len(ledgers) != 1 || len(ledgers[task.ID]) != 1 || ledgers[task.ID][0].Summary != "one" {
		t.Errorf("%+v %v", ledgers, err)
	}
	if n, err := tasks.LastFinding(root, "empty"); n != 0 || err != nil {
		t.Errorf("%d %v", n, err)
	}
}

// The design a receipt pins is the approved one where Reel has it, whatever design.md holds or does
// not hold yet; else that of the file.
func TestAReceiptPinsTheApprovedDesign(t *testing.T) {
	root, _ := project(t)
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	line := func(approved map[string][]byte, at string) string {
		t.Helper()
		r := signed()
		r.Approved, r.SignedAt = approved, at
		if _, err := tasks.WriteReview(root, task.ID, nil, r); err != nil {
			t.Fatal(err)
		}
		_, rest, _ := strings.Cut(reviewFile(t, root, "receipt"), "\ndesign: ")
		design, _, _ := strings.Cut(rest, "\n")
		return design
	}
	want := designHash("sha1", "", "", designOf("approved\n"))
	if got := line(designOf("approved\n"), "2026-12-23T10:00:00Z"); got != want {
		t.Errorf("without design.md: %s, want %s", got, want)
	}
	put(t, root, "workspace/tasks/"+task.ID+"/design.md", "another\n")
	if got := line(designOf("approved\n"), "2026-12-23T11:00:00Z"); got != want {
		t.Errorf("beside another design.md: %s, want %s", got, want)
	}
	if got := line(nil, "2026-12-23T12:00:00Z"); got != designHash("sha1", "", "", designOf("another\n")) {
		t.Errorf("of the file: %s", got)
	}
}

// A receipt Jig signed later stays in its place, and the writing says so.
func TestAReceiptOfJigIsSaidToStandThere(t *testing.T) {
	root, _ := project(t)
	if err := tasks.Create(root, task); err != nil {
		t.Fatal(err)
	}
	theirs := "stage: review\nstages: review\ntree: t\nfindings: -\nsigned_at: 2030-01-01T00:00:00Z\n"
	put(t, root, "workspace/tasks/"+task.ID+"/receipt", theirs)
	findings := []jigformat.LedgerFinding{found("F1", "P2", "open", "a.go", "one")}
	_, err := tasks.WriteReview(root, task.ID, findings, signed())
	if !errors.Is(err, nodes.ErrReceiptKept) {
		t.Errorf("%v", err)
	}
	ledger := reviewFile(t, root, "findings")
	if got := reviewFile(t, root, "receipt"); !strings.Contains(got, "signed_at: 2030") || !strings.Contains(ledger, "one") {
		t.Errorf("%q %q", got, ledger)
	}
}
