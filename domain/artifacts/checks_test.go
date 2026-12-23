package artifacts

import (
	"slices"
	"testing"
)

func TestWhatAVerificationSaysOfReelsChecks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		content, checks string
		red             []string
	}{
		"none":         {content: "---\nresult: failed\n---\n# V\ngo: test: fail\n"},
		"another word": {content: "---\nchecks: maybe\n---\n"},
		"passed":       {content: "---\nresult: passed\nchecks: passed\n---\n## Checks run by Reel\ngo: test: pass\n", checks: "passed"},
		"blocked":      {content: "---\nchecks: blocked\n---\n## Checks run by Reel\ngo: test: blocked\n", checks: "blocked"},
		"failed": {
			content: "---\nchecks: failed\n---\n## Checks run by Reel\ngo: test: fail (exit 1)\n  go: in: fail\ngo: vet: pass\ngo: fmt: failure\ntree: files: fail\n## Criteria\ngo: lint: fail\n",
			checks:  "failed", red: []string{"go: test: fail (exit 1)", "tree: files: fail"},
		},
	} {
		if got := ChecksOf([]byte(c.content)); got != c.checks {
			t.Errorf("%s: checks %q", name, got)
		}
		if got := RedChecks([]byte(c.content)); !slices.Equal(got, c.red) {
			t.Errorf("%s: red %q", name, got)
		}
	}
}
