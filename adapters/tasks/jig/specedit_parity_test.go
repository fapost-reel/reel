package jig

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A specification after an edit Reel would send is read by `jig spec list` and `jig spec plan` as
// Reel reads it: the title, the summary, the items and their waves.
func TestJigReadsASentSpecEdit(t *testing.T) {
	t.Parallel()
	p := newJigProject(t, time.Now())
	const (
		spec    = "# Demo\n\nSummary: One.\n\n## Idea\n\nTalk first.\n"
		roadmap = "## Phase 1 — Build\n- [ ] Reader — reads\n## Waves\n1. Reader\n"
	)
	edited := strings.Replace(spec, "Summary: One.", "Summary: One and two.", 1)
	sent := strings.Replace(roadmap, "- [ ] Reader — reads\n## Waves\n1. Reader\n", "- [ ] Reader — reads\n- [ ] Page — shows it\n## Waves\n1. Reader\n2. Page\n", 1)
	if err := jigformat.SpecEditRefused([]byte(edited), []byte(roadmap), []byte(sent)); err != nil {
		t.Fatal(err)
	}
	commit := nodes.Commit{Files: []nodes.FileEdit{
		{Path: ".ai/specs/demo/spec.md", Had: true, Before: []byte(spec), After: []byte(edited)},
		{Path: ".ai/specs/demo/roadmap.md", Had: true, Before: []byte(roadmap), After: []byte(sent)},
	}}
	if err := commit.Allowed(); err != nil {
		t.Fatal(err)
	}
	p.fill(sample{files: map[string]string{"specs/demo/spec.md": edited, "specs/demo/roadmap.md": sent}})

	theirs := jigSpecs(p)
	ours := jigformat.ParseRoadmap([]byte(sent))
	if len(theirs.Specs) != 1 || theirs.Specs[0].Summary != jigformat.SpecSummary([]byte(edited)) {
		t.Errorf("%+v", theirs.Specs)
	}
	if got, want := counted(ours, map[string]bool{}), theirs.Specs[0].rows(); !slices.Equal(got, want) {
		t.Errorf("counts:\n%s\nJig:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(repo, ".ai/scripts/jig"), "spec", "plan", "demo", "--phase", "1", "--format", "tsv")
	cmd.Dir, cmd.Env = p.root, p.env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := string(out); !strings.Contains(got, "Page") || strings.Contains(got, "problem\t") {
		t.Errorf("%s", got)
	}
	if _, err := os.Stat(filepath.Join(p.root, ".ai/specs/demo/roadmap.md")); err != nil {
		t.Fatal(err)
	}
}
