package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

var head = strings.Repeat("ab", 20)

type object = map[string]any

// hub is a GitHub with one pull request.
type hub struct {
	mu                  sync.Mutex
	pull, repo          object
	runs, statuses      []object
	total               *int // of check runs, when the server says another number than it lists
	runsCode, statsCode int
	merge               http.HandlerFunc
	// The workflow runs of the head commit, and what asking for them answers instead.
	workflows   []object
	actionsCode int
	// The jobs of a workflow run, of all its attempts, by the run's id.
	jobs     map[int][]object
	jobsCode int
	asked    []string
	sent     []object
}

func newHub() *hub {
	return &hub{
		pull: object{"number": 7, "state": "open", "merged": false, "draft": false, "mergeable": true,
			"mergeable_state": "clean", "head": object{"sha": head}, "base": object{"ref": "main"}},
		repo:  object{"default_branch": "main", "allow_merge_commit": true, "allow_squash_merge": true, "allow_rebase_merge": true},
		merge: answer(200, `{"merged":true,"sha":"x"}`),
	}
}

func run(name, status string, conclusion any, id, suite, app int) object {
	return object{"name": name, "status": status, "conclusion": conclusion, "id": id,
		"check_suite": object{"id": suite}, "app": object{"id": app}, "started_at": minute(id)}
}

// minute is a time of the commit's checks, in the form GitHub gives.
func minute(n int) string {
	return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute).Format(time.RFC3339)
}

// latest is what GitHub lists under filter=latest: of a name in one suite of one app the last check
// run alone, so that an earlier attempt of a re-run is not to be seen.
func latest(all []object) []object {
	of := func(c object) string {
		return fmt.Sprint(c["name"], c["app"].(object)["id"], c["check_suite"].(object)["id"])
	}
	newest := map[string]int{}
	for _, c := range all {
		newest[of(c)] = max(newest[of(c)], c["id"].(int))
	}
	return slices.DeleteFunc(slices.Clone(all), func(c object) bool { return newest[of(c)] != c["id"].(int) })
}

func said(context, state string, id int) object {
	return object{"context": context, "state": state, "id": id}
}

// puts are the bodies of the merges asked for. A dropped connection orders nothing between the
// server and the test, so they are read under the lock.
func (h *hub) puts() []object {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sent)
}

// page is the slice of a list that a request asks for.
func page(r *http.Request, all []object) []object {
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	number, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if size == 0 {
		size = 30
	}
	from := (max(number, 1) - 1) * size
	if from >= len(all) {
		return []object{}
	}
	return all[from:min(from+size, len(all))]
}

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/repos/owner/name")
	h.asked = append(h.asked, r.Method+" "+path)
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	switch r.Method + " " + path {
	case "GET ":
		reply(h.repo)
	case "GET /pulls/7":
		reply(h.pull)
	case "GET /commits/" + head + "/check-runs":
		if h.runsCode != 0 {
			answer(h.runsCode, `{"message":"Resource not accessible by personal access token"}`)(w, r)
			return
		}
		listed := h.runs
		switch r.URL.Query().Get("filter") {
		case "all":
		case "latest":
			listed = latest(listed)
		default:
			w.WriteHeader(400)
			return
		}
		total := len(listed)
		if h.total != nil {
			total = *h.total
		}
		reply(object{"total_count": total, "check_runs": page(r, listed)})
	case "GET /commits/" + head + "/statuses":
		if h.statsCode != 0 {
			answer(h.statsCode, `{"message":"Resource not accessible by personal access token"}`)(w, r)
			return
		}
		reply(page(r, h.statuses))
	case "GET /actions/runs":
		if h.actionsCode != 0 {
			answer(h.actionsCode, `{"message":"Resource not accessible by personal access token"}`)(w, r)
			return
		}
		if r.URL.Query().Get("head_sha") != head {
			w.WriteHeader(400)
			return
		}
		total := len(h.workflows)
		if h.total != nil {
			total = *h.total
		}
		reply(object{"total_count": total, "workflow_runs": page(r, h.workflows)})
	case "PUT /pulls/7/merge":
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		h.sent = append(h.sent, body)
		h.merge(w, r)
	default:
		var id int
		if n, _ := fmt.Sscanf(path, "/actions/runs/%d/jobs", &id); n != 1 || r.Method != "GET" {
			w.WriteHeader(404)
			return
		}
		if h.jobsCode != 0 {
			answer(h.jobsCode, `{"message":"Resource not accessible by personal access token"}`)(w, r)
			return
		}
		if r.URL.Query().Get("filter") != "all" {
			w.WriteHeader(400)
			return
		}
		reply(object{"total_count": len(h.jobs[id]), "jobs": page(r, h.jobs[id])})
	}
}

