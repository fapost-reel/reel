package artifacts

import (
	"regexp"
	"strings"
)

var (
	// leftLine is a check that was left to CI, "<profile>: <check>: left to CI (<note>)"; a note may
	// begin with the packages it holds for.
	leftLine = regexp.MustCompile(`^([^:\s][^:]*: .+?): left to CI \((?:(packages [^:]+):)?`)
	// unprovedLine is a test of the evidence that the sandbox refused and nobody will prove.
	unprovedLine = regexp.MustCompile(`^((?:risk|bug) test: .+?): skip \(not proved: .*the sandbox refused it, left to CI`)
)

// MacUnchecked is said wherever something was left to CI.
const MacUnchecked = "If CI does not run on macOS, nobody checked the tests that are for macOS alone."

// MacOnlyNote begins a line that Reel writes under its results for a package that was left unrun and has
// tests built for macOS alone.
const MacOnlyNote = "Built for macOS only, not run here: "

// MacOnly are the packages with their tests that the section of a verification that Reel writes names as
// built for macOS alone and not run.
func MacOnly(content []byte) (out []string) {
	for _, line := range section(content) {
		if rest, ok := strings.CutPrefix(line, MacOnlyNote); ok {
			out = append(out, rest)
		}
	}
	return out
}

// LeftName is what a result line of the checks says was left to CI, by its name alone.
func LeftName(line string) (string, bool) {
	if m := leftLine.FindStringSubmatch(line); m != nil {
		if m[2] != "" {
			return m[1] + ", " + m[2], true
		}
		return m[1], true
	}
	if m := unprovedLine.FindStringSubmatch(line); m != nil {
		return m[1], true
	}
	return "", false
}

// LeftToCI are the names of what the section of a verification that Reel writes says was left to CI.
func LeftToCI(content []byte) (out []string) {
	for _, line := range section(content) {
		if name, ok := LeftName(line); ok {
			out = append(out, name)
		}
	}
	return out
}
