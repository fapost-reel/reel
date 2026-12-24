package knowledge_test

import (
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// The lines of "jig knowledge paths".
func TestCoverageNamesWhatNoDocumentDescribes(t *testing.T) {
	b := base(project(files{
		"a.md": "id: a\ntype: feature\nstatus: proposed\npaths: [src/*, gone/**]\n",
		"b.md": "id: b\npaths:\n  - \"lib/\"\nsummary: a: b\n",
	}, files{"src/a.go": "a", "pkg/one.go": "1", "pkg/two words.go": "2", "root.go": "r", ".ai/config.yaml": "c", "lib/x.go": "x"}))
	got := knowledge.Coverage(b, []string{"src/a.go", "pkg/one.go", "pkg/two words.go", "pkg/one.go", "root.go", ".ai/config.yaml", "removed.go", "lib/x.go", ""})
	want := []string{"uncovered: ./  (1 file)", "uncovered: pkg/  (2 files)", "unmatched: .ai/knowledge/a.md  (gone/**)"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := knowledge.Coverage(base(files{"x.go": "x"}), []string{"x.go"}); got != nil {
		t.Errorf("a project without knowledge: %q", got)
	}
}
