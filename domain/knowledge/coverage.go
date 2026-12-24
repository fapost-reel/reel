package knowledge

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// Coverage is how well "paths" describe the code, in the lines of Jig's "knowledge paths": the
// folders of those files that no document claims, and the globs that claim nothing of the commit.
func Coverage(b Base, files []string) []string {
	var globs, unmatched []string
	for _, p := range slices.Sorted(maps.Keys(b.Docs)) {
		d := load(b, p)
		if !d.closed {
			continue
		}
		for _, glob := range d.list("paths") {
			if glob == "" {
				continue
			}
			globs = append(globs, glob)
			if !matchesTree(glob, b.Tree) {
				unmatched = append(unmatched, fmt.Sprintf("unmatched: %s  (%s)", p, glob))
			}
		}
	}
	if len(b.Docs) == 0 {
		return nil
	}
	uncovered := map[string]int{}
	seen := slices.Clone(files)
	slices.Sort(seen)
	for _, file := range slices.Compact(seen) {
		_, there := b.Tree[file]
		if !there || strings.HasPrefix(file, ".ai/") || slices.ContainsFunc(globs, func(g string) bool { return globMatch(g, file) }) {
			continue
		}
		uncovered[path.Dir(file)+"/"]++
	}
	var out []string
	for _, dir := range slices.Sorted(maps.Keys(uncovered)) {
		word := "files"
		if uncovered[dir] == 1 {
			word = "file"
		}
		out = append(out, fmt.Sprintf("uncovered: %s  (%d %s)", dir, uncovered[dir], word))
	}
	return append(out, unmatched...)
}
