package jigformat

import (
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The two files a review leaves in a task's folder: "findings", a row of tab-separated fields for
// each finding as `jig task finding add` writes it, and "receipt", "key: value" lines that pin what
// the review read.

// ledgerFields are the id, severity, status, place, summary, date, reason, finder and round of a row.
const ledgerFields = 9

// LedgerState is one state of a finding as a row of the ledger says it, after the id.
type LedgerState struct {
	Severity, Status, Where, Summary, Date, Reason, Finder, Round string
}

// LedgerRow is a row of a ledger. A short row has empty fields.
type LedgerRow struct {
	ID string
	LedgerState
}

// LedgerFinding is a finding to be mirrored into a ledger, with every state it has had, the oldest
// first.
type LedgerFinding struct {
	ID     string
	States []LedgerState
	// Since is the state that was mirrored last: one before it, standing in a row again, was set
	// through Jig and not left there by an earlier writing.
	Since int
}

// cell is a value as a row can hold it: a tab ends a field and a line break the row.
func cell(s string) string { return strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s) }

// cells are the fields of a state after the id, as they are written.
func (s LedgerState) cells() []string {
	out := []string{s.Severity, s.Status, s.Where, s.Summary, s.Date, s.Reason, s.Finder, s.Round}
	for i, v := range out {
		out[i] = cell(v)
	}
	return out
}

// Identity is what tells one finding from another in a ledger, whatever number and state it has: its
// place, its text, who found it and in which round.
func (s LedgerState) Identity() [4]string {
	return [4]string{cell(s.Where), cell(s.Summary), cell(s.Finder), cell(s.Round)}
}

func rowOf(text string) (LedgerRow, []string) {
	fields := strings.Split(text, "\t")
	f := make([]string, max(ledgerFields, len(fields)))
	copy(f, fields)
	return LedgerRow{ID: f[0], LedgerState: LedgerState{Severity: f[1], Status: f[2], Where: f[3], Summary: f[4],
		Date: f[5], Reason: f[6], Finder: f[7], Round: f[8]}}, fields
}

// ParseLedger is every row of a ledger, in its order.
func ParseLedger(file []byte) (rows []LedgerRow) {
	for _, l := range split(file) {
		if l.text != "" {
			row, _ := rowOf(l.text)
			rows = append(rows, row)
		}
	}
	return rows
}

// numberLimit is the highest number of a finding that is taken for one.
const numberLimit = 1_000_000_000

// findingNumber is the count of an id F<n> as Jig reads it, 0 for one without.
func findingNumber(id string) int {
	digits := strings.TrimPrefix(id, "F")
	if end := strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
		digits = digits[:end]
	}
	n, err := strconv.Atoi(digits)
	// A damaged number counts as none: what is next above it could not be given.
	if err != nil || n > numberLimit {
		return 0
	}
	return n
}

// LastFinding is the highest number a ledger holds, 0 when it holds none.
func LastFinding(file []byte) (last int) {
	for _, r := range ParseLedger(file) {
		last = max(last, findingNumber(r.ID))
	}
	return last
}

// MergeLedger mirrors the findings into a ledger. A row is one of theirs when its place, text,
// finder and round are those of a state the finding has had; every other row stays as it is, byte
// for byte. A row of theirs whose status and reason are neither of the state mirrored last nor of a
// later one was changed through Jig: it stays too, and kept names it. A new finding takes its own number when that is free, and else one
// above every number there is. With nothing to write the file is returned as it was, nil included.
func MergeLedger(file []byte, findings []LedgerFinding) (out []byte, kept []string) {
	ls := split(file)
	at := make([]int, len(findings))
	taken := make([]bool, len(ls))
	for i := range at {
		at[i] = -1
	}
	// The rows of the same number first, so that no finding takes the row of another by its text.
	for pass := range 2 {
		for i, f := range findings {
			for n := 0; at[i] < 0 && n < len(ls); n++ {
				row, _ := rowOf(ls[n].text)
				if taken[n] || ls[n].text == "" || pass == 0 && row.ID != f.ID {
					continue
				}
				if slices.ContainsFunc(f.States, func(s LedgerState) bool { return s.Identity() == row.Identity() }) {
					at[i], taken[n] = n, true
				}
			}
		}
	}
	changed := false
	used := map[string]bool{}
	highest := LastFinding(file)
	for _, l := range ls {
		row, _ := rowOf(l.text)
		used[row.ID] = true
	}
	for i, f := range findings {
		highest = max(highest, findingNumber(f.ID))
		n := at[i]
		if n < 0 {
			continue
		}
		row, fields := rowOf(ls[n].text)
		unchanged := func(s LedgerState) bool { return cell(s.Status) == row.Status && cell(s.Reason) == row.Reason }
		if !slices.ContainsFunc(f.States[f.Since:], unchanged) {
			kept = append(kept, row.ID)
			continue
		}
		now := f.States[len(f.States)-1].cells()
		was := row.cells()
		// A date alone is Jig's to say: it moves one when a status is set again.
		was[4] = now[4]
		if slices.Equal(was, now) {
			continue
		}
		written := append([]string{row.ID}, now...)
		if len(fields) > ledgerFields {
			written = append(written, fields[ledgerFields:]...)
		}
		ls[n].text, changed = strings.Join(written, "\t"), true
	}
	for i, f := range findings {
		if at[i] >= 0 {
			continue
		}
		id := f.ID
		if used[id] {
			highest++
			id = "F" + strconv.Itoa(highest)
		}
		used[id] = true
		if len(ls) > 0 && ls[len(ls)-1].end == "" {
			ls[len(ls)-1].end = "\n"
		}
		text := strings.Join(append([]string{id}, f.States[len(f.States)-1].cells()...), "\t")
		ls, changed = append(ls, line{text, "\n"}), true
	}
	if !changed {
		return file, kept
	}
	return ls.bytes(), kept
}

