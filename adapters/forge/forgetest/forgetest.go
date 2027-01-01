// Package forgetest holds what every adapter of the port forge.Forge has to do, run by the
// contract test of each over a stand-in that answers as its forge does.
package forgetest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Stand is an adapter over a stand-in of its forge that has one repository and no pull request.
type Stand struct {
	Forge      forge.Forge
	Repository forge.Repository
	Account    string
	// Put places a pull request of a branch, of this repository or of a fork, open or closed.
	Put func(branch string, fork, open bool)
	// Into places an open pull request of a head branch, of this repository or of a fork, into a base
	// branch of this repository. They are numbered from 1 with those of Put.
	Into func(head, base string, fork bool)
	// Opened is how many pull requests were opened through the API.
	Opened func() int
	// Lose cuts the answer of the next change, after it took effect.
	Lose func()
	// Redirect has the API send every request elsewhere.
	Redirect func(to string)
	Merging  *Merging
	// Merges are how many merges were asked of the stand-in.
	Merges func() int
	// Sign has a rule take only signed commits on the branch.
	Sign func(branch string)
}

// Merging is what a stand-in does for the cases of a merge. Its pull request 1 is of the branch
// "work", holds Head, has a passed check and may be merged.
type Merging struct {
	Head string
	// Move has the branch hold another commit.
	Move func(commit string)
	// MoveOnMerge has the branch move between the last look and the merge.
	MoveOnMerge func(commit string)
	// ByHand has somebody else merge it into base, its branch then holding the commits, the last of
	// them its head.
	ByHand func(commits []string, base string)
	// ChecksOf has the checks of its head be those of a run of that branch.
	ChecksOf func(branch string)
	// Close has somebody close it unmerged.
	Close func()
	// Conflict has the pull request no longer join its base.
	Conflict func()
	// Underway has the forge still be merging when it answers the next merge. It is nil for a forge
	// that merges at once.
	Underway func()
	// Unheeded has the forge answer the next closing as done, and close nothing.
	Unheeded func()
}

