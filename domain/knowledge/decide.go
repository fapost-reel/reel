package knowledge

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Edits are the files a decision changes, by path, each whole. A decision that is refused changes
// none; whoever asked writes them.
type Edits map[string][]byte

// Proposal is a document that waits for a decision.
type Proposal struct{ ID, Type, Path, Source, Summary string }

// SourceState is where the file a stub links stands: "ok", "changed", "unrecorded" or "missing",
// and the stub's own status when it is not in force. Size is in bytes, 0 when the source is
// missing.
type SourceState struct {
	State, Doc, Source string
	Size               int
}

// closed are the documents that have front matter.
func closed(b Base) []document {
	var out []document
	for _, path := range documents(b) {
		if d := load(b, path); d.closed {
			out = append(out, d)
		}
	}
	return out
}

// Proposed lists the documents that wait for a decision.
func Proposed(b Base) []Proposal {
	var out []Proposal
	for _, d := range closed(b) {
		if d.get("status") == "proposed" {
			out = append(out, Proposal{ID: d.get("id"), Type: d.get("type"), Path: d.path, Source: d.get("source"), Summary: d.get("summary")})
		}
	}
	return out
}

// InForce lists what the stages are given or offered: the global documents that are there, in Jig's
// order, then the others by their paths.
func InForce(b Base) []string {
	var out []string
	for _, p := range globals {
		if _, there := b.Docs[p]; there {
			out = append(out, p)
		}
	}
	for _, d := range closed(b) {
		if inForce(d.get("status")) {
			out = append(out, d.path)
		}
	}
	return out
}

func (b Base) sourceState(d document) string {
	source := d.get("source")
	switch {
	case !b.sourceReadable(source):
		return "missing"
	case d.get("source_hash") == "":
		return "unrecorded"
	case d.get("source_hash") == b.blob(source):
		return "ok"
	}
	return "changed"
}

// SourceStates lists every stub with the state of its source.
func SourceStates(b Base) []SourceState {
	var out []SourceState
	for _, d := range closed(b) {
		source := d.get("source")
		if source == "" {
			continue
		}
		state := d.get("status")
		if inForce(state) {
			state = b.sourceState(d)
		}
		size := 0
		if b.sourceReadable(source) {
			size = len(b.Sources[path.Clean(source)])
		}
		out = append(out, SourceState{State: cmp.Or(state, "unknown"), Doc: d.path, Source: source, Size: size})
	}
	return out
}

// byID is the document that declares an id. A miss names the ids that end in it.
func byID(b Base, id string) (document, error) {
	var near []string
	for _, d := range closed(b) {
		have := d.get("id")
		if have == id {
			return d, nil
		}
		if strings.HasSuffix(have, "-"+id) {
			near = append(near, have)
		}
	}
	hint := ""
	if len(near) > 0 {
		hint = " (ids carry their type; did you mean: " + strings.Join(near, ", ") + "?)"
	}
	return document{}, refusal("knowledge: no document with id: " + id + hint)
}

// Holds reports whether a document declares the id.
func (b Base) Holds(id string) bool {
	_, err := byID(b, id)
	return err == nil
}

