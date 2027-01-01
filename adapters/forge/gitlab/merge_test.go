package gitlab

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

var (
	head   = strings.Repeat("ab", 20)
	other  = strings.Repeat("cd", 20)
	joined = strings.Repeat("ee", 20)
)

type server = gitlabtest.Server

// ready is a GitLab whose merge request 1 holds head, may be merged and has no pipeline yet.
func ready(t *testing.T) (*Forge, *server) {
	t.Helper()
	f, s, _ := client(t)
	s.Add("work", "main", "opened", head, gitlabtest.ProjectID)
	return f, s
}

// pipe places a pipeline of the branch with one passed job.
func pipe(s *server, sha, status string, change ...func(*gitlabtest.Pipeline)) {
	p := gitlabtest.Pipeline{SHA: sha, Ref: "work", Status: status, Source: "push", Jobs: []gitlabtest.Job{{Status: "success"}}}
	for _, c := range change {
		c(&p)
	}
	s.AddPipeline(p)
}

func child(p *gitlabtest.Pipeline) { p.Source = "parent_pipeline" }

// result places a pipeline of a merged result, on a commit with these parents.
func result(s *server, status string, parents ...string) {
	s.Commits[joined] = parents
	pipe(s, joined, status, func(p *gitlabtest.Pipeline) { p.Ref, p.Source = gitlabtest.MergeRef(1), "merge_request_event" })
}

func jobs(all ...gitlabtest.Job) func(*gitlabtest.Pipeline) {
	return func(p *gitlabtest.Pipeline) { p.Jobs = all }
}

// shows replaces a field of what is shown of the merge request.
func shows(s *server, name string, value any) {
	if s.Merges[0].Set == nil {
		s.Merges[0].Set = map[string]any{}
	}
	s.Merges[0].Set[name] = value
}

// ended holds a merge to what is wanted of it: "" is merged, "no …" is refused and "again …" is to be
// tried again, both with nothing merged and the words in the error.
func ended(t *testing.T, s *server, err error, want string) {
	t.Helper()
	kind, words, _ := strings.Cut(want, " ")
	s.Lock()
	defer s.Unlock()
	switch {
	case kind == "":
		if err != nil || s.MergeCalls != 1 || s.Merges[0].State != "merged" {
			t.Errorf("not merged: %v, %d asked", err, s.MergeCalls)
		}
		return
	case err == nil || !strings.Contains(err.Error(), words):
		t.Errorf("want %q: %v", want, err)
	case kind == "no" && !errors.Is(err, forge.ErrRefused):
		t.Errorf("no refusal: %v", err)
	case kind == "clash" && !errors.Is(err, forge.ErrConflict):
		t.Errorf("no conflict: %v", err)
	case kind == "again" && (errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) || executors.FailureOf(err).Kind != executors.Network):
		t.Errorf("not to be tried again: %v", err)
	}
	if s.MergeCalls != 0 {
		t.Errorf("%d merges were asked", s.MergeCalls)
	}
}

