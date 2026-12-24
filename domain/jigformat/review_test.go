package jigformat

import (
	"slices"
	"strings"
	"testing"
)

func state(severity, status, where, summary string) LedgerState {
	return LedgerState{Severity: severity, Status: status, Where: where, Summary: summary, Date: "2026-12-24", Finder: "review", Round: "1"}
}

func finding(id string, states ...LedgerState) LedgerFinding {
	return LedgerFinding{ID: id, States: states}
}

func row(fields ...string) string { return strings.Join(fields, "\t") }

// mine is the row Reel writes of a state.
func mine(id string, s LedgerState) string {
	return row(id, s.Severity, s.Status, s.Where, s.Summary, s.Date, s.Reason, s.Finder, s.Round)
}

func merged(t *testing.T, file string, findings ...LedgerFinding) (string, []string) {
	t.Helper()
	var given []byte
	if file != "" {
		given = []byte(file)
	}
	out, kept := MergeLedger(given, findings)
	// A repeat changes nothing.
	if again, _ := MergeLedger(out, findings); string(again) != string(out) {
		t.Errorf("a repeat changes the ledger:\n%q\n%q", out, again)
	}
	return string(out), kept
}

// What is not Reel's stays byte for byte, a row edited through Jig too, whatever its line ending.
func TestMergeLedgerKeepsWhatIsNotReels(t *testing.T) {
	t.Parallel()
	open, fixed := state("P1", "open", "a.go:1", "one"), state("P1", "fixed", "a.go:1", "one")
	two := state("P2", "open", "b.go", "two")
	deferred := two
	deferred.Status, deferred.Date = "deferred", "2026-12-25"
	theirs := "F7\tP0\topen\t-\ttheirs\r\n" + "garbage\n" + "\n"
	edited := row("F2", "P2", "dismissed", "b.go", "two", "2026-12-26", "not so", "review", "1") + "\r\n"
	file := theirs + mine("F1", open) + "\textra\r\n" + edited + "F9\tP3\topen\t-\tlast"
	got, kept := merged(t, file, finding("F1", open, fixed), finding("F2", two, deferred))
	want := theirs + mine("F1", fixed) + "\textra\r\n" + edited + "F9\tP3\topen\t-\tlast"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if !slices.Equal(kept, []string{"F2"}) {
		t.Errorf("edited in Jig: %v", kept)
	}
	// A new row gives a last line without an ending one.
	got, _ = merged(t, "F9\tP3\topen\t-\tlast", finding("F1", open))
	if want := "F9\tP3\topen\t-\tlast\n" + mine("F1", open) + "\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	// A date Jig moved without another status stays.
	later := strings.Replace(mine("F1", open), "2026-12-24", "2026-12-30", 1) + "\n"
	if got, kept := merged(t, later, finding("F1", open)); got != later || kept != nil {
		t.Errorf("%q %v", got, kept)
	}
	// Nothing to write leaves no file.
	if out, _ := MergeLedger(nil, nil); out != nil {
		t.Errorf("%q", out)
	}
}

// A number a row of Jig holds is neither overwritten nor lost, and the row is found again under the
// number it was given.
func TestMergeLedgerNumbers(t *testing.T) {
	t.Parallel()
	theirs := row("F1", "P1", "open", "x.go", "theirs", "2026-12-20", "", "review", "1") + "\n"
	one, two := state("P1", "open", "a.go", "one"), state("P2", "open", "b.go", "two\twith\ntabs")
	clean := two
	clean.Summary = "two with tabs"
	got, _ := merged(t, theirs, finding("F1", one), finding("F2", two))
	want := theirs + mine("F3", one) + "\n" + mine("F2", clean) + "\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	// The renumbered row moves with its finding, and a finding of its number takes no row of it.
	fixed := one
	fixed.Status = "fixed"
	moved, kept := merged(t, got, finding("F1", one, fixed), finding("F2", two))
	if want := strings.Replace(got, mine("F3", one), mine("F3", fixed), 1); moved != want || kept != nil {
		t.Errorf("got\n%q\nwant\n%q %v", moved, want, kept)
	}
	if n := LastFinding([]byte(want)); n != 3 {
		t.Errorf("last finding %d", n)
	}
	if n := LastFinding(nil); n != 0 {
		t.Errorf("of no file %d", n)
	}
	rows := ParseLedger([]byte("\nF4\tP2\r\n" + theirs))
	if len(rows) != 2 || rows[0].ID != "F4" || rows[0].Severity != "P2" || rows[0].Where != "" || rows[1].Summary != "theirs" || rows[1].Round != "1" {
		t.Errorf("%+v", rows)
	}
	if one.Identity() != fixed.Identity() || one.Identity() == two.Identity() || two.Identity() != clean.Identity() {
		t.Error("a finding is told by its place, text, finder and round")
	}
}

