package ship

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/release"
)

// releaseRun is the run of a release that ends in a pull request.
func releaseRun(t *testing.T) (*world, executors.Request) {
	t.Helper()
	w, _ := copying(t)
	req := w.simple()
	req.Run.Release, req.Run.Reach = true, reach.PullRequest
	return w, req
}

// The notes describe the branch up to the run's base: with anything after it, or with no word of the
// forge on that, nothing of a release is sent.
func TestAReleaseIsNotSentPastTheBranch(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*world)
		kind   executors.ErrorKind
		says   string
	}{
		"the branch moved on": {change: func(w *world) {
			tree := git(w.t, w.origin, "rev-parse", "main^{tree}")
			git(w.t, w.origin, "update-ref", "refs/heads/main", git(w.t, w.origin, "commit-tree", tree, "-p", "main", "-m", "a colleague's"))
		}, kind: executors.Validation, says: "merged after the notes"},
		"the forge says nothing": {change: func(w *world) { w.ship.Copies = nil }, kind: executors.Configuration, says: "not known"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, req := releaseRun(t)
			c.change(w)
			result, _ := run(t, w.ship, req)
			failedAs(t, name, result, c.kind, "nothing was sent", c.says)
			if got := w.onOrigin(); got != "" || len(w.forge.opened) != 0 {
				t.Errorf("sent %q, opened %d", got, len(w.forge.opened))
			}
		})
	}
}

// The commit and the request's text say how far the notes go, as Jig reads it: the base of the run.
func TestAReleaseSaysHowFarItsNotesGo(t *testing.T) {
	t.Parallel()
	w, req := releaseRun(t)
	result, _ := run(t, w.ship, req)
	sent := completed(t, result)
	message := git(t, w.origin, "log", "-1", "--format=%B", sent.Commit)
	if got := release.Through(message); got != w.base {
		t.Errorf("the commit says %q, want %s:\n%s", got, w.base, message)
	}
	if len(w.forge.opened) != 1 || release.Through(w.forge.opened[0].Body) != w.base {
		t.Errorf("the request says otherwise: %+v", w.forge.opened)
	}
	// Any other run says nothing of it.
	other := newWorld(t)
	plain := other.simple()
	plain.Run.Reach = reach.PullRequest
	result, _ = run(t, other.ship, plain)
	message = git(t, other.origin, "log", "-1", "--format=%B", completed(t, result).Commit)
	if strings.Contains(message+other.forge.opened[0].Body, "Release-Notes-Through") {
		t.Errorf("%s", message)
	}
}