func TestPipelinesDecideAMerge(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set                     func(*server)
		passed, failed, pending int
		merge                   string
	}{
		"a passed one":       {set: func(s *server) { pipe(s, head, "success") }, passed: 1},
		"running":            {set: func(s *server) { pipe(s, head, "running") }, pending: 1, merge: "again has not ended"},
		"manual":             {set: func(s *server) { pipe(s, head, "manual") }, pending: 1, merge: "again has not ended"},
		"a word of its own":  {set: func(s *server) { pipe(s, head, "someday") }, pending: 1, merge: "again has not ended"},
		"failed":             {set: func(s *server) { pipe(s, head, "failed") }, failed: 1, merge: "no a check failed"},
		"canceled":           {set: func(s *server) { pipe(s, head, "canceled") }, failed: 1, merge: "no a check failed"},
		"canceling":          {set: func(s *server) { pipe(s, head, "canceling") }, failed: 1, merge: "no a check failed"},
		"every job skipped":  {set: func(s *server) { pipe(s, head, "success", jobs(gitlabtest.Job{Status: "skipped"})) }, merge: "no no check ran"},
		"an allowed failure": {set: func(s *server) { pipe(s, head, "success", jobs(gitlabtest.Job{Status: "failed", AllowFailure: true})) }, merge: "no no check ran"},
		"a job run again":    {set: func(s *server) { pipe(s, head, "success", jobs(gitlabtest.Job{Status: "success", Retried: true})) }, merge: "no no check ran"},
		"a trigger alone":    {set: func(s *server) { pipe(s, head, "success", jobs(gitlabtest.Job{Status: "success", Trigger: true})) }, merge: "no no check ran"},
		"an external check": {set: func(s *server) {
			pipe(s, head, "success", jobs(), func(p *gitlabtest.Pipeline) { p.Source = "external" })
		}, passed: 1},
		"a new green one beside a red one": {set: func(s *server) { pipe(s, head, "failed"); pipe(s, head, "success") }, passed: 1, failed: 1, merge: "no a check failed"},
		"a red child":                      {set: func(s *server) { pipe(s, head, "failed", child); pipe(s, head, "success") }, passed: 1, failed: 1, merge: "no a check failed"},
		"a red merged result":              {set: func(s *server) { result(s, "failed", other, head); pipe(s, head, "success") }, passed: 1, failed: 1, merge: "no a check failed"},
		"a green merged result":            {set: func(s *server) { result(s, "success", other, head) }, passed: 1},
		"a running child of a merged result": {set: func(s *server) {
			pipe(s, joined, "running", child)
			result(s, "success", other, head)
		}, passed: 1, pending: 1, merge: "again has not ended"},
		"a commit pushed on top of ours":   {set: func(s *server) { result(s, "success", head, other); shows(s, "head_pipeline", nil) }, merge: "no no check ran"},
		"a merged result of three parents": {set: func(s *server) { result(s, "success", other, head, other); shows(s, "head_pipeline", nil) }, merge: "no no check ran"},
		"a pipeline of a merge train": {set: func(s *server) {
			pipe(s, head, "success", func(p *gitlabtest.Pipeline) { p.Ref = "refs/merge-requests/1/train" })
			shows(s, "head_pipeline", nil)
		}, merge: "no no check ran"},
		"a red one of a branch named train": {set: func(s *server) {
			pipe(s, head, "failed", func(p *gitlabtest.Pipeline) { p.Ref = "task/train" })
			pipe(s, head, "success", func(p *gitlabtest.Pipeline) { p.Ref = "refs/merge-requests/1/head" })
		}, passed: 1, failed: 1, merge: "no a check failed"},
		"a merged result whose commit is gone": {set: func(s *server) {
			result(s, "failed", other, head)
			delete(s.Commits, joined)
			pipe(s, head, "success")
		}, passed: 1, pending: 1, merge: "again has not ended"},
		"a merged result of no known time": {set: func(s *server) {
			result(s, "failed", other, head)
			s.Pipelines[0].Created = "yesterday"
			pipe(s, head, "success")
		}, passed: 1, pending: 1, merge: "again has not ended"},
		"the pipeline of the commit before":  {set: func(s *server) { pipe(s, other, "success"); shows(s, "head_pipeline", map[string]any{"id": 500}) }, pending: 1, merge: "again has not ended"},
		"a head pipeline beside a green one": {set: func(s *server) { pipe(s, head, "success"); shows(s, "head_pipeline", map[string]any{"id": 999}) }, passed: 1, pending: 1, merge: "again has not ended"},
		"skipped, as by ci skip":             {set: func(s *server) { pipe(s, head, "skipped") }, merge: "no no check ran"},
		"none at all":                        {set: func(*server) {}, merge: "no no check ran"},
		"more than a page": {set: func(s *server) {
			pipe(s, head, "failed")
			for range 100 {
				pipe(s, head, "skipped")
			}
		}, failed: 1, merge: "no a check failed"},
		"old merged results whose commits are gone": {set: func(s *server) {
			s.Merges[0].SHA, s.Merges[0].Versions = other, nil
			s.Push(1, other)
			pipe(s, joined, "failed", func(p *gitlabtest.Pipeline) { p.Ref = gitlabtest.MergeRef(1) })
			s.Push(1, head)
			pipe(s, head, "success")
		}, passed: 1},
		"a merged result whose commit is not served": {set: func(s *server) {
			result(s, "success", other, head)
			delete(s.Commits, joined)
		}, pending: 1, merge: "again has not ended"},
		"a merged result of no readable time": {set: func(s *server) {
			result(s, "success", other, head)
			s.Pipelines[0].Created = "lately"
		}, pending: 1, merge: "again has not ended"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			c.set(s)
			got, err := f.State(ctx, repo, "ada", 1, nil)
			want := forge.State{Head: head, Base: "main", Passed: c.passed, Failed: c.failed, Pending: c.pending,
				// No pipeline here lists a job that broke it.
				Unnamed: c.failed}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%+v, want %+v: %v", got, want, err)
			}
			ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), c.merge)
		})
	}
}

