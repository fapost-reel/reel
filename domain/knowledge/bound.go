package knowledge

import (
	"slices"
)

// Bound are the documents that bind a change of the files, by their path: what Jig's receipt pins,
// as "jig context --no-task --files --domains --format paths" lists them. The global ones there are,
// and each in force whose paths match a file or whose domain is one of those given; one loaded by a
// stage alone never. A stub stands for its source.
func Bound(b Base, files, domains []string) ([]string, error) {
	var out []string
	for _, global := range globals {
		if _, ok := b.Docs[global]; ok {
			out = append(out, global)
		}
	}
	for _, p := range documents(b) {
		f, ok, _ := b.frontmatter(p)
		if !ok || f.get("load") == "stage" || !inForce(f.get("status")) {
			continue
		}
		if !slices.ContainsFunc(f.list("paths"), func(glob string) bool { return matchesAny(glob, files) }) &&
			!slices.ContainsFunc(f.list("domains"), func(d string) bool { return slices.Contains(domains, d) }) {
			continue
		}
		if source := f.get("source"); source != "" {
			if !b.sourceReadable(source) {
				return nil, refusal("context: " + p + " is selected but its source " + source + " is missing; fix the link or reject the stub")
			}
			p = source
		}
		out = append(out, p)
	}
	return out, nil
}
