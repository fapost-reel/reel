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
		// A check of a pull request may be named anything.
		if strings.HasPrefix(line, seenCheck) {
			continue
		}
		if name, ok := LeftName(line); ok {
			out = append(out, name)
		}
	}
	return out
}
