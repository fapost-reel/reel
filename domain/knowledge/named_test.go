package knowledge_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

func TestAPathATextNamesIsFound(t *testing.T) {
	tree := map[string]knowledge.File{}
	for _, path := range []string{"domain/nodes/engine.go", "domain/nodes/ports.go", "go.mod", ".github/workflows/ci.yml",
		"web/[id]/page.tsx", "docs/a b.md", "Makefile", "read/write.go"} {
		tree[path] = knowledge.File{Regular: true}
	}
	for text, want := range map[string][]string{
		"Change `domain/nodes/engine.go`, then go.mod.":                 {"domain/nodes/engine.go", "go.mod"},
		"see domain/nodes/ports.go:139 and domain/nodes/engine.go:12:3": {"domain/nodes/engine.go", "domain/nodes/ports.go"},
		"(domain/nodes/engine.go); [link](go.mod) \"Makefile\"!":        {"Makefile", "domain/nodes/engine.go", "go.mod"},
		"**domain/nodes/engine.go** and ./go.mod, go.mod#L3":            {"domain/nodes/engine.go", "go.mod"},
		"a new file domain/nodes/named.go.":                             {"domain/nodes/named.go"},
		".github/workflows/ci.yml web/[id]/page.tsx":                    {".github/workflows/ci.yml", "web/[id]/page.tsx"},
		// Ordinary words are no paths.
		"and/or, read/write, i.e. the engine.go of domain/nodes, v1.2, client/server.side": nil,
		"/etc/passwd ../domain/nodes/x.go https://example.com/a.go nowhere/x.go":           nil,
		"": nil,
	} {
		if got := knowledge.Named(tree, text); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
