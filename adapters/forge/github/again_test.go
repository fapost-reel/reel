package github

import (
	"context"
	"errors"
	"maps"
	"net/http"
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
		err := h.client(t).Merge(context.Background(), repo, "first", 7, head, nil)
		if err == nil || errors.Is(err, forge.ErrRefused) != c.refused || errors.Is(err, forge.ErrUnknown) || len(h.puts()) != 1 {
			t.Errorf("%s: %v, sent %v", name, err, h.puts())
		}
		if !c.refused && executors.FailureOf(err).Kind != executors.Network {
			t.Errorf("%s: %q", name, executors.FailureOf(err).Kind)
		}
	}
}

// GitHub may call a pull request clean until it is asked to merge it, when another was merged just before.
func TestAConflictSeenAtTheMergeIsNoRefusal(t *testing.T) {
	t.Parallel()
	for state, conflict := range map[string]bool{"dirty": true, "unknown": false} {
		h := newHub()
		h.runs = []object{run("build", "completed", "success", 1, 1, 1)}
		h.merge = func(w http.ResponseWriter, r *http.Request) {
			h.pull["mergeable_state"] = state
			answer(405, `{"message":"Pull Request is not mergeable"}`)(w, r)
		}
		err := h.client(t).Merge(context.Background(), repo, "first", 7, head, nil)
		if err == nil || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrConflict) != conflict || len(h.puts()) != 1 {
			t.Errorf("%s: %v, sent %v", state, err, h.puts())
		}
		if !conflict && executors.FailureOf(err).Kind != executors.Network {
			t.Errorf("%s: %q", state, executors.FailureOf(err).Kind)
		}
	}
}

// action is a check run of GitHub Actions in a suite. A word that is not a conclusion is its status.
func action(name, word string, id, suite int) object {
	r := run(name, "completed", word, id, suite, 15368)
	if word == "queued" || word == "in_progress" {
		r = run(name, word, nil, id, suite, 15368)
	}
	r["app"] = object{"id": 15368, "slug": "github-actions"}
	return r
}

// started is a check run with another start than its id would give it.
func started(c object, at int) object { c["started_at"] = minute(at); return c }

// without takes a field off a check run.
func without(c object, field string) object { delete(c, field); return c }

// workflow is run 1000+suite of a workflow, which made the suite: the later suite is of the later run.
func workflow(suite, id int, event string) object {
	return object{"id": 1000 + suite, "check_suite_id": suite, "workflow_id": id, "event": event,
		"head_branch": "task", "status": "completed", "run_attempt": 1, "run_started_at": minute(suite),
		"pull_requests": []object{{"number": 7}}}
}

// concluded are the runs as GitHub lists them: one that has not ended has no conclusion, and one
// that has, unless the case says another, the worst word of its check runs.
func concluded(flows, checks []object) []object {
	var out []object
	for _, w := range flows {
		w = maps.Clone(w)
		if _, said := w["conclusion"]; !said && w["status"] == "completed" {
			words := map[any]bool{}
			for _, c := range checks {
				if c["check_suite"].(object)["id"] == w["check_suite_id"] && c["app"].(object)["id"] == 15368 {
					words[c["conclusion"]] = true
				}
			}
			switch {
			case words["failure"] || words["timed_out"] || words["action_required"] || words["startup_failure"]:
				w["conclusion"] = "failure"
			case words["cancelled"]:
				w["conclusion"] = "cancelled"
			case words["skipped"] && len(words) == 1:
				w["conclusion"] = "skipped"
			default:
				w["conclusion"] = "success"
			}
		}
		out = append(out, w)
	}
	return out
}

// set changes a field of a workflow run.
func set(w object, field string, value any) object { w[field] = value; return w }

// attempt is the second attempt of a workflow run, as GitHub shows a re-run: under the same id,
// started when it was run again.
func attempt(suite int, status string) object {
	w := set(set(workflow(suite, 7, "pull_request"), "run_attempt", 2), "status", status)
	return set(w, "run_started_at", minute(50))
}

// jobs are the check runs of a workflow run by the attempt each ran in.
func jobs(suite int, of ...[2]int) map[int][]object {
	list := []object{}
	for _, j := range of {
		list = append(list, object{"id": j[0], "run_attempt": j[1]})
	}
	return map[int][]object{1000 + suite: list}
}