func TestMergeUncheckedTakesOnlyACommitWithoutChecks(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set   func(*server)
		merge string
	}{
		"no pipeline":   {set: func(*server) {}},
		"ci skip":       {set: func(s *server) { pipe(s, head, "skipped") }},
		"CI turned off": {set: func(s *server) { s.Info["builds_access_level"] = "disabled" }},
		"a red one":     {set: func(s *server) { pipe(s, head, "failed") }, merge: "no a check failed"},
		"a running one": {set: func(s *server) { pipe(s, head, "running") }, merge: "again has not ended"},
		"not yet read":  {set: func(s *server) { shows(s, "head_pipeline", map[string]any{"id": 999}) }, merge: "again has not ended"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			c.set(s)
			ended(t, s, f.MergeUnchecked(ctx, repo, "ada", 1, head), c.merge)
		})
	}
}

func TestCITurnedOffIsNoError(t *testing.T) {
	t.Parallel()
	f, s := ready(t)
	s.Info["builds_access_level"] = "disabled"
	if got, err := f.State(ctx, repo, "ada", 1, nil); err != nil || !reflect.DeepEqual(got, forge.State{Head: head, Base: "main"}) {
		t.Errorf("%+v %v", got, err)
	}
	ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), "no no check ran")
}

// at answers the requests whose path ends so, and leaves the others to the server.
func at(end string, answer http.HandlerFunc) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, end) {
			return false
		}
		answer(w, r)
		return true
	}
}

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		io.WriteString(w, body)
	}
}

func TestWhatCannotBeReadIsNeverGreen(t *testing.T) {
	t.Parallel()
	broken := func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	for name, spoil := range map[string]func(*server){
		"the project":                  func(s *server) { s.Answer = at("/projects/g/s/p", status(403, "{}")) },
		"the pipelines of the commit":  func(s *server) { s.Answer = at("/p/pipelines", status(403, "{}")) },
		"the pipelines of the request": func(s *server) { s.Answer = at("/1/pipelines", status(403, "{}")) },
		"the children": func(s *server) {
			s.Answer = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Query().Get("source") != "parent_pipeline" {
					return false
				}
				status(500, "{}")(w, r)
				return true
			}
		},
		"the jobs":                      func(s *server) { s.Answer = at("/jobs", status(403, "{}")) },
		"the versions":                  func(s *server) { s.Answer = at("/versions", status(403, "{}")) },
		"the commit of a merged result": func(s *server) { s.Answer = at("/commits/"+joined, status(403, "{}")) },
		"a broken connection":           func(s *server) { s.Answer = at("/commits/"+joined, broken) },
		"an answer of no sense":         func(s *server) { s.Answer = at("/jobs", status(200, "<html>")) },
		"a list that does not end": func(s *server) {
			for range 1001 {
				pipe(s, head, "skipped")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			result(s, "success", other, head)
			spoil(s)
			got, err := f.State(ctx, repo, "ada", 1, nil)
			if err == nil || errors.Is(err, forge.ErrRefused) || !reflect.DeepEqual(got, forge.State{}) {
				t.Errorf("%+v %v", got, err)
			}
			if err := f.Merge(ctx, repo, "ada", 1, head, nil); err == nil || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) {
				t.Errorf("%v", err)
			}
			s.Lock()
			defer s.Unlock()
			if s.MergeCalls != 0 {
				t.Errorf("%d merges were asked", s.MergeCalls)
			}
		})
	}
}

