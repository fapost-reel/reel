package jigformat

import "strings"

// SpecFiles is a specification as a commit holds it. A file it does not hold is nil, and Broken says
// why one that is there cannot be read.
type SpecFiles struct {
	ID            string
	Spec, Roadmap []byte
	Broken        string
}

// The head of a specification's spec.md, as `jig spec list` reads it.

// SpecTitle is the text of the first "# " heading, "" when there is none.
func SpecTitle(spec []byte) string {
	for _, line := range split(spec).awk() {
		if len(line) >= 2 && line[0] == '#' && strings.IndexByte(asciiBlanks, line[1]) >= 0 {
			return strings.Trim(line[1:], asciiBlanks)
		}
	}
	return ""
}

// SpecSummary is the paragraph that "Summary:" begins above the first section, joined by one space,
// "" when there is none or the template's placeholder stands there.
func SpecSummary(spec []byte) string {
	var out []string
	started, first := false, false
	for _, line := range split(spec).awk() {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "##") {
			break
		}
		if !started {
			if line, started = strings.CutPrefix(line, "Summary:"); !started {
				continue
			}
			first = true
		} else if strings.HasPrefix(line, "#") {
			break
		} else {
			first = false
		}
		if line = strings.Trim(line, asciiBlanks); line != "" {
			out = append(out, line)
		} else if !first {
			break
		}
	}
	s := strings.Join(out, " ")
	if inner, ok := strings.CutPrefix(s, "<"); ok {
		if inner, ok = strings.CutSuffix(inner, ">"); ok && !strings.ContainsAny(inner, "<>") {
			return ""
		}
	}
	return s
}
