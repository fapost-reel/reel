package knowledge

import (
	"maps"
	"slices"
)

// Glob is one "paths" glob of a document with the files of the commit it matches.
type Glob struct {
	Pattern string
	Files   []string
}

// Binds says which files each glob of a document matches, by the rule the stages go by.
func Binds(b Base, path string) []Glob {
	f, _, _ := b.frontmatter(path)
	files := slices.Sorted(maps.Keys(b.Tree))
	var out []Glob
	for _, pattern := range f.list("paths") {
		g := Glob{Pattern: pattern}
		for _, file := range files {
			if globMatch(pattern, file) {
				g.Files = append(g.Files, file)
			}
		}
		out = append(out, g)
	}
	return out
}