func (h *hub) client(t *testing.T) *Forge {
	t.Helper()
	f, _ := client(t, h.ServeHTTP)
	return f
}

func TestMergesOnlyAVerifiedCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	state := func(t *testing.T, h *hub) (forge.State, error) {
		t.Helper()
		return h.client(t).State(ctx, repo, "first", 7, nil)
	}
	merge := func(t *testing.T, h *hub) error {
		t.Helper()
		if h.runs == nil {
			h.runs = []object{run("build", "completed", "success", 1, 1, 1)}
		}
		return h.client(t).Merge(ctx, repo, "first", 7, head, nil)
	}

	t.Run("how checks count", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		conclusions := []any{"success", "failure", "cancelled", "timed_out", "action_required", "startup_failure",
			"skipped", "neutral", "stale", "of its own", nil}
		for i, c := range conclusions {
			h.runs = append(h.runs, run("c"+strconv.Itoa(i), "completed", c, i+1, 1, 1))
		}
		for i, status := range []string{"queued", "in_progress", "waiting", "requested", "pending"} {
			h.runs = append(h.runs, run("s"+strconv.Itoa(i), status, nil, 100+i, 1, 1))
		}
		h.statuses = []object{said("a", "success", 4), said("b", "failure", 3), said("c", "error", 2),
			said("d", "pending", 1), said("e", "of its own", 5)}
		got, err := state(t, h)
		want := forge.State{Head: head, Base: "main", Passed: 1 + 1, Failed: 5 + 2, Pending: 3 + 5 + 2,
			Red: []string{"b", "c", "c1", "c2", "c3", "c4", "c5"}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%+v, want %+v: %v", got, want, err)
		}
	})

	t.Run("only the latest of a name", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		h.runs = []object{
			run("build", "completed", "failure", 1, 1, 1), run("build", "completed", "success", 2, 1, 1),
			// The same name in another suite or app is another check.
			run("build", "completed", "success", 3, 2, 1), run("build", "completed", "failure", 4, 3, 2),
		}
		h.statuses = []object{said("ci", "success", 9), said("ci", "failure", 8), said("lint", "failure", 7), said("lint", "success", 6)}
		got, err := state(t, h)
		if err != nil || got.Passed != 3 || got.Failed != 2 || got.Pending != 0 {
			t.Errorf("%+v %v", got, err)
		}
	})

	t.Run("every page", func(t *testing.T) {
		t.Parallel()
		h := newHub()
		for i := range 250 {
			h.runs = append(h.runs, run("r"+strconv.Itoa(i), "completed", "success", i+1, 1, 1))
			h.statuses = append(h.statuses, said("s"+strconv.Itoa(i), "success", 1000-i))
		}
		h.runs[249] = run("late", "completed", "failure", 999, 1, 1)
		h.statuses[249] = said("late", "pending", 1)
		got, err := state(t, h)
		if err != nil || got.Passed != 498 || got.Failed != 1 || got.Pending != 1 {
			t.Errorf("%+v %v", got, err)
		}
	})

	for name, spoil := range map[string]func(*hub){
		"checks that may not be read":   func(h *hub) { h.runsCode = 403 },
		"statuses that may not be read": func(h *hub) { h.statsCode = 403 },
		"checks that are not answered":  func(h *hub) { h.runsCode = 502 },
		"more check runs than are read": func(h *hub) {
			for i := range 1100 {
				h.runs = append(h.runs, run("r"+strconv.Itoa(i), "completed", "success", i+1, 1, 1))
			}
		},
		"more statuses than are read": func(h *hub) {
			for i := range 1100 {
				h.statuses = append(h.statuses, said("s"+strconv.Itoa(i), "success", i+1))
			}
		},
		"fewer check runs than counted": func(h *hub) {
			total := 2
			h.total, h.runs = &total, []object{run("a", "completed", "success", 1, 1, 1)}
		},
		"no head":                 func(h *hub) { h.pull["head"] = object{} },
		"a state of its own":      func(h *hub) { h.pull["state"] = "" },
		"a pull request not seen": func(h *hub) { h.pull = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHub()
			spoil(h)
			if got, err := state(t, h); err == nil || !reflect.DeepEqual(got, forge.State{}) {
				t.Errorf("%+v %v", got, err)
			}
		})
	}

	t.Run("how the pull request stands", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]struct {
			set  object
			want forge.State
		}{
			"a draft":       {object{"draft": true, "mergeable_state": "draft"}, forge.State{Draft: true}},
			"a conflict":    {object{"mergeable": false, "mergeable_state": "dirty"}, forge.State{Conflict: true}},
			"blocked":       {object{"mergeable_state": "blocked"}, forge.State{Blocked: true}},
			"behind":        {object{"mergeable_state": "behind"}, forge.State{Behind: true}},
			"not known yet": {object{"mergeable": nil, "mergeable_state": "unknown"}, forge.State{}},
			"closed":        {object{"state": "closed"}, forge.State{Closed: true}},
			"merged":        {object{"state": "closed", "merged": true, "mergeable_state": "unknown"}, forge.State{Merged: true}},
		} {
			h := newHub()
			maps.Copy(h.pull, c.set)
			c.want.Head = head
			// Nothing is decided any more about one that is merged or closed.
			if !c.want.Closed && !c.want.Merged {
				c.want.Base = "main"
			}
			if got, err := state(t, h); err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s: %+v %v", name, got, err)
			}
		}
	})

	t.Run("the commit and the method", func(t *testing.T) {
		t.Parallel()
		for method, repo := range map[string]object{
			"merge":  {"allow_merge_commit": true, "allow_squash_merge": true, "allow_rebase_merge": true},
			"squash": {"allow_merge_commit": false, "allow_squash_merge": true, "allow_rebase_merge": true},
			"rebase": {"allow_merge_commit": false, "allow_squash_merge": false, "allow_rebase_merge": true},
		} {
			h := newHub()
			maps.Copy(h.repo, repo)
			if err := merge(t, h); err != nil {
				t.Errorf("%s: %v", method, err)
			}
			if len(h.puts()) != 1 || !maps.Equal(h.puts()[0], object{"sha": head, "merge_method": method}) {
				t.Errorf("%s: sent %v", method, h.puts())
			}
		}
		for name, repo := range map[string]object{
			"none":     {"allow_merge_commit": false, "allow_squash_merge": false, "allow_rebase_merge": false},
			"not told": {},
		} {
			h := newHub()
			h.repo = maps.Clone(repo)
			h.repo["default_branch"] = "main"
			if err := merge(t, h); !errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
				t.Errorf("%s: %v, sent %v", name, err, h.puts())
			}
		}
	})

	t.Run("what may not be merged is not asked for", func(t *testing.T) {
		t.Parallel()
		// An account with the right to bypass a branch's rules would be let through by the API, so
		// these are not left to it.
		for name, set := range map[string]object{
			"another base":   {"base": object{"ref": "production"}},
			"no base":        {"base": object{}},
			"another commit": {"head": object{"sha": strings.Repeat("cd", 20)}},
			"blocked":        {"mergeable_state": "blocked"},
			"a draft":        {"draft": true},
			"closed":         {"state": "closed"},
		} {
			h := newHub()
			maps.Copy(h.pull, set)
			if err := merge(t, h); !errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
				t.Errorf("%s: %v, sent %v", name, err, h.puts())
			}
		}
		dirty := newHub()
		dirty.pull["mergeable_state"] = "dirty"
		if err := merge(t, dirty); !errors.Is(err, forge.ErrConflict) || len(dirty.puts()) != 0 {
			t.Errorf("a conflict: %v, sent %v", err, dirty.puts())
		}
		// Behind passes by itself: the branch is brought up to date.
		behind := newHub()
		behind.pull["mergeable_state"] = "behind"
		if err := merge(t, behind); err == nil || errors.Is(err, forge.ErrRefused) || executors.FailureOf(err).Kind != executors.Network || len(behind.puts()) != 0 {
			t.Errorf("behind: %v, sent %v", err, behind.puts())
		}
		h := newHub()
		h.pull["mergeable_state"] = "unknown"
		if err := merge(t, h); err == nil || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) || len(h.puts()) != 0 {
			t.Errorf("not known yet: %v, sent %v", err, h.puts())
		}
		for _, commit := range []string{"", "main", head[:12]} {
			h := newHub()
			if err := h.client(t).Merge(ctx, repo, "first", 7, commit, nil); err == nil || len(h.asked) != 0 {
				t.Errorf("%q: %v, asked %v", commit, err, h.asked)
			}
		}
		h = newHub()
		h.pull["state"], h.pull["merged"], h.pull["mergeable_state"] = "closed", true, "unknown"
		if err := merge(t, h); err != nil || len(h.puts()) != 0 {
			t.Errorf("merged already: %v, sent %v", err, h.puts())
		}
		for _, state := range []string{"unstable", "has_hooks"} {
			h := newHub()
			h.pull["mergeable_state"] = state
			if err := merge(t, h); err != nil || len(h.puts()) != 1 {
				t.Errorf("%s: %v, sent %v", state, err, h.puts())
			}
		}
	})

	t.Run("the checks are read again", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]struct {
			spoil   func(*hub)
			refused bool
		}{
			"one failed":     {func(h *hub) { h.runs = append(h.runs, run("lint", "completed", "failure", 2, 1, 1)) }, true},
			"none ran":       {func(h *hub) { h.runs = []object{} }, true},
			"one runs":       {func(h *hub) { h.runs = append(h.runs, run("lint", "in_progress", nil, 2, 1, 1)) }, false},
			"not to be read": {func(h *hub) { h.runsCode = 502 }, false},
		} {
			h := newHub()
			h.pull["mergeable_state"] = "unstable"
			c.spoil(h)
			if err := merge(t, h); err == nil || errors.Is(err, forge.ErrRefused) != c.refused || errors.Is(err, forge.ErrUnknown) || len(h.puts()) != 0 {
				t.Errorf("%s: %v, sent %v", name, err, h.puts())
			}
		}
	})

	t.Run("refusals", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("and more. ", 100)
		for _, code := range []int{405, 409, 422, 403} {
			h := newHub()
			body, _ := json.Marshal(object{"message": "Required review\nis missing for ghp_" + strings.Repeat("a1", 20) + " " + token + " " + long})
			h.merge = answer(code, string(body))
			err := merge(t, h)
			if !errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) {
				t.Errorf("%d: %v", code, err)
				continue
			}
			if m := err.Error(); !strings.Contains(m, "Required review is missing") || strings.ContainsAny(m, "\r\n{") ||
				strings.Contains(m, "ghp_a1") || strings.Contains(m, token) || len(m) > 500 {
				t.Errorf("%d: says %q", code, m)
			}
			if len(h.puts()) != 1 {
				t.Errorf("%d: asked %d times", code, len(h.puts()))
			}
		}
		h := newHub()
		h.merge = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "60")
			answer(403, `{"message":"secondary rate limit"}`)(w, r)
		}
		if err := merge(t, h); err == nil || errors.Is(err, forge.ErrRefused) || executors.FailureOf(err).Kind != executors.Network {
			t.Errorf("rate limit: %v", err)
		}
	})

	t.Run("an answer that is lost", func(t *testing.T) {
		t.Parallel()
		for name, handler := range map[string]http.HandlerFunc{
			"500": answer(500, ``), "503": answer(503, `{"message":"x"}`),
			"dropped": func(w http.ResponseWriter, _ *http.Request) {
				if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
					c.Close()
				}
			},
			"broken off": func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "99")
				io.WriteString(w, `{`)
			},
			"unreadable":  answer(200, `{"mer`),
			"says it not": answer(200, `{"merged":false}`),
		} {
			h := newHub()
			h.merge = handler
			if err := merge(t, h); !errors.Is(err, forge.ErrUnknown) || errors.Is(err, forge.ErrRefused) {
				t.Errorf("%s: %v", name, err)
			}
			if len(h.puts()) != 1 {
				t.Errorf("%s: asked %d times", name, len(h.puts()))
			}
		}
	})
}