func signing() Receipt {
	return Receipt{
		Stage: "review", Stages: []string{"review"}, ReviewedAt: "2026-12-24",
		Tree: strings.Repeat("a", 40), Diff: strings.Repeat("b", 40),
		ContextDocs: []string{".ai/knowledge/RULES.md " + strings.Repeat("c", 40)},
		MergeBase:   "m", BaseCommit: "m", Head: "m", Design: "-", Findings: "after", Session: "-",
		SignedAt: "2026-12-24T10:00:00Z",
	}
}

// Jig's keys in Jig's order, and the hash of what was read as git has it.
func TestSignReceipt(t *testing.T) {
	t.Parallel()
	if got := BlobHash(strings.Repeat("0", 40), nil); got != "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391" {
		t.Errorf("sha1: %s", got)
	}
	if got := BlobHash(strings.Repeat("0", 64), nil); got != "473a0f4c3be8a93681a267e3b1e9a7dcda1185436fe141f7749120a303721813" {
		t.Errorf("sha256: %s", got)
	}
	r := signing()
	context := BlobHash(r.Tree, []byte(r.ContextDocs[0]+"\n"))
	want := "stage: review\nstages: review\nreviewed_at: 2026-12-24\ntree: " + r.Tree + "\ndiff: " + r.Diff +
		"\ncontext: " + context + "\nmerge_base: m\nbase_commit: m\nhead: m\ndesign: -\nfindings: after\n" +
		"review_session: -\nsigned_at: 2026-12-24T10:00:00Z\ncontext_doc: " + r.ContextDocs[0] + "\n"
	if got := string(SignReceipt(nil, r, "-")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// An older receipt is signed anew: its stages stay, what a newer Jig added too, and its fix does not.
	old := "stage: architecture-review\nstages: architecture-review\nfindings: before\nnew_key: kept\nfixes: F1\nevidence: ran\n" +
		"signed_at: 2026-12-23T10:00:00Z\ncontext_doc: gone 1\n"
	got := string(SignReceipt([]byte(old), r, "before"))
	expect := strings.Replace(want, "stages: review", "stages: architecture-review,review", 1)
	expect = strings.Replace(expect, "context_doc: ", "new_key: kept\ncontext_doc: ", 1)
	if got != expect {
		t.Errorf("got\n%s\nwant\n%s", got, expect)
	}
	if stages := ReceiptStages([]byte(got)); !slices.Equal(stages, []string{"architecture-review", "review"}) {
		t.Errorf("%v", stages)
	}
	if stages := ReceiptStages([]byte("stage: review\n")); !slices.Equal(stages, []string{"review"}) {
		t.Errorf("of an older one: %v", stages)
	}
	// Nothing to read in the knowledge is the hash of nothing, as Jig counts it.
	none := r
	none.ContextDocs = nil
	if got := string(SignReceipt(nil, none, "-")); !strings.Contains(got, "context: "+BlobHash(r.Tree, nil)+"\n") {
		t.Errorf("%s", got)
	}
}

// A ledger that moved after the review keeps it current only while it was current before, so what
// was added in Jig is never made "read".
func TestSignReceiptAgain(t *testing.T) {
	t.Parallel()
	r := signing()
	signed := SignReceipt(nil, r, "-")
	// Deferred before the send: the same review, another ledger.
	again := r
	again.Findings, again.Diff = "deferred", "another"
	want := strings.Replace(string(signed), "findings: after", "findings: deferred", 1)
	if got := string(SignReceipt(signed, again, "after")); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// Jig added a row: the ledger before is another one than the receipt pins, and it stays stale.
	if got := string(SignReceipt(signed, again, "with a row of Jig")); got != string(signed) {
		t.Errorf("made current:\n%s", got)
	}
	// A receipt signed in Jig after Reel's review gets no more than that either.
	newer := strings.Replace(string(signed), "10:00:00Z", "11:00:00Z", 1)
	newer = strings.Replace(newer, "\n", "\r\n", -1)
	want = strings.Replace(newer, "findings: after", "findings: deferred", 1)
	if got := string(SignReceipt([]byte(newer), again, "after")); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// A receipt a person signed again in Jig, over a fix, keeps the time of the review: it moves like
// one signed later and no more.
func TestAFixSignedInJigIsKept(t *testing.T) {
	t.Parallel()
	r := signing()
	signed := string(SignReceipt(nil, r, "-"))
	for _, line := range []string{"fixes: F1\n", "evidence: ran\n"} {
		theirs := strings.Replace(signed, r.Tree, strings.Repeat("c", 40), 1) + line
		again := r
		again.Findings, again.Anew = "deferred", true
		want := strings.Replace(theirs, "findings: after", "findings: deferred", 1)
		got := SignReceipt([]byte(theirs), again, "after")
		if string(got) != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
		if Holds(got, again) {
			t.Error("Jig's receipt is taken for Reel's")
		}
	}
	if !Holds([]byte(signed), r) {
		t.Error("Reel's own receipt is not held")
	}
}

// After a writing that failed the receipt may name a ledger that never was: the same reading is
// signed whole again.
func TestAReceiptIsSignedAnewAfterAFailedWriting(t *testing.T) {
	t.Parallel()
	r := signing()
	half := SignReceipt(nil, r, "-")
	again := r
	again.Findings = "as it is now"
	if got := SignReceipt(half, again, "never was"); string(got) != string(half) {
		t.Errorf("got\n%s", got)
	}
	again.Anew = true
	if got := string(SignReceipt(half, again, "never was")); !strings.Contains(got, "findings: as it is now\n") {
		t.Errorf("got\n%s", got)
	}
}

// A damaged number counts as none, so that new findings keep numbers of their own.
func TestADamagedNumberCountsAsNone(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"F9223372036854775807", "F99999999999999999999", "F1000000001"} {
		damaged := row(id, "P1", "open", "x.go", "damaged", "2026-12-20", "", "review", "1") + "\n"
		if got := LastFinding([]byte(damaged)); got != 0 {
			t.Errorf("%s: %d", id, got)
		}
		one, two := state("P1", "open", "a.go", "one"), state("P1", "open", "b.go", "two")
		got, _ := merged(t, damaged+row("F1", "P2", "open")+"\n", finding("F1", one), finding("F2", two))
		rows := ParseLedger([]byte(got))
		if len(rows) != 4 || rows[2].ID == rows[3].ID || findingNumber(rows[2].ID) < 1 || findingNumber(rows[3].ID) < 1 {
			t.Errorf("%s:\n%s", id, got)
		}
	}
}

// A status a finding had before Reel last wrote it, standing there again, was set through Jig.
func TestAStatusSetBackInJigIsKept(t *testing.T) {
	t.Parallel()
	open, fixed := state("P1", "open", "a.go", "one"), state("P1", "fixed", "a.go", "one")
	all := finding("F1", open, fixed, open)
	all.Since = 2
	theirs := mine("F1", fixed) + "\n"
	got, kept := merged(t, theirs, all)
	if got != theirs || !slices.Equal(kept, []string{"F1"}) {
		t.Errorf("%q %v", got, kept)
	}
	// A crash after the file and before the event leaves a later state, which counts.
	all.Since = 1
	if got, kept := merged(t, theirs, all); got != mine("F1", open)+"\n" || kept != nil {
		t.Errorf("%q %v", got, kept)
	}
}