func TestWhatGitLabSaysOfTheRequest(t *testing.T) {
	t.Parallel()
	word := func(w string) func(*server) { return func(s *server) { shows(s, "detailed_merge_status", w) } }
	for name, c := range map[string]struct {
		set   func(*server)
		state forge.State
		merge string
	}{
		"mergeable":            {set: word("mergeable")},
		"conflict":             {set: word("conflict"), state: forge.State{Conflict: true}, merge: "clash conflicts"},
		"has conflicts beside": {set: func(s *server) { shows(s, "has_conflicts", true) }, state: forge.State{Conflict: true}, merge: "clash conflicts"},
		"need rebase":          {set: word("need_rebase"), state: forge.State{Behind: true}, merge: "again behind"},
		"draft status":         {set: word("draft_status"), state: forge.State{Draft: true}, merge: "no draft"},
		"a draft":              {set: func(s *server) { shows(s, "draft", true) }, state: forge.State{Draft: true}, merge: "no draft"},
		"checking":             {set: word("checking"), merge: "again GitLab has not"},
		"unchecked":            {set: word("unchecked"), merge: "again GitLab has not"},
		"preparing":            {set: word("preparing"), merge: "again GitLab has not"},
		"approvals syncing":    {set: word("approvals_syncing"), merge: "again GitLab has not"},
		"ci still running":     {set: word("ci_still_running"), merge: "again pipeline"},
		"ci must pass":         {set: word("ci_must_pass"), merge: "again pipeline"},
		"not approved":         {set: word("not_approved"), state: forge.State{Blocked: true}, merge: "no not_approved"},
		"threads":              {set: word("discussions_not_resolved"), state: forge.State{Blocked: true}, merge: "no discussions_not_resolved"},
		"a word of its own":    {set: word("of_its_own"), state: forge.State{Blocked: true}, merge: "no of_its_own"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			c.set(s)
			got, err := f.State(ctx, repo, "ada", 1, nil)
			c.state.Head, c.state.Base, c.state.Passed = head, "main", 1
			if err != nil || !reflect.DeepEqual(got, c.state) {
				t.Errorf("%+v, want %+v: %v", got, c.state, err)
			}
			ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), c.merge)
		})
	}
}

func TestWhatReelNeverMerges(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(*server)
		says string
	}{
		"no detailed status": {set: func(s *server) { shows(s, "detailed_merge_status", nil) }, says: "15.6"},
		"a merge train":      {set: func(s *server) { s.Info["merge_trains_enabled"] = true }, says: "merge train"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			c.set(s)
			if got, err := f.State(ctx, repo, "ada", 1, nil); !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), c.says) || !reflect.DeepEqual(got, forge.State{}) {
				t.Errorf("%+v %v", got, err)
			}
			ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), "no "+c.says)
		})
	}
}

func TestOnlyAnOpenRequestOfThisProjectIntoItsDefaultBranchIsMerged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set   func(*server)
		merge string
	}{
		"another branch":      {set: func(s *server) { s.Merges[0].Target = "release" }, merge: "no default branch"},
		"a fork":              {set: func(s *server) { s.Merges[0].SourceProject++ }, merge: "no another project"},
		"closed":              {set: func(s *server) { s.Merges[0].State = "closed" }, merge: "no closed"},
		"locked":              {set: func(s *server) { s.Merges[0].State = "locked" }, merge: "again merging"},
		"a state of its own":  {set: func(s *server) { s.Merges[0].State = "someday" }, merge: "again someday"},
		"another commit":      {set: func(s *server) { s.Push(1, other) }, merge: "no another commit"},
		"merged with another": {set: func(s *server) { s.Push(1, other); s.Merges[0].State = "merged" }, merge: "no another commit"},
		"no full hash":        {set: func(s *server) { s.Merges[0].SHA = "abababab" }, merge: "again last commit"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			c.set(s)
			ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), c.merge)
		})
	}
}

func TestAnOpenRequestWithoutAFullHashIsNotTaken(t *testing.T) {
	t.Parallel()
	f, s := ready(t)
	shows(s, "sha", "abababab")
	got, err := f.State(ctx, repo, "ada", 1, nil)
	if err == nil || errors.Is(err, forge.ErrRefused) || !reflect.DeepEqual(got, forge.State{}) {
		t.Errorf("%+v %v", got, err)
	}
	if err := f.Merge(ctx, repo, "ada", 1, "abababab", nil); executors.FailureOf(err).Kind != executors.Configuration {
		t.Errorf("%v", err)
	}
}