// A change of the team's file is merged where no check runs. A check that failed or still runs holds
// it, and a run's merge takes none of it.
func TestMergesWithoutAnyCheckOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		runs    []object
		merged  bool
		refused bool
	}{
		"none ran":       {nil, true, false},
		"only skipped":   {[]object{run("a", "completed", "skipped", 1, 1, 1)}, true, false},
		"one failed":     {[]object{run("a", "completed", "failure", 1, 1, 1)}, false, true},
		"one has no end": {[]object{run("a", "in_progress", nil, 1, 1, 1)}, false, false},
	} {
		h := newHub()
		h.runs = c.runs
		err := h.client(t).MergeUnchecked(ctx, repo, "first", 7, head)
		if (err == nil) != c.merged || errors.Is(err, forge.ErrRefused) != c.refused || (len(h.puts()) == 1) != c.merged {
			t.Errorf("%s: %v, sent %v", name, err, h.puts())
		}
	}
	h := newHub()
	if err := h.client(t).Merge(ctx, repo, "first", 7, head, nil); !errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
		t.Errorf("a run's merge: %v, sent %v", err, h.puts())
	}
}

// The commits of a pull request are read page by page, as many as GitHub ever shows: the run's commit
// beyond them is not known to be there, and a list that cannot be read is no answer.
func TestTheCommitsOfAMergedPullRequest(t *testing.T) {
	t.Parallel()
	commits := func(n, ours int) (all []object) {
		for i := range n {
			sha := fmt.Sprintf("%040x", i+1)
			if i == ours {
				sha = head
			}
			all = append(all, object{"sha": sha})
		}
		return all
	}
	for name, c := range map[string]struct {
		all    []object
		holds  bool
		pages  int
		broken bool
	}{
		"on the second page":        {all: commits(150, 130), holds: true, pages: 2},
		"not among them":            {all: commits(150, -1), pages: 2},
		"the last GitHub shows":     {all: commits(250, 249), holds: true, pages: 3},
		"beyond the ones it shows":  {all: commits(250, -1), pages: 3},
		"a page that cannot be had": {all: commits(150, 130), broken: true, pages: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHub()
			h.pull["state"], h.pull["merged"], h.pull["merged_at"] = "closed", true, minute(1)
			h.pull["head"] = object{"sha": strings.Repeat("cd", 20)}
			asked := 0
			f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/pulls/7/commits") {
					h.ServeHTTP(w, r)
					return
				}
				asked++
				if c.broken && r.URL.Query().Get("page") != "1" {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				// GitHub lists 250 of them at the most.
				json.NewEncoder(w).Encode(page(r, c.all[:min(len(c.all), 250)]))
			})
			got, err := f.Ending(context.Background(), repo, "first", 7, head)
			if (err != nil) != c.broken || got.Holds != c.holds || got.Merged == c.broken || asked != c.pages {
				t.Errorf("%+v %v, %d pages", got, err, asked)
			}
		})
	}
}

