package jigformat

import (
	"regexp"
	"strings"
)

// A task built on the epic of a specification stands on that epic in the queue, not on the top
// level. Jig reads this off two lines: "Spec: .ai/specs/<id>/" in the task's brief and "Epic:
// <branch>" in the specification's roadmap. Both are read here as its queue commands read them.

// space is a blank as Jig's patterns take it.
const space = `[ \t\n\v\f\r]`

var (
	specLine = regexp.MustCompile(`^Spec: \.ai/specs/([A-Za-z0-9._-]+)/(` + space + `+(?:—|-|--)` + space + `+Phase` + space + `+[0-9]+)?` + space + `*$`)
	epicLine = regexp.MustCompile(`^Epic:` + space + `+([^ \t\n\v\f\r]+)(` + space + `+(?:—|-|--)` + space + `+finished)?` + space + `*$`)
)

// SpecLink is the specification a task's brief names, "" when it names none. conflict says that it
// names more than one.
func SpecLink(brief []byte) (id string, conflict bool) {
	for line := range strings.SplitSeq(string(brief), "\n") {
		m := specLine.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(m[1], ".") || strings.HasPrefix(m[1], "-") {
			continue
		}
		if id != "" && id != m[1] {
			return "", true
		}
		id = m[1]
	}
	return id, false
}

// DeclaredEpic reports whether a roadmap declares an epic, and whether that one is still open.
// conflict says that it declares more than one.
func DeclaredEpic(roadmap []byte) (declared, open, conflict bool) {
	var found string
	for line := range strings.SplitSeq(string(roadmap), "\n") {
		m := epicLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		epic := m[1] + " open"
		if m[2] != "" {
			epic = m[1] + " finished"
		}
		if found != "" && found != epic {
			return true, false, true
		}
		found = epic
	}
	return found != "", strings.HasSuffix(found, " open"), false
}

// OpenEpic reports whether a roadmap declares an epic that is not finished. conflict says that it
// declares more than one.
func OpenEpic(roadmap []byte) (open, conflict bool) {
	_, open, conflict = DeclaredEpic(roadmap)
	return open, conflict
}
