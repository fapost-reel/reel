package ship

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
)

// A criterion that Reel's records say could not be proven here goes to a pull request, and nowhere short of it.
func TestWhatCouldNotRunHereNeedsAPullRequest(t *testing.T) {
	t.Parallel()
	confirmed := []byte("---\nresult: unproven\njudged: 1\n---\n\n## Checks run by Reel\n\ncould not run here: go: tests\n\n" +
		"## The agent's report\n\n## Judged\n\n- unproven | AC-01 | no go here | go: tests\n")
	w := newWorld(t)
	req := w.simple()
	req.Inputs[3].Content = confirmed
	result, _ := run(t, w.ship, req)
	if pr := completed(t, result); pr.Number == 0 {
		t.Errorf("%+v", pr)
	}
	w = newWorld(t)
	req = w.simple()
	req.Run.Reach = reach.Branch
	req.Inputs[3].Content = confirmed
	before := dotGit(t, w)
	result, _ = run(t, w.ship, req)
	if result.Status != executors.Failed || !strings.Contains(result.Failure.Message, "not proven here") {
		t.Errorf("%s %s", result.Status, result.Failure.Message)
	}
	unchanged(t, w, before)
}