// Whether checks run is told by the newest three pull requests of the repository itself, and a check
// that was skipped is none.
func TestWhetherChecksRun(t *testing.T) {
	t.Parallel()
	sha := func(n int) string { return strings.Repeat(strconv.Itoa(n), 40) }
	for name, c := range map[string]struct {
		// words are how the one check of each pull request stands, the newest first; "" is none.
		words  []string
		forks  int
		broken bool
		// on is the branch the run of the check was of, "work" unless it says.
		on   string
		want forge.ChecksRun
	}{
		"none is there":             {},
		"main's own, moved to it":   {words: []string{"success"}, on: "main", want: forge.ChecksRun{Looked: 1}},
		"the newest has one":        {words: []string{"success", ""}, want: forge.ChecksRun{Seen: true, Looked: 1}},
		"a red one is one":          {words: []string{"", "failure"}, want: forge.ChecksRun{Seen: true, Looked: 2}},
		"none, on two":              {words: []string{"", ""}, want: forge.ChecksRun{Looked: 2}},
		"skipped ones alone":        {words: []string{"skipped"}, want: forge.ChecksRun{Looked: 1}},
		"the fourth is not read":    {words: []string{"", "", "", "success"}, want: forge.ChecksRun{Looked: 3}},
		"forks are passed over":     {words: []string{"success", "", "success"}, forks: 1, want: forge.ChecksRun{Seen: true, Looked: 2}},
		"checks that cannot be had": {words: []string{""}, broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
				path, query := strings.TrimPrefix(r.URL.Path, "/repos/owner/name"), r.URL.Query()
				switch {
				case path == "/pulls":
					if query.Get("state") != "all" || query.Get("base") != "main" || query.Get("sort") != "created" || query.Get("direction") != "desc" {
						t.Errorf("asked for %s", r.URL.RawQuery)
					}
					all := []object{}
					for i := range c.words {
						from := "owner/name"
						if i < c.forks {
							from = "stranger/name"
						}
						all = append(all, object{"number": 9 - i, "head": object{"sha": sha(i), "repo": object{"full_name": from}}, "base": object{"ref": "main"}})
					}
					json.NewEncoder(w).Encode(page(r, all))
				case strings.HasSuffix(path, "/check-runs") && c.broken:
					w.WriteHeader(http.StatusInternalServerError)
				case strings.HasSuffix(path, "/check-runs"):
					i, _ := strconv.Atoi(strings.Split(path, "/")[2][:1])
					runs := []object{}
					if c.words[i] != "" {
						one := run("test", "completed", c.words[i], 1, 1, 1)
						one["app"] = object{"id": 1, "slug": "github-actions"}
						runs = append(runs, one)
					}
					json.NewEncoder(w).Encode(object{"total_count": len(runs), "check_runs": runs})
				case strings.HasSuffix(path, "/statuses"):
					io.WriteString(w, "[]")
				case path == "/actions/runs":
					i, _ := strconv.Atoi(query.Get("head_sha")[:1])
					flows := []object{}
					if c.words[i] != "" {
						flows = append(flows, object{"id": 1, "check_suite_id": 1, "workflow_id": 1, "event": "push", "head_branch": cmp.Or(c.on, "work"),
							"status": "completed", "conclusion": c.words[i], "run_attempt": 1})
					}
					json.NewEncoder(w).Encode(object{"total_count": len(flows), "workflow_runs": flows})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			})
			if got, err := f.ChecksRun(context.Background(), repo, "first", "main"); (err != nil) != c.broken || got != c.want {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

// A required name is proven only where every check of that name on the commit succeeded, of whatever app and
// a status too, and it is read again right before the merge.
func TestARequiredCheckHasToSucceed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	other := run("build", "completed", "success", 2, 2, 2)
	ok := run("checks", "completed", "success", 1, 1, 1)
	for name, c := range map[string]struct {
		runs, statuses []object
		missing        bool
	}{
		"it passed":            {runs: []object{ok}},
		"none of that name":    {runs: []object{other}, missing: true},
		"skipped":              {runs: []object{other, run("checks", "completed", "skipped", 1, 1, 1)}, missing: true},
		"neutral":              {runs: []object{other, run("checks", "completed", "neutral", 1, 1, 1)}, missing: true},
		"one of two skipped":   {runs: []object{ok, run("checks", "completed", "skipped", 3, 3, 3)}, missing: true},
		"two that passed":      {runs: []object{ok, run("checks", "completed", "success", 3, 3, 3)}},
		"a repeat that passed": {runs: []object{run("checks", "completed", "failure", 1, 1, 1), run("checks", "completed", "success", 2, 1, 1)}},
		"a status of the name": {runs: []object{other}, statuses: []object{said("checks", "success", 1)}},
		"a status beside it":   {runs: []object{ok}, statuses: []object{said("checks", "neutral", 1)}, missing: true},
		"the name in a longer": {runs: []object{run("checks (linux)", "completed", "success", 1, 1, 1)}, missing: true},
	} {
		h := newHub()
		h.runs, h.statuses = c.runs, c.statuses
		var want []string
		if c.missing {
			want = []string{"checks"}
		}
		got, err := h.client(t).State(ctx, repo, "first", 7, []string{"checks"})
		if err != nil || !reflect.DeepEqual(got.Missing, want) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		err = h.client(t).Merge(ctx, repo, "first", 7, head, []string{"checks"})
		if c.missing != errors.Is(err, forge.ErrRefused) || c.missing != (len(h.puts()) == 0) {
			t.Errorf("%s: merge %v, sent %v", name, err, h.puts())
		}
	}
	// One that still runs is waited for, and is no refusal.
	h := newHub()
	h.runs = []object{other, run("checks", "in_progress", nil, 1, 1, 1)}
	if err := h.client(t).Merge(ctx, repo, "first", 7, head, []string{"checks"}); err == nil || errors.Is(err, forge.ErrRefused) || len(h.puts()) != 0 {
		t.Errorf("running: %v", err)
	}
}