// Receipt is what a review read, in the fields of Jig's receipt. The hash of its knowledge is made
// of ContextDocs, "<path> <hash>" each, in their order.
type Receipt struct {
	Stage                               string
	Stages                              []string
	ReviewedAt, Tree, Diff              string
	ContextDocs                         []string
	MergeBase, BaseCommit, Head         string
	Design, Findings, Session, SignedAt string
	// Approved, when set, are the texts the yes was given to, by the names of their files: the writer
	// pins their hash in Design instead of that of the files.
	Approved map[string][]byte
	// Anew says that the writing before this one failed: what the receipt of this reading holds may
	// name a ledger that never was, so it is signed whole again.
	Anew bool
}

// BlobHash is the name git gives the content, of the kind the hash like is of.
func BlobHash(like string, content []byte) string {
	object := append(fmt.Appendf(nil, "blob %d\x00", len(content)), content...)
	if len(like) == sha256.Size*2 {
		return fmt.Sprintf("%x", sha256.Sum256(object))
	}
	return fmt.Sprintf("%x", sha1.Sum(object))
}

// fixedInJig reports whether a receipt holds what Jig writes when a person signs a fix: it keeps the
// time of the review it was signed over.
func fixedInJig(receipt *Flat) bool {
	_, fixes := receipt.Get("fixes")
	_, evidence := receipt.Get("evidence")
	return fixes || evidence
}

// Holds reports whether a receipt is that of the reading r, as Reel signed it: not one that Jig
// signed later or over it.
func Holds(receipt []byte, r Receipt) bool {
	f := ParseFlat(receipt)
	signed, _ := f.Get("signed_at")
	tree, _ := f.Get("tree")
	diff, _ := f.Get("diff")
	return signed == r.SignedAt && tree == r.Tree && diff == r.Diff && !fixedInJig(f)
}

// ReceiptStages are the reviews a receipt says were made.
func ReceiptStages(receipt []byte) (stages []string) {
	f := ParseFlat(receipt)
	list, _ := f.Get("stages")
	if list == "" {
		list, _ = f.Get("stage")
	}
	for s := range strings.SplitSeq(list, ",") {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(stages, s) {
			stages = append(stages, s)
		}
	}
	return stages
}

// SignReceipt is the receipt after a review, given the one there is and the hash of the ledger as it
// was before this write. r.Findings is the hash of the ledger being written.
//
// The same review written again, or one Jig signed later, moves the line of the ledger alone, and
// only while it named the ledger there was: what somebody added in between is never made read.
// Otherwise it is signed anew in Jig's order, with the stages of before; what Jig wrote of a fix it
// signed is dropped, as Jig drops it, and lines nobody knows are kept.
func SignReceipt(old []byte, r Receipt, ledgerBefore string) []byte {
	was := ParseFlat(old)
	signed, _ := was.Get("signed_at")
	tree, _ := was.Get("tree")
	if signed > r.SignedAt || signed == r.SignedAt && (fixedInJig(was) || tree == r.Tree && !r.Anew) {
		if pinned, _ := was.Get("findings"); pinned != ledgerBefore || was.Set("findings", r.Findings) != nil {
			return old
		}
		return was.Bytes()
	}
	stages := ReceiptStages(old)
	for _, s := range r.Stages {
		if !slices.Contains(stages, s) {
			stages = append(stages, s)
		}
	}
	var docs strings.Builder
	for _, d := range r.ContextDocs {
		docs.WriteString(d + "\n")
	}
	fields := [][2]string{{"stage", r.Stage}, {"stages", strings.Join(stages, ",")}, {"reviewed_at", r.ReviewedAt},
		{"tree", r.Tree}, {"diff", r.Diff}, {"context", BlobHash(r.Tree, []byte(docs.String()))}, {"merge_base", r.MergeBase},
		{"base_commit", r.BaseCommit}, {"head", r.Head}, {"design", r.Design}, {"findings", r.Findings},
		{"review_session", r.Session}, {"signed_at", r.SignedAt}}
	var out strings.Builder
	written := []string{"fixes", "evidence", "context_doc"}
	for _, f := range fields {
		out.WriteString(f[0] + ": " + f[1] + "\n")
		written = append(written, f[0])
	}
	for _, l := range split(old) {
		if key, _, _ := strings.Cut(l.text, ":"); l.text != "" && !slices.Contains(written, key) {
			out.WriteString(l.text + "\n")
		}
	}
	for _, d := range r.ContextDocs {
		out.WriteString("context_doc: " + d + "\n")
	}
	return []byte(out.String())
}
