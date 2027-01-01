package artifacts

import "strings"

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
