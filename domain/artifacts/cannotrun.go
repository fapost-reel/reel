package artifacts

import (
	"strconv"
	"strings"
)

// couldNotRun begins a line of Reel's section that names what could not run here: Reel's own word, on which
// a row `unproven` may rest.
const couldNotRun = "could not run here: "

// CannotRunLines is what Reel's section says of what could not run here. A name a row cannot hold as it is,
// is left out.
func CannotRunLines(names []string) string {
	var lines []string
	for _, name := range names {
		if name != "" && !strings.ContainsAny(name, "\r\n|") && nameOf(name) == name {
			lines = append(lines, couldNotRun+name)
		}
	}
	return strings.Join(lines, "\n")
}

// NotOfCannotRun is a text with each line that reads as one of these quoted, so that no name in it passes
// for Reel's word.
func NotOfCannotRun(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, couldNotRun) {
			lines[i] = strconv.Quote(l)
		}
	}
	return strings.Join(lines, "\n")
}

// CannotRun are the names that Reel's section gives as what could not run here. The output of checks is set
// in there, so no line of it counts.
func CannotRun(content []byte) (out []string) {
	for _, line := range wholeSection(content) {
		if name, ok := strings.CutPrefix(line, couldNotRun); ok {
			out = append(out, name)
		}
	}
	return out
}
