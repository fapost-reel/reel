package ship

import (
	"strings"
	"testing"
)

// The issue of the run is in the first line of the commit and in the title of the pull request,
// once, before it or, for a number, behind it.
func TestTheWorkIsSentWithItsIssue(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ heading, issue, title string }{
		"a key":           {"Add the thing", "SRD-12", "SRD-12 Add the thing"},
		"a key named":     {"Add the thing of SRD-12", "SRD-12", "Add the thing of SRD-12"},
		"a number":        {"Add the thing", "77", "Add the thing (#77)"},
		"a number named":  {"Add the thing, fixes #77", "77", "Add the thing, fixes #\u200b77"},
		"another number":  {"Add the thing, fixes #770", "77", "Add the thing, fixes #\u200b770 (#77)"},
		"no issue":        {"Add the thing", "", "Add the thing"},
		"a long title":    {strings.Repeat("é", 300), "SRD-12", "SRD-12 " + strings.Repeat("é", titleLimit-len("SRD-12")-1)},
		"a long, numeric": {strings.Repeat("é", 300), "77", strings.Repeat("é", titleLimit-len(" (#77)")) + " (#77)"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			req.Run.Issue = c.issue
			req.Inputs[0].Content = []byte(strings.Replace(brief, "Add the thing", c.heading, 1))
			result, _ := run(t, w.ship, req)
			pr := completed(t, result)
			if opened := w.forge.opened[0].Title; opened != c.title {
				t.Errorf("title %q, want %q", opened, c.title)
			}
			subject := git(t, w.origin, "log", "-1", "--format=%s", pr.Commit)
			if subject != c.title {
				t.Errorf("subject %q, want %q", subject, c.title)
			}
		})
	}
}
