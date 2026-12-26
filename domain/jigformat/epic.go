package jigformat

import (
	"regexp"
	"strconv"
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

// Epic is what a roadmap declares of its epic: "open", "finished", or "" when it declares none.
// conflict says that it declares more than one.
func Epic(roadmap []byte) (state string, conflict bool) {
	var branch string
	for line := range strings.SplitSeq(string(roadmap), "\n") {
		m := epicLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		declared := "open"
		if m[2] != "" {
			declared = "finished"
		}
		if state != "" && (branch != m[1] || state != declared) {
			return "", true
		}
		branch, state = m[1], declared
	}
	return state, false
}

var roadmapPath = regexp.MustCompile(`^\.ai/specs/[A-Za-z0-9][A-Za-z0-9._-]*/roadmap\.md$`)

// RoadmapPath is where the roadmap of a specification stands in its project, and IsRoadmapPath
// reports such a path, of a specification with an id of Jig's grammar.
func RoadmapPath(spec string) string { return ".ai/specs/" + spec + "/roadmap.md" }

func IsRoadmapPath(path string) bool { return roadmapPath.MatchString(path) }

var specFilePath = regexp.MustCompile(`^\.ai/specs/([A-Za-z0-9][A-Za-z0-9._-]*)/(spec|roadmap)\.md$`)

// SpecOfPath is the specification whose spec.md or roadmap.md a path is, "" for any other path.
func SpecOfPath(path string) string {
	if m := specFilePath.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return ""
}

// SpecValue is what a brief's "Spec:" line says of a task of a phase of a specification, -1 for one
// outside a phase, as `jig spec item file` writes it.
func SpecValue(spec string, phase int) string {
	value := ".ai/specs/" + spec + "/"
	if phase >= 0 {
		value += " — Phase " + strconv.Itoa(phase)
	}
	return value
}
