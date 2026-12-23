package github

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// What GitHub says that passes by itself must not end the wait for a merge.

// GitHub answers so when another pull request was merged a moment before.
func TestAMovedBaseIsTriedAgain(t *testing.T) {
	t.Parallel()
	moved := `{"message":"Base branch was modified. Review and try the merge again."}`
	for name, c := range map[string]struct {
		code    int
		body    string
		refused bool
	}{
		"the base moved":       {405, moved, false},
		"another 405":          {405, `{"message":"Pull Request is not mergeable"}`, true},
		"the words at a 422":   {422, moved, true},
		"the words at another": {409, moved, true},
	} {
		h := newHub()
		h.runs = []object{run("build", "completed", "success", 1, 1, 1)}
		h.merge = answer(c.code, c.body)
		err := h.client(t).Merge(context.Background(), repo, "first", 7, head)
		if err == nil || errors.Is(err, forge.ErrRefused) != c.refused || errors.Is(err, forge.ErrUnknown) || len(h.puts()) != 1 {
			t.Errorf("%s: %v, sent %v", name, err, h.puts())
		}
		if !c.refused && executors.FailureOf(err).Kind != executors.Network {
			t.Errorf("%s: %q", name, executors.FailureOf(err).Kind)
		}
	}
}

// action is a check run of GitHub Actions in a suite.
func action(name, conclusion string, id, suite int) object {
	r := run(name, "completed", conclusion, id, suite, 15368)
	r["app"] = object{"id": 15368, "slug": "github-actions"}
	return r
}

// workflow is the run of a workflow that made a suite; the later suite is of the later run.
func workflow(suite, id int, event string) object {
	return object{"id": 1000 + suite, "check_suite_id": suite, "workflow_id": id, "event": event}
}

// A new run of a workflow on the same commit, such as after a label, cancels the old one, whose
// checks stay. Only a check that was cancelled is replaced, and only by one that a newer run did not
// skip: a check that failed on the commit holds it whatever came after.
func TestASupersededRunDoesNotHoldTheMerge(t *testing.T) {
	t.Parallel()
	again := []object{workflow(1, 7, "pull_request"), workflow(2, 7, "pull_request")}
	superseded := []object{action("build", "cancelled", 1, 1), action("build", "success", 2, 2)}
	for name, c := range map[string]struct {
		checks         []object
		set            func(*hub)
		passed, failed int
		unread         bool
	}{
		"cancelled for a newer one": {checks: superseded, passed: 1},
		"the newer one failed":      {checks: []object{action("build", "success", 1, 1), action("build", "failure", 2, 2)}, passed: 1, failed: 1},
		"both were cancelled":       {checks: []object{action("build", "cancelled", 1, 1), action("build", "cancelled", 2, 2)}, failed: 1},
		"failed, then skipped": {
			checks: []object{action("lint", "success", 1, 1), action("test", "failure", 2, 1), action("lint", "success", 3, 2), action("test", "skipped", 4, 2)},
			passed: 2, failed: 1,
		},
		"failed, then passed":     {checks: []object{action("test", "failure", 1, 1), action("test", "success", 2, 2)}, passed: 1, failed: 1},
		"cancelled, then skipped": {checks: []object{action("test", "cancelled", 1, 1), action("test", "skipped", 2, 2)}, failed: 1},
		// Two runs side by side: a check of the older one may end last and have the higher id.
		"the newer run failed, the older passed late": {
			checks: []object{action("test", "failure", 3, 2), action("test", "success", 4, 1)},
			passed: 1, failed: 1,
		},
		"the newer run was cancelled, the older passed late": {
			checks: []object{action("test", "cancelled", 3, 2), action("test", "success", 4, 1)},
			passed: 1, failed: 1,
		},
		"the same name in another workflow": {
			checks: superseded,
			set:    func(h *hub) { h.workflows = []object{workflow(1, 7, "pull_request"), workflow(2, 8, "pull_request")} },
			passed: 1, failed: 1,
		},
		"the same workflow at another event": {
			checks: superseded,
			set:    func(h *hub) { h.workflows = []object{workflow(1, 7, "push"), workflow(2, 7, "pull_request")} },
			passed: 1, failed: 1,
		},
		"a job the newer run does not have": {
			checks: []object{action("lint", "cancelled", 1, 1), action("build", "success", 2, 2)},
			passed: 1, failed: 1,
		},
		"a suite the list does not name": {
			checks: superseded,
			set:    func(h *hub) { h.workflows = []object{workflow(2, 7, "pull_request")} },
			passed: 1, failed: 1,
		},
		"the newer run on another page": {
			checks: superseded,
			set: func(h *hub) {
				h.workflows = []object{workflow(1, 7, "pull_request")}
				for i := range 100 {
					h.workflows = append(h.workflows, workflow(100+i, 100+i, "push"))
				}
				h.workflows = append(h.workflows, workflow(2, 7, "pull_request"))
			},
			passed: 1,
		},
		"the list fails":        {checks: superseded, set: func(h *hub) { h.actionsCode = 502 }, unread: true},
		"the list is not given": {checks: superseded, set: func(h *hub) { h.actionsCode = 404; h.workflows = nil }, passed: 1, failed: 1},
		// Asking again would change nothing for this account.
		"the list is closed to the account": {checks: superseded, set: func(h *hub) { h.actionsCode = 403 }, passed: 1, failed: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHub()
			h.runs, h.workflows = c.checks, again
			if c.set != nil {
				c.set(h)
			}
			got, err := h.client(t).State(context.Background(), repo, "first", 7)
			if c.unread {
				if err == nil {
					t.Errorf("%+v", got)
				}
				return
			}
			if err != nil || got.Passed != c.passed || got.Failed != c.failed || got.Pending != 0 {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
	t.Run("merged", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		h.pull["mergeable_state"] = "unstable"
		h.runs, h.workflows = superseded, again
		if err := h.client(t).Merge(context.Background(), repo, "first", 7, head); err != nil || len(h.puts()) != 1 {
			t.Errorf("%v, sent %v", err, h.puts())
		}
	})
	t.Run("a list that is not read to its end", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		for i := range 1100 {
			h.workflows = append(h.workflows, workflow(i+1, 7, "pull_request"))
		}
		h.runs = superseded
		if got, err := h.client(t).State(context.Background(), repo, "first", 7); err == nil {
			t.Errorf("%+v", got)
		}
	})
	t.Run("nothing broke", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		// What another app says failed is not GitHub Actions' to supersede.
		for i := range 3 {
			h.runs = append(h.runs, action("c"+strconv.Itoa(i), "success", i+1, 1))
		}
		h.runs = append(h.runs, run("other", "completed", "failure", 9, 3, 2))
		if _, err := h.client(t).State(context.Background(), repo, "first", 7); err != nil || slices.Contains(h.asked, "GET /actions/runs") {
			t.Errorf("%v, asked %v", err, h.asked)
		}
	})
}

// A check that was skipped proves nothing, so a run's work is not merged on such alone.
func TestSkippedChecksAloneMergeNothing(t *testing.T) {
	t.Parallel()
	h := newHub()
	h.runs = []object{run("a", "completed", "skipped", 1, 1, 1), run("b", "completed", "neutral", 2, 1, 1)}
	err := h.client(t).Merge(context.Background(), repo, "first", 7, head)
	if !errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
		t.Errorf("%v, sent %v", err, h.puts())
	}
}
