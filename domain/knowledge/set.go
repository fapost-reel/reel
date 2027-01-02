package knowledge

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Verdict is what a person decides about a document.
type Verdict string

const (
	Accepted Verdict = "accept"
	Rejected Verdict = "reject"
	Looked   Verdict = "reviewed"
	// Edited gives a document in force another text under its front matter.
	Edited Verdict = "edit"
)

// Decision is one verdict of a person, on the document as it was shown to them.
type Decision struct {
	Verdict  Verdict
	ID, Path string
	// Shown is the fingerprint of what was on the screen, as Shown gives it.
	Shown string
	// Again is the earlier set that the person asks to pass over, which decided it, "" for none. It is asked of
	// a sending and is in no record.
	Again string
	// Text is the new text of an edit. A record keeps it in the file of the set alone.
	Text string
}

// Name is what the document is called: its id, or its file for one that has none.
func (d Decision) Name() string { return cmp.Or(d.ID, strings.TrimPrefix(d.Path, ".ai/knowledge/")) }

// Shown names what a person is shown of a document: its bytes and the hash of the file it links, as
// both readers of the link have it. It is "" for a document that is not there.
func Shown(b Base, p string) string {
	content, ok := b.Docs[p]
	if !ok {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(content), content)
	d := load(b, p)
	for _, source := range []string{read(b, d, "source"), d.get("source")} {
		if source != "" {
			fmt.Fprintf(h, " %q %s", source, b.blob(source))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Decide judges a whole set as Jig's "knowledge decide" does and gives the files it changes. One
// refusal refuses all of it. date is the day a document is marked as looked at. An edit is Reel's own:
// Jig has people change the file.
func Decide(b Base, date string, decisions ...Decision) (Edits, error) {
	if len(decisions) == 0 {
		return nil, refusal("usage: jig knowledge decide: give at least one decision")
	}
	out := Edits{}
	ids := map[Verdict][]string{}
	given := map[string]bool{}
	for _, d := range decisions {
		if given[d.Name()] {
			return nil, refusal("knowledge decide: " + d.Name() + " is given twice; decide each document once")
		}
		given[d.Name()] = true
		if d.Verdict == Edited {
			content, err := edit(b, date, d)
			if err != nil {
				return nil, err
			}
			out[d.Path] = content
			continue
		}
		now, err := byID(b, d.ID)
		if err != nil {
			return nil, err
		}
		if now.path != d.Path {
			return nil, refusal(fmt.Sprintf("knowledge decide: %s is %s now and no longer %s", d.ID, now.path, d.Path))
		}
		switch d.Verdict {
		case Accepted, Rejected:
		case Looked:
			// Jig stamps any document. Reel merges by itself, so only a link that waits for a person.
			if now.get("source") == "" || !inForce(now.get("status")) || b.sourceState(now) == "ok" {
				return nil, refusal("knowledge decide: " + d.ID + " is no linked document in force whose file waits for a look")
			}
		default:
			return nil, refusal("knowledge decide: " + d.ID + " has no verdict")
		}
		if f, _, _ := b.frontmatter(now.path); d.Verdict != Rejected && f.get("source") != now.get("source") {
			return nil, refusal(fmt.Sprintf("knowledge decide: %s names the file it links in a way that is read differently by Jig and by a stage; write it as \"source: %s\" first",
				d.ID, cmp.Or(f.get("source"), now.get("source"))))
		}
		ids[d.Verdict] = append(ids[d.Verdict], d.ID)
	}
	if len(ids[Accepted]) > 0 {
		edits, err := Accept(b, ids[Accepted]...)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, edits)
	}
	if len(ids[Rejected]) > 0 {
		edits, _, err := Reject(b, ids[Rejected]...)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, edits)
	}
	if len(ids[Looked]) > 0 {
		edits, err := Reviewed(b, date, ids[Looked]...)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, edits)
	}
	return out, nil
}

// With is the base as it would be with the edits written. b is left as it is.
func (b Base) With(e Edits) Base {
	b.Docs = maps.Clone(b.Docs)
	maps.Copy(b.Docs, e)
	return b
}

// inactiveStatus is where the check says how a required document is inactive.
var inactiveStatus = regexp.MustCompile(` \(status: [^()]*\)$`)

// Broken is what a set of decisions would break in the documents in force: a failure of the check
// that was not there before, and every failure of a document that comes into force, which has to be
// whole. A proposal or a rejected document is nobody's concern.
func Broken(before, after Base, requireFrontmatter bool) []string {
	force := func(b Base, p string) bool {
		if slices.Contains(globals, p) {
			return true
		}
		return inForce(read(b, load(b, p), "status"))
	}
	old := Check(before, requireFrontmatter)
	// What was wrong with a document that comes into force is not held against it as a proposal.
	old = slices.DeleteFunc(old, func(f Finding) bool { return !force(before, f.Path) })
	var out []string
	now := Check(after, requireFrontmatter)
	// A document that required an inactive one still does, whichever way that one is inactive now.
	for _, all := range [][]Finding{old, now} {
		for i := range all {
			all[i].Message = inactiveStatus.ReplaceAllString(all[i].Message, "")
		}
	}
	for _, f := range arisen(old, now) {
		if force(after, f.Path) {
			out = append(out, f.Path+": "+f.Message)
		}
	}
	if _, err := Resolve(after, Selectors{}); err != nil {
		if _, was := Resolve(before, Selectors{}); was == nil {
			words, _, _ := strings.Cut(err.Error(), "; run: ")
			out = append(out, words)
		}
	}
	return out
}

// ApprovedHash is the hash of the linked file as the document records that it was approved, "" when
// it records none.
func ApprovedHash(b Base, p string) string {
	if _, ok := b.Docs[p]; !ok {
		return ""
	}
	return read(b, load(b, p), "source_hash")
}
