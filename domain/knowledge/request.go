package knowledge

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"
)

// Given is a document a stage was handed whole.
type Given struct{ Object, Path, Reason string }

// Request renders what a stage is told of its context, and names what it is handed whole: the
// global and the required documents as they are, a line for each on offer, and one with its
// paths for each other document in force that names files.
func Request(b Base, c Context) ([]byte, []Given) {
	var out bytes.Buffer
	var given []Given
	named := map[string]bool{}
	whole := func(shown, doc, reason string) {
		named[doc] = true
		content, ok := b.Docs[shown]
		if doc != shown {
			content, ok = b.Sources[path.Clean(shown)], true
		}
		if !ok {
			return
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(content), "\ufeff"), "\r\n", "\n")
		fmt.Fprintf(&out, "## File: %s\n\n%s\n\n", shown, strings.TrimRight(text, "\n"))
		given = append(given, Given{Object: b.Tree[path.Clean(shown)].Object, Path: shown, Reason: reason})
	}
	for _, p := range c.Global {
		whole(p, p, "global")
	}
	for _, r := range c.Required {
		whole(r.Path, r.Doc, r.Reason)
	}
	section := func(title, say string, lines []string) {
		if len(lines) > 0 {
			fmt.Fprintf(&out, "## %s\n\n%s\n\n%s\n\n", title, say, strings.Join(lines, "\n"))
		}
	}
	var offered []string
	for _, e := range c.Catalog {
		named[e.Doc] = true
		offered = append(offered, fmt.Sprintf("- `%s` (%s): %s", e.Path, e.ID, e.Summary))
	}
	section("Documents on offer", "Not chosen for this stage. Read one when what it says it is about applies.", offered)

	var others []string
	for _, p := range documents(b) {
		if named[p] {
			continue
		}
		f, ok, _ := b.frontmatter(p)
		globs := f.list("paths")
		if !ok || !inForce(f.get("status")) || f.get("load") == "stage" || len(globs) == 0 {
			continue
		}
		shown, summary := b.shown(chosen{p, f})
		others = append(others, fmt.Sprintf("- `%s` (%s): %s Paths: `%s`", shown, f.get("type"), summary, strings.Join(globs, "`, `")))
	}
	slices.Sort(others)
	section("Other documents", "Read each one whose paths match a file you rely on or change.", others)
	section("Warnings", "These documents could not be read as they are written.", c.Warnings)
	return out.Bytes(), given
}
