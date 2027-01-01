package github

import (
	"context"
	"slices"
	"testing"
	"time"
)

// The red checks of a commit are named, each once, and timed from the first start to the last end of
// what ended: a skipped check has no part, and a nameless red one is counted and not named.
func TestRedChecksAreNamedAndTimed(t *testing.T) {
	t.Parallel()
	at := func(n int) time.Time { return time.Date(2026, 12, 1, 0, n, 0, 0, time.UTC) }
	over := func(name, conclusion string, id, app int) object {
		c := run(name, "completed", conclusion, id, 1, app)
		c["completed_at"] = minute(id + 3)
		return c
	}
	status := func(context, state string, id, created int) object {
		s := said(context, state, id)
		s["created_at"] = minute(created)
		return s
	}
	for name, c := range map[string]struct {
		runs, statuses []object
		red            []string
		failed         int
		began, done    time.Time
	}{
		"check runs": {runs: []object{over("test", "failure", 2, 1), over("lint", "success", 4, 1), over("test", "failure", 5, 2), over("docs", "skipped", 20, 1)},
			red: []string{"test"}, failed: 2, began: at(2), done: at(8)},
		"statuses": {statuses: []object{status("build", "pending", 1, 1), status("build", "failure", 2, 9), status("other", "pending", 3, 30)},
			red: []string{"build"}, failed: 1, began: at(1), done: at(9)},
		// A status alone has one time, so how long it took is not known.
		"one status": {statuses: []object{status("build", "error", 1, 1)}, red: []string{"build"}, failed: 1},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHub()
			h.runs, h.statuses = c.runs, c.statuses
			got, err := h.client(t).State(context.Background(), repo, "first", 7, nil)
			if err != nil || got.Failed != c.failed || got.Unnamed != 0 || !slices.Equal(got.Red, c.red) || !got.Took.Began.Equal(c.began) || !got.Took.Done.Equal(c.done) {
				t.Errorf("%+v: %v", got, err)
			}
		})
	}

	t.Run("a red workflow run with no check", func(t *testing.T) {
		h := newHub()
		h.workflows = []object{{"id": 1, "check_suite_id": 9, "workflow_id": 1, "event": "pull_request", "head_branch": "work",
			"status": "completed", "conclusion": "startup_failure", "name": "CI"}}
		got, err := h.client(t).State(context.Background(), repo, "first", 7, nil)
		if err != nil || got.Failed != 1 || got.Unnamed != 1 || len(got.Red) != 0 {
			t.Errorf("%+v: %v", got, err)
		}
	})
}
