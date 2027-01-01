package knowledge

import (
	"maps"
	"slices"
	"strings"
)

const folder = ".ai/knowledge/"

// Unrelated are the documents whose binding alone was changed, and not for the files of the change:
// nothing but "paths", and the day of the review that goes with it, and no glob that came or went
// matches a file of the change outside the knowledge. A change of documents alone has none, since
// the documents are what it is for.
//
// It is what a person is asked to look at and never what is left out by itself: that a document was
// rebound for a reason of its own cannot be read from it.
func Unrelated(before, after Base, changed []string) []string {
	code := slices.DeleteFunc(slices.Clone(changed), func(f string) bool { return strings.HasPrefix(f, folder) })
	if len(code) == 0 {
		return nil
	}
	var out []string
	for _, p := range slices.Sorted(maps.Keys(after.Docs)) {
		was, ok := before.Docs[p]
		if !ok || unbound(was) != unbound(after.Docs[p]) {
			continue
		}
		old, _, _ := before.frontmatter(p)
		now, _, _ := after.frontmatter(p)
		moved := slices.Concat(less(old.list("paths"), now.list("paths")), less(now.list("paths"), old.list("paths")))
		if len(moved) > 0 && !slices.ContainsFunc(moved, func(glob string) bool { return matchesAny(glob, code) }) {
			out = append(out, p)
		}
	}
	return out
}

// less are the items of a that b does not have.
func less(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(s string) bool { return slices.Contains(b, s) })
}

// unbound is the text of a document without the fields a change of its binding writes.
func unbound(text []byte) string {
	var out strings.Builder
	lines := strings.SplitAfter(string(text), "\n")
	inside, skip := len(lines) > 1 && strings.TrimRight(lines[0], "\r\n") == "---", false
	for i, line := range lines {
		if inside && i > 0 {
			if strings.TrimRight(line, "\r\n") == "---" {
				inside = false
			} else if !skip || !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "-") {
				// An item of a list is skipped with its field.
				skip = strings.HasPrefix(line, "paths:") || strings.HasPrefix(line, "reviewed_at:")
			}
		}
		if !inside || !skip {
			out.WriteString(line)
		}
	}
	return out.String()
}
