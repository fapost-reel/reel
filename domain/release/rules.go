package release

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

// Rules are the lines of a project's rules of a release that Reel reads. Number is the file that
// holds the number, "" where it is in the tag only; Notes the file of the notes, "" where none are
// kept; Tag what the rules say of the tag, "" where the project tags nothing.
type Rules struct{ Number, Notes, Tag string }

const (
	numberLine, notesLine, tagLine = "Number", "Notes", "Tag"
	onlyTag, noNotes, noTag        = "only in the tag", "none", "none"
)

// The form of a tag: what stands before X.Y.Z, and who makes it.
var tagForm = regexp.MustCompile(`^([^\s]*?)X\.Y\.Z by \S.*$`)

var ruleLine = regexp.MustCompile(`(?m)^(Number|Notes|Tag):(.*)$`)

// ReadRules reads the three lines of the text of the rules. Each has to stand in it once and be
// whole: what is missing, doubled or half written is said, never guessed.
func ReadRules(text []byte) (Rules, error) {
	said := map[string]string{}
	for _, m := range ruleLine.FindAllStringSubmatch(strings.ReplaceAll(string(text), "\r\n", "\n"), -1) {
		if _, twice := said[m[1]]; twice {
			return Rules{}, fmt.Errorf("the line %q stands twice", m[1]+":")
		}
		said[m[1]] = strings.TrimSpace(m[2])
	}
	for _, name := range []string{numberLine, notesLine, tagLine} {
		if said[name] == "" {
			return Rules{}, fmt.Errorf("there is no line %q with a value", name+":")
		}
	}
	out := Rules{Number: said[numberLine], Notes: said[notesLine], Tag: said[tagLine]}
	if out.Number == onlyTag {
		out.Number = ""
	}
	if out.Notes == noNotes {
		out.Notes = ""
	}
	if out.Tag == noTag {
		out.Tag = ""
	}
	return out, out.check()
}

// check refuses a path that is no file of the project's own, and a tag line that is half one.
func (r Rules) check() error {
	for _, name := range []string{r.Number, r.Notes} {
		if name != "" && !OwnFile(name) {
			return fmt.Errorf("%q is not a file of the project: a path relative to its top, outside .git and .ai", name)
		}
	}
	if r.Tag != "" && !tagForm.MatchString(r.Tag) {
		return fmt.Errorf("the line \"Tag:\" says %q: it is either a form with X.Y.Z and who makes it, such as \"vX.Y.Z by a person\", or \"none\"", r.Tag)
	}
	if r.Number == "" && r.Tag == "" {
		return errors.New("the number is in the tag only and the project tags nothing")
	}
	return nil
}

// OwnFile reports whether a path, as a person writes it, names a file a release may write in.
func OwnFile(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == '\\' || r == 0x7f }) {
		return false
	}
	for i, part := range strings.Split(name, "/") {
		// A Mac's disk takes .GIT for .git.
		if strings.EqualFold(part, ".git") || i == 0 && strings.EqualFold(part, ".ai") {
			return false
		}
	}
	return true
}

// Prefix is what the tags of the releases begin with, and whether the rules say it.
func (r Rules) Prefix() (string, bool) {
	m := tagForm.FindStringSubmatch(r.Tag)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// WriteRules is the knowledge document of the rules, as Reel found them in the project and a person chose
// among its answers: raises says what raises which part of the number, day is the day it is written.
func WriteRules(r Rules, raises, day string) ([]byte, error) {
	for _, value := range []string{r.Number, r.Notes, r.Tag} {
		if strings.ContainsAny(value, "\r\n") {
			return nil, errors.New("an answer of the rules is one line")
		}
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	raises = strings.TrimSpace(strings.ReplaceAll(raises, "\r\n", "\n"))
	if raises == "" {
		return nil, errors.New("say what raises which part of the number")
	}
	if ruleLine.MatchString(raises) {
		return nil, errors.New("a line of the words on the number may not begin with \"Number:\", \"Notes:\" or \"Tag:\"")
	}
	number, notes, tag := r.Number, r.Notes, r.Tag
	var paths strings.Builder
	for _, name := range []string{number, notes} {
		if name != "" {
			fmt.Fprintf(&paths, "\n  - %q", name)
		}
	}
	if paths.Len() == 0 {
		paths.WriteString(" []")
	}
	if number == "" {
		number = onlyTag
	}
	if notes == "" {
		notes = noNotes
	}
	if tag == "" {
		tag = noTag
	}
	return fmt.Appendf(nil, `---
id: convention-releases
type: convention
status: active
domains: []
paths:%s
summary: "How this project releases: where the number and the notes are, and who tags."
reviewed_at: %s
---
# How this project releases

Number: %s
Notes: %s
Tag: %s

%s

%s
`, paths.String(), day, number, notes, tag, raisesHead, raises), nil
}

// raisesHead stands over the words on what raises the number in a document of rules.
const raisesHead = "## What raises which part of the number"

// Raises is what a document of rules says raises which part of the number, "" where it says nothing.
func Raises(document []byte) string {
	_, said, _ := strings.Cut(string(document), raisesHead+"\n")
	said, _, _ = strings.Cut(said, "\n## ")
	return strings.TrimSpace(said)
}