// Of each check the latest run counts, as in Jig: a check that failed and then passed on the same
// commit holds no merge, and nothing but a success that is known to be later says so. Whatever cannot
// be told keeps the red.
func TestTheLatestRunOfACheckCounts(t *testing.T) {
	t.Parallel()
	one := func(suite int) object { return workflow(suite, 7, "pull_request") }
	two := []object{one(1), one(2)}
	three := []object{one(1), one(2), one(3)}
	rerun := []object{attempt(1, "completed")}
	twice := jobs(1, [2]int{1, 1}, [2]int{2, 2})
	// apart is a failure of one run and a success of another; again the same within one run.
	apart := func(first, second string) []object {
		return []object{action("test", first, 1, 1), action("test", second, 2, 2)}
	}
	again := func(first, second string) []object {
		return []object{action("test", first, 1, 1), action("test", second, 2, 1)}
	}
	other := func(first, second string) []object {
		return []object{run("ext", "completed", first, 1, 1, 2), run("ext", "completed", second, 2, 1, 2)}
	}
	type c struct {
		checks    []object
		workflows []object
		jobs      map[int][]object
		statuses  []object
		set       func(*hub)
		// passed, failed and pending
		want   [3]int
		unread bool
	}
	cases := map[string]c{
		"failed in run 1, passed in run 2":         {checks: apart("failure", "success"), workflows: two, want: [3]int{1, 0, 0}},
		"failed in attempt 1, passed in attempt 2": {checks: again("failure", "success"), workflows: []object{set(attempt(1, "completed"), "conclusion", "success")}, jobs: twice, want: [3]int{1, 0, 0}},
		"passed, then failed in another run":       {checks: apart("success", "failure"), workflows: two, want: [3]int{0, 1, 0}},
		"passed, then failed in the same run":      {checks: again("success", "failure"), workflows: rerun, jobs: twice, want: [3]int{0, 1, 0}},
		"failed, passed, failed": {
			checks: []object{action("test", "failure", 1, 1), action("test", "success", 2, 2), action("test", "failure", 3, 3)}, workflows: three, want: [3]int{0, 1, 0},
		},
		"failed, passed, a repeat runs without it": {
			checks: apart("failure", "success"), workflows: []object{one(1), one(2), set(one(3), "status", "in_progress")}, want: [3]int{0, 0, 1},
		},
		"failed, then skipped in another run":   {checks: apart("failure", "skipped"), workflows: two, want: [3]int{0, 1, 0}},
		"failed, then skipped in the same run":  {checks: again("failure", "skipped"), workflows: rerun, jobs: twice, want: [3]int{0, 1, 0}},
		"failed, then neutral in another run":   {checks: apart("failure", "neutral"), workflows: two, want: [3]int{0, 1, 0}},
		"failed, then neutral in the same run":  {checks: again("failure", "neutral"), workflows: rerun, jobs: twice, want: [3]int{0, 1, 0}},
		"failed, then cancelled":                {checks: apart("failure", "cancelled"), workflows: two, want: [3]int{0, 1, 0}},
		"failed, a repeat runs":                 {checks: apart("failure", "in_progress"), workflows: []object{one(1), set(one(2), "status", "in_progress")}, want: [3]int{0, 0, 1}},
		"failed, a repeat is queued":            {checks: apart("failure", "queued"), workflows: []object{one(1), set(one(2), "status", "queued")}, want: [3]int{0, 0, 1}},
		"failed, a re-run is under way":         {checks: again("failure", "in_progress"), workflows: []object{attempt(1, "in_progress")}, jobs: twice, want: [3]int{0, 0, 1}},
		"failed, another run has not listed it": {checks: []object{action("test", "failure", 1, 1)}, workflows: []object{one(1), set(one(2), "status", "queued")}, want: [3]int{0, 0, 1}},
		"failed, a re-run has not listed it":    {checks: []object{action("test", "failure", 1, 1)}, workflows: []object{attempt(1, "in_progress")}, jobs: jobs(1, [2]int{1, 1}), want: [3]int{0, 0, 1}},
		"failed in attempt 2, other jobs still run": {
			checks:    []object{action("test", "failure", 2, 1), action("lint", "in_progress", 3, 1)},
			workflows: []object{attempt(1, "in_progress")}, jobs: jobs(1, [2]int{2, 2}, [2]int{3, 2}), want: [3]int{0, 1, 1},
		},
		"passed, a repeat has not listed it":   {checks: []object{action("test", "success", 1, 1)}, workflows: []object{one(1), set(one(2), "status", "in_progress")}, want: [3]int{0, 0, 1}},
		"passed, a re-run has not listed it":   {checks: []object{action("test", "success", 1, 1)}, workflows: []object{attempt(1, "in_progress")}, jobs: jobs(1, [2]int{1, 1}), want: [3]int{0, 0, 1}},
		"passed, then skipped in another run":  {checks: apart("success", "skipped"), workflows: two},
		"passed, then skipped in the same run": {checks: again("success", "skipped"), workflows: rerun, jobs: twice},
		"cancelled, then passed":               {checks: apart("cancelled", "success"), workflows: two, want: [3]int{1, 0, 0}},
		"cancelled, then skipped":              {checks: apart("cancelled", "skipped"), workflows: two, want: [3]int{0, 1, 0}},
		"cancelled twice":                      {checks: apart("cancelled", "cancelled"), workflows: two, want: [3]int{0, 1, 0}},
		"cancelled, then running":              {checks: apart("cancelled", "in_progress"), workflows: []object{one(1), set(one(2), "status", "in_progress")}, want: [3]int{0, 0, 1}},
		"passed, then cancelled":               {checks: apart("success", "cancelled"), workflows: two, want: [3]int{0, 1, 0}},
		"the newer run failed, the older passed late": {
			checks: []object{action("test", "failure", 3, 2), started(action("test", "success", 4, 1), 20)}, workflows: two, want: [3]int{0, 1, 0},
		},
		"the older run re-run and failed after the newer passed": {
			checks:    []object{action("test", "success", 1, 1), action("test", "success", 2, 2), action("test", "failure", 3, 1)},
			workflows: []object{attempt(1, "completed"), one(2)}, jobs: jobs(1, [2]int{1, 1}, [2]int{3, 2}), want: [3]int{0, 1, 0},
		},
		"the same name in another workflow":   {checks: apart("failure", "success"), workflows: []object{one(1), workflow(2, 8, "pull_request")}, want: [3]int{1, 1, 0}},
		"the same workflow at another event":  {checks: apart("failure", "success"), workflows: []object{workflow(1, 7, "push"), one(2)}, want: [3]int{1, 1, 0}},
		"the same workflow on another branch": {checks: apart("failure", "success"), workflows: []object{set(one(1), "head_branch", "other"), one(2)}, want: [3]int{1, 1, 0}},
		"two runs started by hand":            {checks: apart("failure", "success"), workflows: []object{workflow(1, 7, "workflow_dispatch"), workflow(2, 7, "workflow_dispatch")}, want: [3]int{1, 1, 0}},
		"two runs started from outside":       {checks: apart("failure", "success"), workflows: []object{workflow(1, 7, "repository_dispatch"), workflow(2, 7, "repository_dispatch")}, want: [3]int{1, 1, 0}},
		"a run of two pull requests":          {checks: apart("failure", "success"), workflows: []object{one(1), set(one(2), "pull_requests", []object{{"number": 7}, {"number": 8}})}, want: [3]int{1, 1, 0}},
		"another app with the name": {
			checks: []object{action("test", "failure", 1, 1), run("test", "completed", "success", 2, 2, 2)}, workflows: two, want: [3]int{1, 1, 0},
		},
		"another app, one suite: failed, passed":  {checks: other("failure", "success"), want: [3]int{1, 0, 0}},
		"another app, one suite: failed, skipped": {checks: other("failure", "skipped"), want: [3]int{0, 1, 0}},
		"another app, one suite: failed, running": {checks: []object{run("ext", "completed", "failure", 1, 1, 2), run("ext", "in_progress", nil, 2, 1, 2)}, want: [3]int{0, 0, 1}},
		"another app, one suite: passed, failed":  {checks: other("success", "failure"), want: [3]int{0, 1, 0}},
		"another app, another suite":              {checks: []object{run("ext", "completed", "failure", 1, 1, 2), run("ext", "completed", "success", 2, 2, 2)}, want: [3]int{1, 1, 0}},
		"two jobs of one name, one attempt":       {checks: again("failure", "success"), workflows: []object{one(1)}, want: [3]int{0, 1, 0}},
		"two jobs of one name, a third one re-run": {
			checks:    []object{action("test", "failure", 1, 1), action("test", "success", 2, 1), action("c", "success", 3, 1), action("c", "skipped", 4, 1)},
			workflows: rerun, jobs: jobs(1, [2]int{1, 1}, [2]int{2, 1}, [2]int{3, 1}, [2]int{4, 2}), want: [3]int{0, 1, 0},
		},
		"a finished run does not have the job": {checks: []object{action("test", "failure", 1, 1)}, workflows: two, want: [3]int{0, 1, 0}},
		"the success has no start":             {checks: []object{action("test", "failure", 1, 1), without(action("test", "success", 2, 2), "started_at")}, workflows: two, want: [3]int{0, 1, 0}},
		"the failure has no start":             {checks: []object{without(action("test", "failure", 1, 1), "started_at"), action("test", "success", 2, 2)}, workflows: two, want: [3]int{0, 1, 0}},
		"a job without its attempt": {
			checks: again("failure", "success"), workflows: rerun, jobs: map[int][]object{1001: {{"id": 1, "run_attempt": 1}, {"id": 2}}}, want: [3]int{0, 1, 0},
		},
		"a suite the list does not name":       {checks: again("failure", "success"), workflows: []object{one(2)}, want: [3]int{0, 1, 0}},
		"a job the list of jobs does not name": {checks: again("failure", "success"), workflows: rerun, jobs: jobs(1, [2]int{1, 1}), want: [3]int{0, 1, 0}},
		"a success the list of jobs does not name": {
			checks: again("success", "skipped"), workflows: rerun, jobs: jobs(1, [2]int{1, 1}), want: [3]int{0, 0, 1},
		},
		// Whichever of them is the latest, it passed.
		"two successes, one the list of jobs does not name": {checks: again("success", "success"), workflows: rerun, jobs: jobs(1, [2]int{1, 1}), want: [3]int{1, 0, 0}},
		// A list that is closed holds the commit as one that cannot be read: what only it would show,
		// such as a run that broke before it made a check, is not known to be absent.
		"runs closed":                       {checks: again("failure", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.actionsCode = 403 }, unread: true},
		"runs not given":                    {checks: again("failure", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.actionsCode = 404 }, unread: true},
		"runs closed, green checks only":    {checks: []object{action("lint", "success", 1, 1)}, set: func(h *hub) { h.actionsCode = 403 }, unread: true},
		"runs not given, green checks only": {checks: []object{action("lint", "success", 1, 1)}, set: func(h *hub) { h.actionsCode = 404 }, unread: true},
		"jobs closed":                       {checks: again("failure", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.jobsCode = 403 }, unread: true},
		"jobs not given":                    {checks: again("failure", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.jobsCode = 404 }, unread: true},
		"jobs closed, green checks only":    {checks: again("success", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.jobsCode = 403 }, unread: true},
		"runs not read":                     {checks: again("failure", "success"), workflows: rerun, set: func(h *hub) { h.actionsCode = 502 }, unread: true},
		"jobs not read":                     {checks: again("failure", "success"), workflows: rerun, jobs: twice, set: func(h *hub) { h.jobsCode = 502 }, unread: true},
		"more runs than are read": {checks: again("failure", "success"), set: func(h *hub) {
			for i := range 1100 {
				h.workflows = append(h.workflows, workflow(i+1, 7, "pull_request"))
			}
		}, unread: true},
		"more jobs than are read": {checks: again("failure", "success"), workflows: rerun, set: func(h *hub) {
			h.jobs = map[int][]object{1001: {}}
			for i := range 1100 {
				h.jobs[1001] = append(h.jobs[1001], object{"id": i + 1, "run_attempt": 1})
			}
		}, unread: true},
		"a run on another page of the list": {
			checks: apart("failure", "success"), set: func(h *hub) {
				h.workflows = []object{one(1)}
				for i := range 100 {
					h.workflows = append(h.workflows, workflow(100+i, 100+i, "push"))
				}
				h.workflows = append(h.workflows, one(2))
			}, want: [3]int{1, 0, 0},
		},
		"statuses: failed, passed":  {statuses: []object{said("ci", "failure", 1), said("ci", "success", 2)}, want: [3]int{1, 0, 0}},
		"statuses: passed, failed":  {statuses: []object{said("ci", "success", 1), said("ci", "failure", 2)}, want: [3]int{0, 1, 0}},
		"statuses: failed, running": {statuses: []object{said("ci", "failure", 1), said("ci", "pending", 2)}, want: [3]int{0, 0, 1}},
	}
	// A run of a workflow counts by itself too: what it has not listed, or never will, is seen in the
	// run alone. Each stands beside a green check of another workflow.
	lint := action("lint", "success", 100, 100)
	beside := func(want [3]int, checks []object, runs ...object) c {
		return c{checks: append([]object{lint}, checks...), workflows: append([]object{workflow(100, 9, "pull_request")}, runs...), want: want}
	}
	ended := func(suite int, word any) object { return set(one(suite), "conclusion", word) }
	open := func(suite int, status string) object { return set(one(suite), "status", status) }
	green := []object{action("test", "success", 1, 1)}
	for _, status := range []string{"queued", "pending", "in_progress", "waiting"} {
		cases["a run "+status+" with no check"] = beside([3]int{1, 0, 1}, nil, open(1, status))
	}
	for _, word := range []string{"startup_failure", "failure", "cancelled", "timed_out", "action_required"} {
		cases["a run ended "+word+" with no check"] = beside([3]int{1, 1, 0}, nil, ended(1, word))
	}
	cases["a run started by hand has listed nothing"] = beside([3]int{1, 0, 1}, nil, set(workflow(1, 7, "workflow_dispatch"), "status", "in_progress"))
	cases["a run of two pull requests has listed nothing"] = beside([3]int{1, 0, 1}, nil, set(open(1, "in_progress"), "pull_requests", []object{{"number": 7}, {"number": 8}}))
	cases["a run ended without a word"] = beside([3]int{1, 0, 1}, nil, ended(1, nil))
	// A run that broke without a red check is answered only by a later one that ran all it listed.
	ran := func(words ...string) []object {
		var out []object
		for i, word := range words {
			out = append(out, action([]string{"test", "label"}[i], word, i+1, 2))
		}
		return out
	}
	cases["a run cancelled, then a newer one passed"] = beside([3]int{3, 0, 0}, ran("success", "success"), ended(1, "cancelled"), one(2))
	cases["a run cancelled, then a newer one that skipped the test"] = beside([3]int{2, 1, 0}, ran("skipped", "success"), ended(1, "cancelled"), one(2))
	cases["a run cancelled, then a newer one passed and listed nothing"] = beside([3]int{1, 1, 0}, nil, ended(1, "cancelled"), one(2))
	// What a red check explains is that check's to hold, so a job that is always skipped holds nothing.
	cases["failed, then passed, with a job that is always skipped"] = beside([3]int{2, 0, 0}, []object{
		action("test", "failure", 1, 1), action("deploy", "skipped", 2, 1), action("test", "success", 3, 2), action("deploy", "skipped", 4, 2),
	}, one(1), one(2))
	rerunBeside := func(want [3]int, conclusion string, attempts map[int][]object, checks ...object) c {
		got := beside(want, checks, set(attempt(1, "completed"), "conclusion", conclusion))
		got.jobs = attempts
		return got
	}
	cases["a re-run passed its test and ended red all the same"] = rerunBeside([3]int{2, 1, 0}, "failure", twice,
		action("test", "failure", 1, 1), action("test", "success", 2, 1))
	cases["a re-run passed with a job that is always skipped"] = rerunBeside([3]int{2, 0, 0}, "success",
		jobs(1, [2]int{1, 1}, [2]int{2, 2}, [2]int{3, 1}, [2]int{4, 2}),
		action("test", "failure", 1, 1), action("test", "success", 2, 1), action("deploy", "skipped", 3, 1), action("deploy", "skipped", 4, 1))
	// A re-run of the failed jobs alone may not list again what the first attempt skipped: a run proves
	// itself by the latest instance of every check it listed in any attempt.
	answered := func(want [3]int, attempts map[int][]object, checks ...object) c {
		got := beside(want, checks, ended(1, "cancelled"), set(attempt(2, "completed"), "conclusion", "success"))
		got.jobs = attempts
		return got
	}
	cases["a run cancelled, then a newer one skipped the test and re-ran the rest"] = answered([3]int{2, 1, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 1}, [2]int{3, 2}),
		action("test", "skipped", 1, 2), action("label", "failure", 2, 2), action("label", "success", 3, 2))
	cases["a run cancelled, then a newer one skipped the test in both attempts"] = answered([3]int{2, 1, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 1}, [2]int{3, 2}, [2]int{4, 2}),
		action("test", "skipped", 1, 2), action("label", "failure", 2, 2), action("test", "skipped", 3, 2), action("label", "success", 4, 2))
	cases["a run cancelled, then a newer one passed the test first and re-ran the rest"] = answered([3]int{3, 0, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 1}, [2]int{3, 2}),
		action("test", "success", 1, 2), action("label", "failure", 2, 2), action("label", "success", 3, 2))
	cases["a run cancelled, then a newer one ran the skipped test when run again"] = answered([3]int{2, 0, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 2}),
		action("test", "skipped", 1, 2), action("test", "success", 2, 2))
	cases["a run cancelled, then a newer one skipped the test when run again"] = answered([3]int{1, 1, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 2}),
		action("test", "success", 1, 2), action("test", "skipped", 2, 2))
	// Which of two jobs of one name was run again cannot be told, so the skipped one may never have run.
	cases["a run cancelled, then a newer one with two jobs of one name, one skipped"] = answered([3]int{2, 1, 0},
		jobs(2, [2]int{1, 1}, [2]int{2, 1}, [2]int{3, 2}),
		action("test", "success", 1, 2), action("test", "skipped", 2, 2), action("test", "success", 3, 2))
	cases["a run cancelled, then a newer one with a job of no known attempt"] = answered([3]int{3, 1, 0},
		jobs(2, [2]int{2, 2}),
		action("test", "success", 1, 2), action("label", "success", 2, 2))
	cases["a run cancelled, then a newer one skipped"] = beside([3]int{1, 1, 0}, nil, ended(1, "cancelled"), ended(2, "skipped"))
	cases["a run cancelled, then a newer one passed without its start"] = beside([3]int{1, 1, 0}, nil, ended(1, "cancelled"), set(one(2), "run_started_at", nil))
	cases["an old run failed again after a newer one passed"] = beside([3]int{1, 1, 0}, nil, set(attempt(1, "completed"), "conclusion", "failure"), one(2))
	cases["a run failed, a newer one runs"] = beside([3]int{1, 0, 1}, nil, ended(1, "failure"), open(2, "in_progress"))
	cases["a run runs, its jobs so far passed"] = beside([3]int{2, 0, 1}, green, open(1, "in_progress"))
	cases["a run failed, its listed jobs passed"] = beside([3]int{2, 1, 0}, green, ended(1, "failure"))
	cases["no check of Actions, a run queued"] = c{statuses: []object{said("ci", "success", 1)}, workflows: []object{open(1, "queued")}, want: [3]int{1, 0, 1}}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			build := func() *hub {
				h := newHub()
				h.pull["mergeable_state"] = "unstable"
				h.runs, h.workflows, h.jobs, h.statuses = c.checks, c.workflows, c.jobs, c.statuses
				if c.set != nil {
					c.set(h)
				}
				h.workflows = concluded(h.workflows, h.runs)
				return h
			}
			got, err := build().client(t).State(context.Background(), repo, "first", 7, nil)
			h := build()
			merged := h.client(t).Merge(context.Background(), repo, "first", 7, head, nil)
			if c.unread {
				if err == nil || merged == nil || len(h.puts()) != 0 {
					t.Errorf("read: %+v, merge %v, sent %v", got, merged, h.puts())
				}
				return
			}
			if have := [3]int{got.Passed, got.Failed, got.Pending}; err != nil || have != c.want {
				t.Errorf("passed, failed, pending %v, want %v: %v", have, c.want, err)
			}
			mergeable := c.want[0] > 0 && c.want[1] == 0 && c.want[2] == 0
			if (merged == nil) != mergeable || (len(h.puts()) == 1) != mergeable {
				t.Errorf("merge %v, sent %v, want merged %v", merged, h.puts(), mergeable)
			}
			// What is only waited for is not refused for good.
			if c.want[1] == 0 && c.want[2] > 0 && errors.Is(merged, forge.ErrRefused) {
				t.Errorf("refused: %v", merged)
			}
		})
	}
}

// A check that was skipped proves nothing, so a run's work is not merged on such alone.
func TestSkippedChecksAloneMergeNothing(t *testing.T) {
	t.Parallel()
	h := newHub()
	h.runs = []object{run("a", "completed", "skipped", 1, 1, 1), run("b", "completed", "neutral", 2, 1, 1)}
	err := h.client(t).Merge(context.Background(), repo, "first", 7, head, nil)
	if !errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
		t.Errorf("%v, sent %v", err, h.puts())
	}
}
