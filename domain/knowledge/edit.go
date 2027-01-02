package knowledge

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// EditOf is the edit a set of decisions is: an edit goes alone.
func EditOf(decisions []Decision) (Decision, bool) {
	i := slices.IndexFunc(decisions, func(d Decision) bool { return d.Verdict == Edited })
	if i < 0 {
		return Decision{}, false
	}
	return decisions[i], true
}

// Head is the front matter of a document with the line that closes it, empty for a document without.
// What follows it is the text a person edits.
func Head(content []byte) []byte {
	d := jigformat.ParseDocument(content)
	if !d.HasFrontmatter() {
		return nil
	}
	return content[:len(content)-len(d.Body())]
}

// Editable says why a person cannot edit the text of the document at p here, nil when they can.
func Editable(b Base, p string) error {
	content, there := b.Docs[p]
	d := load(b, p)
	if !there || !slices.Contains(globals, p) && !(d.closed && inForce(d.get("status"))) {
		return refusal("it is not in force, and only a document in force is edited here")
	}
	const elsewhere = ": edit the file in your project"
	if source := cmp.Or(read(b, d, "source"), d.get("source")); source != "" {
		return refusal("its text is in the file it links, " + source + ": edit that one in your project")
	}
	switch head := Head(content); {
	case !utf8.Valid(content) || !utf8.ValidString(p):
		return refusal("it is not UTF-8 text, so the page cannot show it word for word" + elsewhere)
	// The field of a page gives every line break back as a line feed.
	case bytes.ContainsRune(content, '\r'):
		return refusal("its lines end with a carriage return, which the page would lose" + elsewhere)
	case len(head) > 0 && !bytes.HasSuffix(head, []byte("\n")):
		return refusal("its front matter ends without a line break, so no text can stand under it" + elsewhere)
	}
	return nil
}

// edit is the document of d with the new text under its front matter, which stays as it is but for the
// day of the look. A document is found by its path: a global one has no id.
func edit(b Base, date string, d Decision) ([]byte, error) {
	refuse := func(format string, args ...any) ([]byte, error) {
		return nil, refusal("knowledge decide: " + fmt.Sprintf(format, args...))
	}
	if err := Editable(b, d.Path); err != nil {
		return refuse("%s cannot be edited: %s", d.Name(), err)
	}
	if has := load(b, d.Path).get("id"); has != d.ID {
		return refuse("%s has the id %q now and no longer %q", d.Path, has, d.ID)
	}
	was := b.Docs[d.Path]
	head := Head(was)
	now := append(slices.Clone(head), d.Text...)
	switch {
	case strings.TrimSpace(d.Text) == "":
		return refuse("%s would have no text", d.Name())
	case !utf8.ValidString(d.Text):
		return refuse("the new text of %s is not UTF-8", d.Name())
	case strings.Contains(d.Text, "\r"):
		return refuse("the new text of %s has a carriage return in its lines", d.Name())
	case bytes.Equal(now, was):
		return refuse("the new text of %s is the same as it has now", d.Name())
	// A global document begins with its text, and "---" there would begin a front matter.
	case !bytes.Equal(Head(now), head):
		return refuse("the new text of %s begins with what would be read as front matter: begin it with another line than “---”", d.Name())
	case len(head) == 0:
		return now, nil
	}
	out := Edits{d.Path: now}
	err := out.set(b, d.Path, "reviewed_at", date, "knowledge decide: could not write the day of the look into "+d.Name())
	return out[d.Path], err
}
