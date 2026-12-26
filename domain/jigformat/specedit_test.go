package jigformat

import (
	"strings"
	"testing"
)

const editedRoadmap = "# R\n\nEpic: epic/reel — finished\nIssue: SRD-1\n\n## Phase 1 — Build\n" +
	"- [x] Old — done before\n" +
	"- [ ] `reader` — Reader — reads it\n" +
	"- [ ] Page — shows it\n" +
	"- [ ] fog: Later\n\n## Waves\n\n1. Page\n"

func TestAnEditOfASpecificationKeepsFormatAndProgress(t *testing.T) {
	spec := []byte("# Reel\n\nSummary: One.\n")
	edit := func(old, new string) error {
		if !strings.Contains(editedRoadmap, old) {
			t.Fatalf("the roadmap has no %q", old)
		}
		return SpecEditRefused(spec, []byte(editedRoadmap), []byte(strings.Replace(editedRoadmap, old, new, 1)))
	}
	for name, c := range map[string][2]string{
		"a new item":       {"- [ ] Page — shows it\n", "- [ ] Page — shows it\n- [ ] Panel — a panel\n"},
		"a rewritten one":  {"Page — shows it", "Page — shows it all"},
		"a removed one":    {"- [ ] fog: Later\n", ""},
		"prose":            {"# R\n", "# Roadmap\n"},
		"a new phase item": {"## Waves", "## Phase 2 — Next\n- [ ] Next one\n\n## Waves"},
	} {
		if err := edit(c[0], c[1]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string][2]string{
		"a check mark set":         {"- [ ] Page", "- [x] Page"},
		"a check mark taken":       {"- [x] Old", "- [ ] Old"},
		"a checked item rewritten": {"Old — done before", "Old — never done"},
		"a checked item removed":   {"- [x] Old — done before\n", ""},
		"a task id added":          {"- [ ] Page", "- [ ] `page` — Page"},
		"a task id changed":        {"`reader`", "`writer`"},
		"a filed item rewritten":   {"Reader — reads it", "Reader — writes it"},
		"a filed item moved":       {"## Phase 1 — Build", "## Phase 3 — Build"},
		"a new checked item":       {"## Waves", "- [x] Sly — done\n\n## Waves"},
		"a new filed item":         {"## Waves", "- [ ] `sly` — Sly\n\n## Waves"},
		"the epic line changed":    {"epic/reel — finished", "epic/other — finished"},
		"the epic line removed":    {"Epic: epic/reel — finished\n", ""},
		"the issue line changed":   {"Issue: SRD-1", "Issue: SRD-2"},
		"a wave of no item":        {"1. Page", "1. Nothing"},
	} {
		if err := edit(c[0], c[1]); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	if err := SpecEditRefused([]byte("Summary: no title.\n"), []byte(editedRoadmap), []byte(editedRoadmap)); err == nil {
		t.Error("a spec.md with no title: not refused")
	}
}
