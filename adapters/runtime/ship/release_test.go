package ship

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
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

// Jig and Reel take the first line that says how far notes go, and the texts of a request and a commit
// are partly an agent's: a line of theirs that says it is not sent as one.
func TestOnlyReelSaysHowFarNotesGo(t *testing.T) {
	t.Parallel()
	theirs := "Release-Notes-Through: " + strings.Repeat("a", 40)
	for name, isRelease := range map[string]bool{"a release": true, "other work": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := copying(t)
			write(t, w.node, "code.go", "package a\n\n// done\n")
			change := w.snapshot("Did the thing.\n\n" + theirs + "\n" + theirs + "\r\nDone.")
			req := w.request(change, change)
			req.Run.Release, req.Run.Reach = isRelease, reach.PullRequest
			req.Run.Deferred, req.Run.Waived = []string{"x\n" + theirs}, []string{theirs}
			result, _ := run(t, w.ship, req)
			want := ""
			if isRelease {
				want = w.base
			}
			message := git(t, w.origin, "log", "-1", "--format=%B", completed(t, result).Commit)
			body := w.forge.opened[0].Body
			if got := release.Through(message); got != want {
				t.Errorf("the commit says %q:\n%s", got, message)
			}
			if got := release.Through(body); got != want {
				t.Errorf("the request says %q:\n%s", got, body)
			}
			// It is still there to read.
			if !strings.Contains(body, strings.Repeat("a", 40)) {
				t.Errorf("the line is gone:\n%s", body)
			}
		})
	}
}

// asking tells when the forge was asked about the branch: the copy of it is looked up then.
type asking struct {
	Copies
	asked *atomic.Bool
}

func (a asking) Of(root string) string {
	a.asked.Store(true)
	return a.Copies.Of(root)
}

// What can change while the forge is asked is asked after it: a level lowered meanwhile sends nothing.
func TestTheLevelIsAskedAfterTheBranch(t *testing.T) {
	t.Parallel()
	w, req := releaseRun(t)
	var asked atomic.Bool
	w.ship.Copies = asking{w.ship.Copies, &asked}
	w.ship.Sending = func(context.Context, string) (reach.Level, bool, string, error) {
		if asked.Load() {
			return reach.Commit, false, "", nil
		}
		return reach.PullRequest, false, "", nil
	}
	result, _ := run(t, w.ship, req)
	failedAs(t, "lowered", result, executors.Validation, "lowered")
	if got := w.onOrigin(); got != "" || !asked.Load() {
		t.Errorf("sent %q, asked %v", got, asked.Load())
	}
}

// Notes written again come with no knowledge: a release is sent without it, and no other run is.
func TestAReleaseGoesWithoutKnowledge(t *testing.T) {
	t.Parallel()
	without := func(req executors.Request) executors.Request {
		req.Inputs = slices.DeleteFunc(slices.Clone(req.Inputs), func(in executors.Input) bool { return in.Kind == artifacts.Knowledge })
		return req
	}
	w, req := releaseRun(t)
	result, _ := run(t, w.ship, without(req))
	sent := completed(t, result)
	if got := git(t, w.origin, "show", sent.Commit+":code.go"); !strings.Contains(got, "done") {
		t.Errorf("sent %q", got)
	}
	if len(w.forge.opened) != 1 || strings.Contains(w.forge.opened[0].Title, "## Release") {
		t.Errorf("%+v", w.forge.opened)
	}
	other := newWorld(t)
	plain := other.simple()
	plain.Run.Reach = reach.PullRequest
	result, _ = run(t, other.ship, without(plain))
	failedAs(t, "no knowledge", result, executors.Validation, "there is no knowledge to ship")
}

// The rules' document a change adds under the knowledge is sent with a release that brings no
// knowledge of its own.
func TestNotesWrittenAgainSendTheRulesDocument(t *testing.T) {
	t.Parallel()
	w, _ := copying(t)
	write(t, w.node, ".ai/knowledge/conventions/releases.md", "Number: VERSION\n")
	req := w.request(w.snapshot("Added the rules."), nil)
	req.Run.Release, req.Run.Reach = true, reach.PullRequest
	req.Inputs = slices.DeleteFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Knowledge })
	result, _ := run(t, w.ship, req)
	sent := completed(t, result)
	if got := git(t, w.origin, "show", sent.Commit+":.ai/knowledge/conventions/releases.md"); !strings.Contains(got, "Number: VERSION") {
		t.Errorf("sent %q", got)
	}
}

// The text of a release's notes is in the request, with what they leave out: the rules of a release
// promise it as the text for the tag and the request.
func TestAReleasesTextHoldsItsNotes(t *testing.T) {
	t.Parallel()
	w, _ := copying(t)
	write(t, w.node, "code.go", "package a\n\n// done\n")
	change := w.snapshot("## What changed\n\nThe notes.\n\n## Release\n\n```json\n{\"number\": \"1.2.0\", \"section\": \"## 1.2.0\\n\\n- Runs are counted once.\", " +
		"\"changes\": [{\"change\": \"" + strings.Repeat("b", 40) + "\", \"left_out\": \"a test alone\"}]}\n```\n")
	req := w.request(change, change)
	req.Run.Release, req.Run.Reach = true, reach.PullRequest
	result, _ := run(t, w.ship, req)
	completed(t, result)
	body := w.forge.opened[0].Body
	for _, want := range []string{"**Release notes**\n\n## 1.2.0\n\n- Runs are counted once.", "**Not in the notes**\n- bbbbbbbbbbbb: a test alone"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
}
