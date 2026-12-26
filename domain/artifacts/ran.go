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

// OnlyDocuments is the note of a report whose change was of documents alone and gave no check anything to
// do. Without it a check that the scope left out may be of code that nothing looked at: a map may leave
// code to CI, and no check may know it.
const OnlyDocuments = "Only documents changed, and they gave the checks nothing to do."

// notOfTheProject are what a line of the section begins with that is of no check of the project: a
// script of a gate, a test that was proved, the state of the tree, and the profile that checks nothing.
var notOfTheProject = []string{"hooks.", "risk test: ", "bug test: ", "tree: ", "generic: "}

// RanHere is what the section of a verification that Reel writes shows of the project's own checks. ran
// says that one passed, now or in the green run that is carried, or that a change of documents alone gave
// them nothing to do. without are the profiles that Reel does not run. Whether Reel wrote the section is
// the caller's to know.
func RanHere(content []byte) (ran bool, without []string) {
	all := section(content)
	passed, noNeed, unrun := false, false, false
	for _, line := range results(all) {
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
	return passed || noNeed && !unrun && slices.Contains(all, OnlyDocuments), without
}

// results are the lines of the checks, which stand first in the section up to a blank line. What follows
// names files of the change, and no name is to pass for a result.
func results(section []string) []string {
	for len(section) > 0 && section[0] == "" {
		section = section[1:]
	}
	if end := slices.Index(section, ""); end >= 0 {
		return section[:end]
	}
	return section
}
