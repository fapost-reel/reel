package artifacts

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var documentID = regexp.MustCompile(`^[a-z0-9-]+$`)

// ParseReplaced reads the lines "- <old-id> | <new-id>" of the section Supersedes of a knowledge
// report. A line that means to name one and is not in the form is an error: passed over in
// silence, the replacement would not be made.
func ParseReplaced(summary string) ([][2]string, error) {
	lines, _ := under(markdown(summary), "supersedes")
	var out [][2]string
	for _, l := range lines {
		line := strings.TrimSpace(l.text)
		if l.fenced || bare(line) == line && !strings.Contains(line, "|") || noneWord.MatchString(line) {
			continue
		}
		rest, listed := item(line)
		old, next, ok := strings.Cut(rest, "|")
		pair := [2]string{unmarked(old), unmarked(next)}
		if !listed || !ok || !documentID.MatchString(pair[0]) || !documentID.MatchString(pair[1]) {
			return nil, fmt.Errorf("artifacts: a line of the section Supersedes is not \"- <old-id> | <new-id>\": %q", line)
		}
		if !slices.Contains(out, pair) {
			out = append(out, pair)
		}
	}
	return out, nil
}