func TestWhatTheMergeAsksFor(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		option       string
		asks, squash bool
	}{
		"always":      {option: "always", squash: true},
		"default on":  {option: "default_on", squash: true},
		"default off": {option: "default_off"},
		"never":       {option: "never", asks: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			s.Info["squash_option"] = c.option
			s.Merges[0].Squash, s.Merges[0].RemoveSource = c.asks, true
			if err := f.Merge(ctx, repo, "ada", 1, head, nil); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"sha": head, "squash": c.squash, "should_remove_source_branch": false}
			if len(s.Asked) != 1 || !maps.Equal(s.Asked[0], want) {
				t.Errorf("sent %v, want %v", s.Asked, want)
			}
			if m := s.Merges[0]; m.Squashed != c.squash || m.Deleted {
				t.Errorf("squashed %v, the branch deleted %v", m.Squashed, m.Deleted)
			}
		})
	}
}

func TestOnlyA200ThatSaysMergedIsAMerge(t *testing.T) {
	t.Parallel()
	said := func(state, sha string) string { return `{"state":"` + state + `","sha":"` + sha + `"}` }
	for name, c := range map[string]struct {
		code int
		body string
	}{
		"still open":     {200, said("opened", head)},
		"locked":         {200, said("locked", head)},
		"another commit": {200, said("merged", other)},
		"no sense":       {200, "<html>"},
		"created":        {201, said("merged", head)},
		"accepted":       {202, "{}"},
		"failed":         {502, "{}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success")
			s.Answer = at("/merge", status(c.code, c.body))
			if err := f.Merge(ctx, repo, "ada", 1, head, nil); !errors.Is(err, forge.ErrUnknown) || errors.Is(err, forge.ErrRefused) {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestAnAccountThatMayNotMergeIsNotToSignInAgain(t *testing.T) {
	t.Parallel()
	for _, code := range []int{401, 403} {
		f, s := ready(t)
		pipe(s, head, "success")
		if code == 401 {
			s.MayNotMerge = true
		} else {
			s.Answer = at("/merge", status(code, `{"message":"403 Forbidden"}`))
		}
		err := f.Merge(ctx, repo, "ada", 1, head, nil)
		if !errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrAccount) || strings.Contains(err.Error(), "sign in") {
			t.Errorf("%d: %v", code, err)
		}
		if s.MergeCalls != 1 && code == 401 || !slices.ContainsFunc(s.Requests, func(r gitlabtest.Request) bool { return strings.HasSuffix(r.Path, "/1/merge") }) {
			t.Errorf("%d: the merge was not asked for", code)
		}
	}
}

func TestARefusedMergeIsReadAgain(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		then  func(*server)
		merge string
	}{
		"merged with our commit": {then: func(s *server) { s.Merges[0].State = "merged" }},
		"another commit":         {then: func(s *server) { s.Push(1, other) }, merge: "no another commit"},
		"closed":                 {then: func(s *server) { s.Merges[0].State = "closed" }, merge: "no closed"},
		"a draft":                {then: func(s *server) { shows(s, "draft", true) }, merge: "no draft"},
		"a conflict":             {then: func(s *server) { shows(s, "has_conflicts", true) }, merge: "clash conflicts"},
		"a rule":                 {then: func(s *server) { shows(s, "detailed_merge_status", "not_approved") }, merge: "no not_approved"},
		"locked":                 {then: func(s *server) { s.Merges[0].State = "locked" }, merge: "again merging"},
		"still thinking":         {then: func(s *server) { shows(s, "detailed_merge_status", "checking") }, merge: "again "},
		"behind":                 {then: func(s *server) { shows(s, "detailed_merge_status", "need_rebase") }, merge: "again behind"},
		"mergeable all the same": {then: func(*server) {}, merge: "again Branch cannot be merged"},
		"unreadable":             {then: func(s *server) { s.Away = "http://127.0.0.1:1" }, merge: "again read again"},
	} {
		for _, code := range []int{404, 405, 409, 422} {
			t.Run(name+" after "+http.StatusText(code), func(t *testing.T) {
				t.Parallel()
				f, s := ready(t)
				pipe(s, head, "success")
				asked := 0
				s.Answer = at("/merge", func(w http.ResponseWriter, r *http.Request) {
					asked++
					c.then(s)
					status(code, `{"message":"Branch cannot be merged"}`)(w, r)
				})
				err := f.Merge(ctx, repo, "ada", 1, head, nil)
				kind, words, _ := strings.Cut(c.merge, " ")
				switch {
				case asked != 1:
					t.Errorf("%d merges were asked: %v", asked, err)
				case kind == "":
					if err != nil {
						t.Errorf("not merged: %v", err)
					}
				case err == nil || !strings.Contains(err.Error(), words) || errors.Is(err, forge.ErrUnknown) || errors.Is(err, forge.ErrAccount):
					t.Errorf("want %q: %v", c.merge, err)
				case errors.Is(err, forge.ErrRefused) != (kind == "no") || errors.Is(err, forge.ErrConflict) != (kind == "clash"):
					t.Errorf("want %q: %v", c.merge, err)
				case slices.Contains([]string{"a draft", "a conflict", "a rule"}, name) && !strings.Contains(err.Error(), "Branch cannot be merged"):
					t.Errorf("GitLab's words are lost: %v", err)
				case name == "locked" && !errors.Is(err, forge.ErrMerging):
					t.Errorf("%v", err)
				}
			})
		}
	}
}

// Another commit is answered 409 by the documents and 422 by the code of GitLab.
func TestABranchThatMovedUnderTheMergeIsRefused(t *testing.T) {
	t.Parallel()
	for _, code := range []int{409, 422} {
		f, s := ready(t)
		pipe(s, head, "success")
		s.OnMerge, s.AnotherCommit = other, code
		err := f.Merge(ctx, repo, "ada", 1, head, nil)
		if !errors.Is(err, forge.ErrRefused) || !strings.Contains(err.Error(), "another commit") || s.Merges[0].State != "opened" {
			t.Errorf("%d: %v", code, err)
		}
	}
}

func TestASlowGitLabDoesNotHoldALook(t *testing.T) {
	t.Parallel()
	f, s := ready(t)
	f.looking = 5 * time.Second
	var asked []string
	s.Answer = at("/pipelines", func(_ http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		<-r.Context().Done()
	})
	began := time.Now()
	_, err := f.State(ctx, repo, "ada", 1, nil)
	merge := f.Merge(ctx, repo, "ada", 1, head, nil)
	for _, err := range []error{err, merge} {
		if err == nil || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
	}
	s.Lock()
	defer s.Unlock()
	if len(asked) != 2 || time.Since(began) > 25*time.Second {
		t.Errorf("%v after %v", asked, time.Since(began))
	}
}

func TestTheMergeItselfIsNotCutByTheLimitOfTheReading(t *testing.T) {
	t.Parallel()
	f, s := ready(t)
	pipe(s, head, "success")
	f.looking = 5 * time.Second
	s.Answer = func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/merge") {
			time.Sleep(6 * time.Second)
		}
		return false
	}
	ended(t, s, f.Merge(ctx, repo, "ada", 1, head, nil), "")
}