// Run holds the adapter to the port. stand is asked for a new one for each case.
func Run(t *testing.T, stand func(*testing.T) Stand) {
	ctx := context.Background()
	open := forge.NewPullRequest{Title: "t", Body: "b", Head: "work", Base: "main"}
	with := func(name string, run func(*testing.T, Stand)) {
		t.Run(name, func(t *testing.T) { run(t, stand(t)) })
	}
	find := func(t *testing.T, s Stand) (forge.PullRequest, bool) {
		t.Helper()
		pr, found, err := s.Forge.Find(ctx, s.Repository, s.Account, "work")
		if err != nil {
			t.Fatalf("find: %v", err)
		}
		return pr, found
	}
	all := func(t *testing.T, s Stand) []forge.PullRequest {
		t.Helper()
		got, err := s.Forge.All(ctx, s.Repository, s.Account, "work")
		if err != nil {
			t.Fatalf("all: %v", err)
		}
		return got
	}
	with("an opened one is found again, and a repeat opens no second", func(t *testing.T, s Stand) {
		if _, found := find(t, s); found {
			t.Fatal("there is one already")
		}
		made, err := s.Forge.Open(ctx, s.Repository, s.Account, open)
		if err != nil || made.Number < 1 || !s.Forge.Owns(s.Repository, made.URL) {
			t.Fatalf("%+v: %v", made, err)
		}
		if got, found := find(t, s); !found || got != made {
			t.Errorf("found %+v %v, opened %+v", got, found, made)
		}
		if got := all(t, s); len(got) != 1 || got[0] != made {
			t.Errorf("all %+v", got)
		}
		if _, err := s.Forge.Open(ctx, s.Repository, s.Account, open); err == nil || errors.Is(err, forge.ErrUnknown) {
			t.Errorf("a second: %v", err)
		}
		if s.Opened() != 1 {
			t.Errorf("%d were opened", s.Opened())
		}
	})
	with("a fork's branch of the same name is not ours", func(t *testing.T, s Stand) {
		s.Put("work", true, true)
		if pr, found := find(t, s); found {
			t.Errorf("found %+v", pr)
		}
		if got := all(t, s); len(got) != 0 {
			t.Errorf("all %+v", got)
		}
	})
	with("a closed one is none that is open", func(t *testing.T, s Stand) {
		s.Put("work", false, false)
		if pr, found := find(t, s); found {
			t.Errorf("found %+v", pr)
		}
		if got := all(t, s); len(got) != 1 {
			t.Errorf("all %+v", got)
		}
	})
	with("a lost answer of an open is unknown, and the next look finds it", func(t *testing.T, s Stand) {
		s.Lose()
		if _, err := s.Forge.Open(ctx, s.Repository, s.Account, open); !errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
		if _, found := find(t, s); !found || s.Opened() != 1 {
			t.Errorf("found %v, %d opened", found, s.Opened())
		}
	})
	with("no redirect is followed", func(t *testing.T, s Stand) {
		var asked atomic.Int32
		elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
		t.Cleanup(elsewhere.Close)
		s.Redirect(elsewhere.URL)
		if _, _, err := s.Forge.Find(ctx, s.Repository, s.Account, "work"); err == nil {
			t.Error("no error")
		}
		if _, err := s.Forge.Open(ctx, s.Repository, s.Account, open); err == nil {
			t.Error("no error")
		}
		if _, err := s.Forge.Touching(ctx, s.Repository, s.Account, "work"); err == nil {
			t.Error("no error")
		}
		if asked.Load() != 0 {
			t.Error("the redirect was followed")
		}
	})
	for name, move := range map[string]func(Stand) func(string){
		"a branch that moved before the merge":  func(s Stand) func(string) { return s.Merging.Move },
		"a branch that moved while it was sent": func(s Stand) func(string) { return s.Merging.MoveOnMerge },
	} {
		with(name+" is not merged", func(t *testing.T, s Stand) {
			move(s)(strings.Repeat("cd", 20))
			if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); !errors.Is(err, forge.ErrRefused) {
				t.Errorf("%v", err)
			}
			if state, err := s.Forge.State(ctx, s.Repository, s.Account, 1, nil); err != nil || state.Merged {
				t.Errorf("%+v %v", state, err)
			}
		})
	}
	with("a conflict with the base is told apart from a refusal, and nothing is merged", func(t *testing.T, s Stand) {
		s.Merging.Conflict()
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); !errors.Is(err, forge.ErrConflict) || errors.Is(err, forge.ErrRefused) || s.Merges() != 0 {
			t.Errorf("%v, %d merges", err, s.Merges())
		}
		if state, err := s.Forge.State(ctx, s.Repository, s.Account, 1, nil); err != nil || !state.Conflict || state.Merged {
			t.Errorf("%+v %v", state, err)
		}
	})
	with("a required check that is not on the commit holds the merge", func(t *testing.T, s Stand) {
		state, err := s.Forge.State(ctx, s.Repository, s.Account, 1, []string{"test", "lint"})
		if err != nil || !slices.Equal(state.Missing, []string{"lint"}) {
			t.Errorf("%+v %v", state, err)
		}
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, []string{"lint"}); !errors.Is(err, forge.ErrRefused) || s.Merges() != 0 {
			t.Errorf("%v, %d merges", err, s.Merges())
		}
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, []string{"test"}); err != nil || s.Merges() != 1 {
			t.Errorf("with it: %v, %d merges", err, s.Merges())
		}
	})
	with("a lost answer of a merge is unknown, and it is not merged twice", func(t *testing.T, s Stand) {
		s.Lose()
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); !errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
		if state, err := s.Forge.State(ctx, s.Repository, s.Account, 1, nil); err != nil || !state.Merged || state.Closed {
			t.Errorf("%+v %v", state, err)
		}
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); err != nil || s.Merges() != 1 {
			t.Errorf("again: %v, %d merges", err, s.Merges())
		}
	})
	with("how a merge request ended: not yet, without a check being read", func(t *testing.T, s Stand) {
		if got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head); err != nil || got != (forge.Ending{Open: true}) {
			t.Errorf("%+v %v", got, err)
		}
	})
	with("how a merge request ended: closed", func(t *testing.T, s Stand) {
		s.Merging.Close()
		if got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head); err != nil || got != (forge.Ending{}) {
			t.Errorf("%+v %v", got, err)
		}
	})
	with("what is known of the reviews of a merge request, open and closed", func(t *testing.T, s Stand) {
		for _, closed := range []bool{false, true} {
			if closed {
				s.Merging.Close()
			}
			got, err := s.Forge.Reviews(ctx, s.Repository, s.Account, 1)
			if errors.Is(err, forge.ErrNoReviews) {
				// None that it did not read, and nothing that may pass by itself.
				if !reflect.DeepEqual(got, forge.Reviews{}) || executors.FailureOf(err).Kind == executors.Network {
					t.Errorf("%+v %v", got, err)
				}
				continue
			}
			if err != nil || got.Author == "" || len(got.Opened) == 0 || got.Opened[0].IsZero() || got.Ended.IsZero() == closed || !got.Approved.IsZero() {
				t.Errorf("closed %v: %+v %v", closed, got, err)
			}
		}
	})
	with("the reviews of none are a failure, and a lost answer about them is not unknown", func(t *testing.T, s Stand) {
		if got, err := s.Forge.Reviews(ctx, s.Repository, s.Account, 9); err == nil {
			t.Errorf("%+v", got)
		}
		s.Lose()
		if _, err := s.Forge.Reviews(ctx, s.Repository, s.Account, 1); err == nil || errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
	})
	with("the pull requests of a list of numbers, without those that are none", func(t *testing.T, s Stand) {
		s.Put("asked", false, true)
		pull, found, err := s.Forge.Find(ctx, s.Repository, s.Account, "asked")
		if err != nil || !found {
			t.Fatal(found, err)
		}
		if n, ok := s.Forge.Number(s.Repository, pull.URL); !ok || n != pull.Number {
			t.Errorf("%s: %d %v", pull.URL, n, ok)
		}
		if n, ok := s.Forge.Number(forge.Repository{Host: s.Repository.Host, Owner: "somebody", Name: "else", Kind: s.Repository.Kind}, pull.URL); ok {
			t.Errorf("of another repository: %d", n)
		}
		got, err := s.Forge.Asked(ctx, s.Repository, s.Account, []int{pull.Number, 99})
		if errors.Is(err, forge.ErrNoReviews) {
			if got != nil || executors.FailureOf(err).Kind == executors.Network {
				t.Errorf("%+v %v", got, err)
			}
			return
		}
		if err != nil || len(got) != 1 || got[0].PullRequest != pull || got[0].Title == "" || got[0].Mark == "" {
			t.Errorf("%+v %v", got, err)
		}
		s.Lose()
		if got, err := s.Forge.Asked(ctx, s.Repository, s.Account, nil); err == nil || got != nil || errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%+v %v", got, err)
		}
	})
	with("no pull request says nothing of the checks, a fork's neither", func(t *testing.T, s Stand) {
		s.Put("work", true, true)
		if got, err := s.Forge.ChecksRun(ctx, s.Repository, s.Account, "main"); err != nil || got != (forge.ChecksRun{}) {
			t.Errorf("%+v %v", got, err)
		}
		if got, err := s.Forge.CheckNames(ctx, s.Repository, s.Account, "main"); err != nil || len(got) != 0 {
			t.Errorf("%v %v", got, err)
		}
	})
	with("a merged one still shows that checks run", func(t *testing.T, s Stand) {
		s.Merging.ByHand([]string{s.Merging.Head}, "main")
		if got, err := s.Forge.ChecksRun(ctx, s.Repository, s.Account, "main"); err != nil || got != (forge.ChecksRun{Seen: true, Looked: 1}) {
			t.Errorf("%+v %v", got, err)
		}
		if got, err := s.Forge.ChecksRun(ctx, s.Repository, s.Account, "release"); err != nil || got.Looked != 0 {
			t.Errorf("into another branch: %+v %v", got, err)
		}
	})
	with("a merged one whose last commit is the base's own shows none of the base's checks", func(t *testing.T, s Stand) {
		s.Merging.ByHand([]string{s.Merging.Head}, "main")
		s.Merging.ChecksOf("main")
		if got, err := s.Forge.ChecksRun(ctx, s.Repository, s.Account, "main"); err != nil || got != (forge.ChecksRun{Looked: 1}) {
			t.Errorf("%+v %v", got, err)
		}
	})
	with("signed commits are asked for where a rule says so", func(t *testing.T, s Stand) {
		if got, err := s.Forge.Signed(ctx, s.Repository, s.Account, "main"); err != nil || got {
			t.Errorf("with no rule: %v %v", got, err)
		}
		s.Sign("main")
		if got, err := s.Forge.Signed(ctx, s.Repository, s.Account, "main"); err != nil || !got {
			t.Errorf("%v %v", got, err)
		}
		if _, err := s.Forge.Signed(ctx, s.Repository, "", "main"); err == nil {
			t.Error("no account was told that there is none")
		}
	})
	with("the names of the checks are those of a merged one, none of the base's own", func(t *testing.T, s Stand) {
		s.Merging.ByHand([]string{s.Merging.Head}, "main")
		got, err := s.Forge.CheckNames(ctx, s.Repository, s.Account, "main")
		if err != nil || len(got) != 1 || got[0] == "" {
			t.Errorf("%q %v", got, err)
		}
		s.Merging.ChecksOf("main")
		if got, err := s.Forge.CheckNames(ctx, s.Repository, s.Account, "main"); err != nil || len(got) != 0 {
			t.Errorf("of the base: %v %v", got, err)
		}
	})
	other := strings.Repeat("cd", 20)
	for name, c := range map[string]struct {
		commits []string
		base    string
		holds   bool
	}{
		"as it was sent":             {base: "main", holds: true},
		"with a commit added on top": {commits: []string{"", other}, base: "main", holds: true},
		"after it was forced over":   {commits: []string{other}, base: "main"},
		"into another branch":        {base: "release", holds: true},
	} {
		with("how a merge by somebody else ended: "+name, func(t *testing.T, s Stand) {
			commits := []string{s.Merging.Head}
			if c.commits != nil {
				commits = nil
				for _, commit := range c.commits {
					if commit == "" {
						commit = s.Merging.Head
					}
					commits = append(commits, commit)
				}
			}
			s.Merging.ByHand(commits, c.base)
			got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head)
			if err != nil || !got.Merged || got.Open || got.Holds != c.holds || got.Base != c.base || got.At.IsZero() {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
	with("how a merge of its own ended, and one under way", func(t *testing.T, s Stand) {
		if s.Merging.Underway != nil {
			s.Merging.Underway()
			s.Lose()
			s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil)
			if got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head); !errors.Is(err, forge.ErrMerging) || got.Merged {
				t.Errorf("%+v %v", got, err)
			}
			return
		}
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head); err != nil || !got.Merged || !got.Holds || got.At.IsZero() {
			t.Errorf("%+v %v", got, err)
		}
	})
	with("a lost answer of a merge that is under way is not taken for closed, nor asked twice", func(t *testing.T, s Stand) {
		if s.Merging.Underway == nil {
			t.Skip("this forge merges at once")
		}
		s.Merging.Underway()
		s.Lose()
		if err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil); !errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
		if state, err := s.Forge.State(ctx, s.Repository, s.Account, 1, nil); !errors.Is(err, forge.ErrMerging) || state.Closed || state.Merged {
			t.Errorf("%+v %v", state, err)
		}
		err := s.Forge.Merge(ctx, s.Repository, s.Account, 1, s.Merging.Head, nil)
		if !errors.Is(err, forge.ErrMerging) || errors.Is(err, forge.ErrRefused) || errors.Is(err, forge.ErrUnknown) || s.Merges() != 1 {
			t.Errorf("again: %v, %d merges", err, s.Merges())
		}
	})
	closing := func(t *testing.T, s Stand) error {
		t.Helper()
		return s.Forge.Close(ctx, s.Repository, s.Account, 1, s.Merging.Head)
	}
	shut := func(t *testing.T, s Stand, closed bool) {
		t.Helper()
		if got, err := s.Forge.Ending(ctx, s.Repository, s.Account, 1, s.Merging.Head); err != nil || got.Merged || got.Open == closed {
			t.Errorf("%+v %v", got, err)
		}
	}
	with("a merge request is closed as its last commit, and once", func(t *testing.T, s Stand) {
		for range 2 {
			if err := closing(t, s); err != nil {
				t.Fatal(err)
			}
		}
		shut(t, s, true)
	})
	with("a merge request with another commit is not closed", func(t *testing.T, s Stand) {
		s.Merging.Move(strings.Repeat("cd", 20))
		if err := closing(t, s); !errors.Is(err, forge.ErrRefused) {
			t.Errorf("%v", err)
		}
		shut(t, s, false)
	})
	with("a merged one is not closed", func(t *testing.T, s Stand) {
		s.Merging.ByHand([]string{s.Merging.Head}, "main")
		if err := closing(t, s); !errors.Is(err, forge.ErrRefused) {
			t.Errorf("%v", err)
		}
	})
	with("a lost answer of a closing of a merge request is unknown, and the next look finds it closed", func(t *testing.T, s Stand) {
		s.Lose()
		if err := closing(t, s); !errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
		shut(t, s, true)
		if err := closing(t, s); err != nil {
			t.Errorf("again: %v", err)
		}
	})
	with("an answer that leaves the merge request open is not a closing", func(t *testing.T, s Stand) {
		s.Merging.Unheeded()
		if err := closing(t, s); !errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%v", err)
		}
		shut(t, s, false)
	})
	touching := func(t *testing.T, s Stand) (numbers []int) {
		t.Helper()
		got, err := s.Forge.Touching(ctx, s.Repository, s.Account, "work")
		if err != nil {
			t.Fatal(err)
		}
		for _, pr := range got {
			numbers = append(numbers, pr.Number)
		}
		slices.Sort(numbers)
		return numbers
	}
	with("the pull requests that hang on a branch are those from it and those into it", func(t *testing.T, s Stand) {
		s.Into("work", "main", false)
		s.Into("work", "release", false)
		s.Into("other", "work", false)
		s.Into("other", "work", true)
		// Not these: a fork's branch of the same name, a closed one, and one that has nothing to do with it.
		s.Into("work", "main", true)
		s.Put("work", false, false)
		s.Put("other", false, true)
		if got := touching(t, s); !slices.Equal(got, []int{1, 2, 3, 4}) {
			t.Errorf("%v", got)
		}
	})
	with("every pull request on a branch is read, past the first page", func(t *testing.T, s Stand) {
		for range 101 {
			s.Into("other", "work", false)
		}
		if got := touching(t, s); len(got) != 101 {
			t.Errorf("%d", len(got))
		}
	})
}
