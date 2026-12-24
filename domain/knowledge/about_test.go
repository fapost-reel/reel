package knowledge_test

import (
	"reflect"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// The title is the first heading of the text, outside front matter and code; a domain is read as the
// choice of documents reads it, and only the document its id finds is named by it.
func TestWhatIsSaidOfADocument(t *testing.T) {
	doc := func(front, body string) []byte { return []byte("---\n" + front + "\n---\n" + body) }
	b := knowledge.Base{Docs: map[string][]byte{
		".ai/knowledge/adr/1.md": doc("id: adr-1\ntype: adr\nstatus: proposed\ndomains:\n  - pay\n  - cart\nsupersedes: adr-0",
			"```sh\n# not this\n```\n## Nor this\n# A basket stays\n# Nor the next\n"),
		".ai/knowledge/features/a.md": doc("# a comment of the front matter\nid: a\ntype: feature", "no heading\n~~~\n# code\n~~~\n"),
		".ai/knowledge/features/b.md": doc("id: a\ntype: feature", "# Second\n"),
		".ai/knowledge/features/c.md": doc("type: feature", ""),
		".ai/knowledge/features/d.md": []byte("# Bare\r\n"),
	}}
	for path, want := range map[string]knowledge.Card{
		".ai/knowledge/adr/1.md":      {ID: "adr-1", Type: "adr", Title: "A basket stays", Domains: []string{"pay", "cart"}, Replaces: "adr-0", Named: true},
		".ai/knowledge/features/a.md": {ID: "a", Type: "feature", Title: "a", Named: true},
		".ai/knowledge/features/b.md": {ID: "a", Type: "feature", Title: "Second"},
		// No id finds no document, not even the first that declares none.
		".ai/knowledge/features/c.md": {Type: "feature", Title: "c.md"},
		".ai/knowledge/features/d.md": {Title: "Bare"},
	} {
		if got := knowledge.About(b, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", path, got, want)
		}
	}
}
