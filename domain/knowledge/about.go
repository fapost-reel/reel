package knowledge

import (
	"cmp"
	"path"
	"strings"
)

// Card is what a person is told of a document beside its text.
type Card struct {
	ID, Type, Title string
	Domains         []string
	// Replaces is the document this one supersedes, "" for none.
	Replaces string
	// Named says that the id finds this very document: a decision names a document by its id.
	Named bool
}

// About is the card of the document at p. Its title is the first heading of the text, else its id,
// else the name of its file.
func About(b Base, p string) Card {
	d := load(b, p)
	f, _, _ := b.frontmatter(p)
	out := Card{ID: d.get("id"), Type: d.get("type"), Domains: f.list("domains"), Replaces: d.get("supersedes")}
	if out.ID != "" {
		found, err := byID(b, out.ID)
		out.Named = err == nil && found.path == p
	}
	out.Title = cmp.Or(heading(b.Docs[p]), out.ID, path.Base(p))
	return out
}

// Source is the file the document at p links, "" for none.
func Source(b Base, p string) string { return load(b, p).get("source") }

// heading is the first "# " line outside the front matter and code fences.
func heading(text []byte) string {
	lines := strings.Split(string(text), "\n")
	front := strings.TrimSuffix(lines[0], "\r") == "---"
	if front {
		lines = lines[1:]
	}
	fence := ""
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		switch mark := strings.TrimLeft(line, " "); {
		case front:
			front = line != "---"
		case fence != "":
			if strings.HasPrefix(mark, fence) {
				fence = ""
			}
		case strings.HasPrefix(mark, "```"), strings.HasPrefix(mark, "~~~"):
			fence = mark[:3]
		default:
			if title, ok := strings.CutPrefix(line, "# "); ok && strings.TrimSpace(title) != "" {
				return strings.TrimSpace(title)
			}
		}
	}
	return ""
}