// GitLab pages the commits of a merge request too: one that only the second page names counts, and a
// page that cannot be had is no answer.
func TestTheCommitsOfAMergedRequestAreReadPageByPage(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		at            int
		holds, broken bool
	}{
		"on the second page":        {at: 0, holds: true},
		"not among them":            {at: -1},
		"a page that cannot be had": {at: 0, broken: true},
	} {
		f, s := ready(t)
		s.Lock()
		held := make([]string, 150)
		for i := range held {
			held[i] = fmt.Sprintf("%040x", i+1)
		}
		// The newest stands first, so the first of the branch is on the last page.
		if c.at >= 0 {
			held[c.at] = head
		}
		m := &s.Merges[0]
		m.State, m.MergedAt, m.Commits, m.SHA = "merged", s.Now(), held, other
		if c.broken {
			s.Answer = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/commits") || r.URL.Query().Get("page") == "1" {
					return false
				}
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
		}
		s.Unlock()
		got, err := f.Ending(ctx, repo, "ada", 1, head)
		if (err != nil) != c.broken || got.Holds != c.holds || got.Merged == c.broken {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// Whether checks run is told by the newest three merge requests of the project itself.
func TestWhetherChecksRun(t *testing.T) {
	t.Parallel()
	add := func(s *server, sha string, from int) { s.Add("work", "main", "merged", sha, from) }
	for name, c := range map[string]struct {
		set    func(*server)
		broken bool
		want   forge.ChecksRun
	}{
		"none is there":      {set: func(*server) {}},
		"no pipeline on two": {set: func(s *server) { add(s, head, gitlabtest.ProjectID); add(s, other, gitlabtest.ProjectID) }, want: forge.ChecksRun{Looked: 2}},
		"a red one on the older": {set: func(s *server) {
			add(s, head, gitlabtest.ProjectID)
			pipe(s, head, "failed")
			add(s, other, gitlabtest.ProjectID)
		}, want: forge.ChecksRun{Seen: true, Looked: 2}},
		"a skipped one": {set: func(s *server) { add(s, head, gitlabtest.ProjectID); pipe(s, head, "skipped") }, want: forge.ChecksRun{Looked: 1}},
		"the fourth is not read": {set: func(s *server) {
			add(s, head, gitlabtest.ProjectID)
			pipe(s, head, "success")
			for range 3 {
				add(s, other, gitlabtest.ProjectID)
			}
		}, want: forge.ChecksRun{Looked: 3}},
		"main's own, moved to it": {set: func(s *server) {
			add(s, head, gitlabtest.ProjectID)
			pipe(s, head, "success", func(p *gitlabtest.Pipeline) { p.Ref = "main" })
		}, want: forge.ChecksRun{Looked: 1}},
		"CI turned off": {set: func(s *server) {
			add(s, head, gitlabtest.ProjectID)
			s.Info["builds_access_level"] = "disabled"
		}, want: forge.ChecksRun{Looked: 1}},
		"pipelines that cannot be had": {set: func(s *server) {
			add(s, head, gitlabtest.ProjectID)
			s.Answer = at("/pipelines", status(500, "{}"))
		}, broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s, _ := client(t)
			c.set(s)
			if got, err := f.ChecksRun(ctx, repo, "ada", "main"); (err != nil) != c.broken || got != c.want {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

// A required name is a job of the counted pipelines: every latest try of it succeeded, one that may fail too.
func TestARequiredJobHasToSucceed(t *testing.T) {
	t.Parallel()
	job := func(name, status string, change ...func(*gitlabtest.Job)) gitlabtest.Job {
		j := gitlabtest.Job{Name: name, Status: status}
		for _, c := range change {
			c(&j)
		}
		return j
	}
	retried := func(j *gitlabtest.Job) { j.Retried = true }
	mayFail := func(j *gitlabtest.Job) { j.AllowFailure = true }
	other := job("build", "success")
	for name, c := range map[string]struct {
		jobs, more []gitlabtest.Job
		missing    bool
	}{
		"it passed":                   {jobs: []gitlabtest.Job{job("checks", "success")}},
		"none of that name":           {jobs: []gitlabtest.Job{other}, missing: true},
		"skipped":                     {jobs: []gitlabtest.Job{other, job("checks", "skipped")}, missing: true},
		"manual":                      {jobs: []gitlabtest.Job{other, job("checks", "manual")}, missing: true},
		"allowed to fail, and did":    {jobs: []gitlabtest.Job{other, job("checks", "failed", mayFail)}, missing: true},
		"allowed to fail, passed":     {jobs: []gitlabtest.Job{job("checks", "success", mayFail)}},
		"a try that was run again":    {jobs: []gitlabtest.Job{job("checks", "failed", retried), job("checks", "success")}},
		"skipped in another one":      {jobs: []gitlabtest.Job{job("checks", "success")}, more: []gitlabtest.Job{other, job("checks", "skipped")}, missing: true},
		"two in one, one skipped":     {jobs: []gitlabtest.Job{job("checks", "success"), job("checks", "skipped")}, missing: true},
		"the same in two that passed": {jobs: []gitlabtest.Job{job("checks", "success")}, more: []gitlabtest.Job{job("checks", "success")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, s := ready(t)
			pipe(s, head, "success", jobs(c.jobs...))
			if c.more != nil {
				pipe(s, head, "success", jobs(c.more...))
			}
			var want []string
			if c.missing {
				want = []string{"checks"}
			}
			got, err := f.State(ctx, repo, "ada", 1, []string{"checks"})
			if err != nil || !reflect.DeepEqual(got.Missing, want) {
				t.Errorf("%+v %v", got, err)
			}
			wanted := ""
			if c.missing {
				wanted = "no did not pass on this commit"
			}
			ended(t, s, f.Merge(ctx, repo, "ada", 1, head, []string{"checks"}), wanted)
		})
	}
}
