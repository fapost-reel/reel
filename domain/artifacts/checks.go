package artifacts

import (
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// ChecksOf is what the front matter of a verification says of the checks Reel ran for it: "passed",
// "failed", "blocked", or "none" where it knows no profile of the project and nothing passed, and ""
// for one that Reel ran no checks for.
func ChecksOf(content []byte) string {
	checks, _ := jigformat.ParseDocument(content).Get("checks")
	switch checks {
	case "passed", "failed", "blocked", "none":
		return checks
	}
	return ""
}

// redCheck is a line of a failed check, "<profile>: <check>: fail", blockedCheck that of a blocked one. A
// check may be named as a script of npm is, "test:unit".
var (
	redCheck     = regexp.MustCompile(`^[^:\s][^:]*: (?:[^:]|:\S)+: fail\b`)
	blockedCheck = regexp.MustCompile(`^[^:\s][^:]*: (?:[^:]|:\S)+: blocked\b`)
)

// RedChecks are the lines of the failed checks in the section of a verification that Reel writes.
func RedChecks(content []byte) []string { return checksOf(content, redCheck) }

// BlockedChecks are the lines of the blocked ones there.
func BlockedChecks(content []byte) []string { return checksOf(content, blockedCheck) }

func checksOf(content []byte, form *regexp.Regexp) (out []string) {
	for _, line := range section(content) {
		if form.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

// OldWords say in a line of a check that it was red without the change too: the change has nothing to repair there.
const OldWords = "red without the change too"

// OldRed are the lines of the checks that were red without the change too, in the section of a
// verification that Reel writes.
func OldRed(content []byte) []string { return checksOf(content, oldCheck) }

var oldCheck = regexp.MustCompile(`^[^:\s][^:]*: [^:]+: blocked \(` + OldWords + `: `)

// section are the lines of the section that Reel writes, but for the names it gives a row to copy: a check
// may be named anything.
func section(content []byte) []string {
	return slices.DeleteFunc(wholeSection(content), func(line string) bool {
		return strings.HasPrefix(line, seenCheck) || strings.HasPrefix(line, leftAs) || strings.HasPrefix(line, couldNotRun)
	})
}

func wholeSection(content []byte) (out []string) {
	_, after, found := strings.Cut("\n"+string(content), "\n## Checks run by Reel\n")
	if !found {
		return nil
	}
	for line := range strings.SplitSeq(after, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		out = append(out, line)
	}
	return out
}