// unique is the ids without repeats, in the order first given.
func unique(ids []string) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// judged finds every document of a batch before anything is changed.
func judged(b Base, ids []string, usage string, judge func(id string, d document) error) ([]document, error) {
	if len(ids) == 0 {
		return nil, refusal("usage: jig knowledge " + usage)
	}
	var out []document
	for _, id := range unique(ids) {
		d, err := byID(b, id)
		if err == nil {
			err = judge(id, d)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// set changes one field of a document, keeping every other byte. failed is what is said when the
// document cannot take the value.
func (e Edits) set(b Base, path, key, value, failed string) error {
	content, ok := e[path]
	if !ok {
		content = b.Docs[path]
	}
	d := jigformat.ParseDocument(content)
	if err := d.Set(key, value); err != nil {
		return refusal(failed)
	}
	e[path] = d.Bytes()
	return nil
}

func notProposed(id, status string) error {
	return refusal(fmt.Sprintf("knowledge: not a proposed document: %s (status: %s)", id, cmp.Or(status, "none")))
}

// Accept puts proposals in force. A stub is taken only while its source is a file of the commit,
// whose hash is recorded as the text that was approved.
func Accept(b Base, ids ...string) (Edits, error) {
	docs, err := judged(b, ids, "accept <id>...", func(id string, d document) error {
		if status := d.get("status"); status != "proposed" {
			return notProposed(id, status)
		}
		source := d.get("source")
		if source != "" && (sourceProblem(source) != "" || !b.Tree[source].Regular) {
			return refusal(fmt.Sprintf("knowledge accept: %s links %s, which is missing, invalid or not tracked by git with this exact case; fix the link or reject it", id, source))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := Edits{}
	for _, d := range docs {
		status := "active"
		if d.get("type") == "adr" {
			status = "accepted"
		}
		failed := "knowledge accept: could not write: " + d.get("id")
		if err := out.set(b, d.path, "status", status, failed); err != nil {
			return nil, err
		}
		if source := d.get("source"); source != "" {
			if err := out.set(b, d.path, "source_hash", b.blob(source), failed); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// Reject retires proposals, and drops the link of a stub in force whose source needs a decision.
// The second value is what to warn about.
func Reject(b Base, ids ...string) (Edits, []string, error) {
	docs, err := judged(b, ids, "reject <id>...", func(id string, d document) error {
		status := d.get("status")
		if status == "proposed" {
			return nil
		}
		if d.get("source") != "" && inForce(status) {
			if state := b.sourceState(d); state == "ok" {
				return refusal(fmt.Sprintf("knowledge: not a proposed document, nor a linked source that needs a decision: %s (status: %s, source: %s)", id, status, state))
			}
			return nil
		}
		return notProposed(id, status)
	})
	if err != nil {
		return nil, nil, err
	}
	out := Edits{}
	var warnings []string
	for _, d := range docs {
		if kind := d.get("type"); warnings == nil && (kind == "domain" || kind == "glossary" || kind == "rule") {
			warnings = []string{"a rejected domain pack keeps its domain's only slot; to revise a draft instead, edit it while it is still proposed"}
		}
		if err := out.set(b, d.path, "status", "rejected", "knowledge reject: could not write: "+d.get("id")); err != nil {
			return nil, nil, err
		}
	}
	return out, warnings, nil
}

// Supersede retires a document in favour of another of its own type.
func Supersede(b Base, oldID, newID string) (Edits, error) {
	if oldID == "" || newID == "" {
		return nil, refusal("usage: jig knowledge supersede <old-id> --by <new-id>")
	}
	no := func(format string, args ...any) (Edits, error) {
		return nil, refusal("knowledge supersede: " + fmt.Sprintf(format, args...))
	}
	if oldID == newID {
		return no("a document cannot supersede itself: %s", oldID)
	}
	old, err := byID(b, oldID)
	if err != nil {
		return nil, err
	}
	next, err := byID(b, newID)
	if err != nil {
		return nil, err
	}
	switch oldStatus, newStatus := old.get("status"), next.get("status"); {
	case old.get("type") != next.get("type"):
		return no("%s is type %s but %s is type %s; a document is replaced by one of its own type", oldID, old.get("type"), newID, next.get("type"))
	case oldStatus == "superseded":
		return no("%s is already superseded", oldID)
	case !inForce(oldStatus):
		return no("%s is %s; only an active or accepted document is superseded", oldID, oldStatus)
	case !inForce(newStatus):
		return no("%s is %s; the replacing document must be active or accepted (accept it first)", newID, newStatus)
	case next.get("supersedes") != "":
		return no("%s already supersedes %s; one document replaces one", newID, next.get("supersedes"))
	case old.get("supersedes") == newID:
		return no("%s already supersedes %s; that would be a cycle", oldID, newID)
	}
	out := Edits{}
	if err := out.set(b, old.path, "status", "superseded", "knowledge supersede: could not write: "+oldID); err != nil {
		return nil, err
	}
	if err := out.set(b, next.path, "supersedes", oldID, "knowledge supersede: could not write: "+newID); err != nil {
		return nil, err
	}
	return out, nil
}

var day = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// Reviewed stamps documents as reconciled with the code on a date, today when it is "". A stub
// records the hash of its source as it is now, which approves it.
func Reviewed(b Base, date string, ids ...string) (Edits, error) {
	const usage = "reviewed <id>... [--date YYYY-MM-DD]"
	date = cmp.Or(date, time.Now().Format(time.DateOnly))
	if len(ids) > 0 && !day.MatchString(date) {
		return nil, refusal("knowledge reviewed: invalid date '" + date + "' (expected YYYY-MM-DD)")
	}
	docs, err := judged(b, ids, usage, func(id string, d document) error {
		if source := d.get("source"); source != "" && !b.sourceReadable(source) {
			return refusal(fmt.Sprintf("knowledge reviewed: %s links %s, which is missing; fix the link or reject it", id, source))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := Edits{}
	for _, d := range docs {
		failed := "knowledge reviewed: failed to write " + d.path
		if source := d.get("source"); source != "" {
			if err := out.set(b, d.path, "source_hash", b.blob(source), failed); err != nil {
				return nil, err
			}
		}
		if err := out.set(b, d.path, "reviewed_at", date, failed); err != nil {
			return nil, err
		}
	}
	return out, nil
}
