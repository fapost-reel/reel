package artifacts

import (
	"regexp"
	"slices"
	"strings"
)

var (
	// failedLine is a runner's line of output that names what failed, as Reel sets it in: go and
	// jest and vitest write FAIL before the name, pytest FAILED.
	failedLine = regexp.MustCompile(`^    \s*FAIL(?:ED)?\s+(\S+)`)
	// cutOutput is what stands where lines of an output were dropped.
	cutOutput = regexp.MustCompile(`^    \[(\d+ bytes|a line over the size limit was) left out\]`)
	// unjudged is a result line that names packages a runner calls failed and Reel does not.
	unjudged = regexp.MustCompile(`: (?:left to CI|blocked) \(.*\bpackages ([^:()]+?)( and \d+ more)?[:)]`)
	// oldName is a package an old red names, before its test. oldCut is the end of a line that does not name them all.
	oldName = regexp.MustCompile(`(?:too: |; )(\S+) Test[^\s:]*: `)
	oldCut  = regexp.MustCompile(`(?: and \d+ more|…)\)$`)
	colors  = regexp.MustCompile(`\x1b\[[\d;]*m`)
)

// FailedNames are the packages, files and tests that the output quoted in a verification calls
// failed, in the order written. more says that there may be others: the output was cut. A line that
// sets packages aside and names only some of them leaves no name sure: the others print FAIL too.
// The names are a runner's words, and so are read from the section of Reel alone.
func FailedNames(content []byte) (names []string, more bool) {
	aside, all := setAside(content)
	if !all {
		return nil, true
	}
	return failedBut(aside, content)
}

// FailedOrAside is FailedNames for comparing two verifications of one tree. It holds the packages set aside that
// no line names too: they print FAIL both times, so a new name is still one more that failed.
func FailedOrAside(content []byte) (names []string, cut bool) {
	aside, _ := setAside(content)
	return failedBut(aside, content)
}

// setAside are the packages that a runner calls failed and Reel does not. all is false where the lines name only some.
func setAside(content []byte) (aside []string, all bool) {
	all = true
	for _, line := range section(content) {
		if m := unjudged.FindStringSubmatch(line); m != nil {
			all = all && m[2] == ""
			aside = append(aside, strings.Fields(m[1])...)
		}
	}
	for _, line := range OldRed(content) {
		all = all && !oldCut.MatchString(line)
		for _, m := range oldName.FindAllStringSubmatch(line, -1) {
			aside = append(aside, m[1])
		}
	}
	return aside, all
}

func failedBut(aside []string, content []byte) (names []string, more bool) {
	for _, line := range section(content) {
		line = colors.ReplaceAllString(line, "")
		more = more || cutOutput.MatchString(line)
		m := failedLine.FindStringSubmatch(line)
		// A word of a summary, such as "(failures=2)", is no name.
		if m == nil || !strings.ContainsAny(m[1], "/.") || slices.Contains(aside, m[1]) || slices.Contains(names, m[1]) {
			continue
		}
		names = append(names, m[1])
	}
	return names, more
}
