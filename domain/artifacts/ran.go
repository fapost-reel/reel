package artifacts

import (
	"regexp"
	"slices"
	"strings"
)

var (
	passedLine = regexp.MustCompile(`^[^:\s][^:]*: .+: pass( \(.*\))?$`)
	// notRunLine is of a profile that Reel does not run.
	notRunLine = regexp.MustCompile(`^([^:\s][^:]*): checks: skip \(Reel does not run this profile\b`)
	// noNeedLine is of a check that the scope left out, whatever for.
	noNeedLine = regexp.MustCompile(`^[^:\s][^:]*: .+: skip \(scope: `)
)

// notOfTheProject are what a line of the section begins with that is of no check of the project: a
// script of a gate, a test that was proved, and the state of the tree.
var notOfTheProject = []string{"hooks.", "risk test: ", "bug test: ", "tree: "}

// RanHere is what the section of a verification that Reel writes shows of the project's own checks. ran
// says that one passed, now or in the green run that is carried, or that the change gave them nothing to
// do; a set left to CI and a check that a layer dropped were not run. without are the profiles that Reel
// does not run. Whether Reel wrote the section is the caller's to know.
func RanHere(content []byte) (ran bool, without []string) {
	passed, noNeed, unrun := false, false, false
	for _, line := range section(content) {
		if slices.ContainsFunc(notOfTheProject, func(of string) bool { return strings.HasPrefix(line, of) }) {
			continue
		}
		_, left := LeftName(line)
		switch m := notRunLine.FindStringSubmatch(line); {
		case m != nil:
			if !slices.Contains(without, m[1]) {
				without = append(without, m[1])
			}
		case left:
			unrun = true
		case strings.HasPrefix(line, "verify: no check reads what changed: "), strings.HasPrefix(line, "verify: carried the green run of "),
			passedLine.MatchString(line):
			passed = true
		case noNeedLine.MatchString(line):
			if strings.Contains(line, "full set left to CI") || strings.Contains(line, ": skip (scope: dropped by ") {
				unrun = true
			} else {
				noNeed = true
			}
		}
	}
	return passed || noNeed && !unrun, without
}
