package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// A list is read to its end, in this many pages of this size at the most.
const (
	pageSize = 100
	maxPages = 10
)

var fullHash = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// detail is a pull request as GitHub shows it alone.
type detail struct {
	State  string `json:"state"`
	Merged bool   `json:"merged"`
	Draft  bool   `json:"draft"`
	Head   struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	// MergeableState is "unknown" while GitHub has not worked it out.
	MergeableState string `json:"mergeable_state"`
}

// get reads an answer of the API into out.
func (f *Forge) get(ctx context.Context, r forge.Repository, account, path string, out any) error {
	res, err := f.ask(ctx, r, account, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if res.status != http.StatusOK {
		return refused(r, account, http.MethodGet, res)
	}
	if err := json.Unmarshal(res.content, out); err != nil {
		return failed(executors.Network, "GitHub's answer cannot be read")
	}
	return nil
}

func (f *Forge) pullRequest(ctx context.Context, r forge.Repository, account string, number int) (detail, error) {
	var p detail
	if number < 1 {
		return p, failed(executors.Configuration, "there is no pull request with this number")
	}
	if err := f.get(ctx, r, account, "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return detail{}, err
	}
	if p.State != "open" && p.State != "closed" || !fullHash.MatchString(p.Head.SHA) {
		return detail{}, failed(executors.Network, "GitHub shows the pull request without its state or its last commit")
	}
	return p, nil
}

// State is how a pull request stands now, with the checks of its last commit. The checks of one
// that is merged or closed are not asked for: nothing is decided by them any more.
func (f *Forge) State(ctx context.Context, r forge.Repository, account string, number int) (forge.State, error) {
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return forge.State{}, err
	}
	defer done()
	p, err := f.pullRequest(ctx, r, account, number)
	if err != nil {
		return forge.State{}, err
	}
	s := forge.State{
		Merged: p.Merged, Closed: p.State == "closed" && !p.Merged, Draft: p.Draft, Head: p.Head.SHA,
	}
	if p.State != "open" {
		return s, nil
	}
	s.Conflict = p.MergeableState == "dirty"
	s.Blocked = p.MergeableState == "blocked" || p.MergeableState == "behind"
	if s.Passed, s.Failed, s.Pending, err = f.checks(ctx, r, account, p.Head.SHA); err != nil {
		return forge.State{}, err
	}
	return s, nil
}

// checks counts the check runs and statuses of a commit by how they stand.
func (f *Forge) checks(ctx context.Context, r forge.Repository, account, sha string) (passed, broken, pending int, err error) {
	words, err := f.checkRuns(ctx, r, account, sha)
	if err != nil {
		return 0, 0, 0, err
	}
	statuses, err := f.statuses(ctx, r, account, sha)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, word := range append(words, statuses...) {
		switch word {
		case "success":
			passed++
		case "failure", "cancelled", "timed_out", "action_required", "startup_failure", "error":
			broken++
		case "skipped", "neutral":
		default:
			// Whatever is not known to be over is waited for.
			pending++
		}
	}
	return passed, broken, pending, nil
}

// short refuses checks that cannot all be read: a part of them must never pass for all of them.
func short(why string) error {
	return failed(executors.Validation, "the checks of the commit cannot all be read: "+why)
}

var tooMany = fmt.Sprintf("there are more than %d of them", pageSize*maxPages)

// checkRuns are the words that say how each check run stands: its conclusion once it is completed,
// its status before. Of a name in one suite of one app the latest counts. A cancelled check of
// GitHub Actions counts for nothing once a newer run of its workflow has it; a failed one always counts.
func (f *Forge) checkRuns(ctx context.Context, r forge.Repository, account, sha string) ([]string, error) {
	type key struct {
		app, suite int64
		name       string
	}
	type one struct {
		id      int64
		word    string
		actions bool
	}
	latest := map[key]one{}
	read := 0
	for number := 1; ; number++ {
		var page struct {
			Total *int `json:"total_count"`
			Runs  []struct {
				ID         int64  `json:"id"`
				Name       string `json:"name"`
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
				Suite      struct {
					ID int64 `json:"id"`
				} `json:"check_suite"`
				App struct {
					ID   int64  `json:"id"`
					Slug string `json:"slug"`
				} `json:"app"`
			} `json:"check_runs"`
		}
		path := fmt.Sprintf("/commits/%s/check-runs?filter=latest&per_page=%d&page=%d", sha, pageSize, number)
		if err := f.get(ctx, r, account, path, &page); err != nil {
			return nil, err
		}
		switch {
		case page.Total == nil:
			return nil, short("GitHub does not say how many there are")
		case *page.Total > pageSize*maxPages:
			return nil, short(tooMany)
		}
		for _, run := range page.Runs {
			k := key{run.App.ID, run.Suite.ID, run.Name}
			word := run.Status
			if word == "completed" {
				word = run.Conclusion
			}
			if before, ok := latest[k]; !ok || run.ID >= before.id {
				latest[k] = one{run.ID, word, run.App.Slug == "github-actions"}
			}
		}
		read += len(page.Runs)
		if read >= *page.Total {
			break
		}
		if len(page.Runs) == 0 || number == maxPages {
			return nil, short("GitHub lists fewer than it counts")
		}
	}
	// A new run of a workflow on the same commit cancels the old one, whose checks stay cancelled for
	// good. Which run a suite is of is asked only when that could matter.
	mayBeReplaced := false
	for _, c := range latest {
		mayBeReplaced = mayBeReplaced || c.actions && c.word == "cancelled"
	}
	if mayBeReplaced {
		suites, err := f.suites(ctx, r, account, sha)
		// An account the list is closed to would be refused again: the checks count as they stand.
		if err != nil && !errors.Is(err, forge.ErrAccount) {
			return nil, err
		}
		// replaced: a newer run of the same workflow at the same event has the check, and did not skip
		// it. The run says which is newer: a check of an older one may end last.
		replaced := func(old key) bool {
			was, ok := suites[old.suite]
			if !ok {
				return false
			}
			for k, c := range latest {
				by, ok := suites[k.suite]
				if ok && c.actions && k.name == old.name && c.word != "skipped" && c.word != "neutral" &&
					by.workflow == was.workflow && by.event == was.event && by.run > was.run {
					return true
				}
			}
			return false
		}
		// Two cancelled ones: the newer stays, since no newer one replaces it.
		maps.DeleteFunc(latest, func(k key, c one) bool { return c.actions && c.word == "cancelled" && replaced(k) })
	}
	words := make([]string, 0, len(latest))
	for _, c := range latest {
		words = append(words, c.word)
	}
	return words, nil
}

// madeBy is a workflow run, whose number grows with each new one, with its workflow and event.
type madeBy struct {
	run, workflow int64
	event         string
}

// suites says of each check suite of the commit which workflow run made it.
func (f *Forge) suites(ctx context.Context, r forge.Repository, account, sha string) (map[int64]madeBy, error) {
	suites := map[int64]madeBy{}
	read := 0
	for number := 1; ; number++ {
		var page struct {
			Total *int `json:"total_count"`
			Runs  []struct {
				ID       int64  `json:"id"`
				Suite    int64  `json:"check_suite_id"`
				Workflow int64  `json:"workflow_id"`
				Event    string `json:"event"`
			} `json:"workflow_runs"`
		}
		path := fmt.Sprintf("/actions/runs?head_sha=%s&per_page=%d&page=%d", sha, pageSize, number)
		if err := f.get(ctx, r, account, path, &page); err != nil {
			return nil, err
		}
		switch {
		case page.Total == nil:
			return nil, short("GitHub does not say how many workflow runs there are")
		case *page.Total > pageSize*maxPages:
			return nil, short("there are too many workflow runs")
		}
		for _, run := range page.Runs {
			suites[run.Suite] = madeBy{run.ID, run.Workflow, run.Event}
		}
		read += len(page.Runs)
		if read >= *page.Total {
			return suites, nil
		}
		if len(page.Runs) == 0 || number == maxPages {
			return nil, short("GitHub lists fewer workflow runs than it counts")
		}
	}
}

// statuses are the states of the commit's statuses, the latest of each context.
func (f *Forge) statuses(ctx context.Context, r forge.Repository, account, sha string) ([]string, error) {
	type one struct {
		id    int64
		state string
	}
	latest := map[string]one{}
	for number := 1; ; number++ {
		var page []struct {
			ID      int64  `json:"id"`
			Context string `json:"context"`
			State   string `json:"state"`
		}
		path := fmt.Sprintf("/commits/%s/statuses?per_page=%d&page=%d", sha, pageSize, number)
		if err := f.get(ctx, r, account, path, &page); err != nil {
			return nil, err
		}
		for _, s := range page {
			if before, ok := latest[s.Context]; !ok || s.ID > before.id {
				latest[s.Context] = one{s.ID, s.State}
			}
		}
		if len(page) < pageSize {
			break
		}
		// A full last page does not say that it was the last.
		if number == maxPages {
			return nil, short(tooMany)
		}
	}
	states := make([]string, 0, len(latest))
	for _, s := range latest {
		states = append(states, s.state)
	}
	return states, nil
}

// notMerged is a refusal: the forge did not merge and will not as things stand. why stands behind
// the port's own words, which whoever shows it takes off.
func notMerged(why string) error {
	return fmt.Errorf("%w: %s", forge.ErrRefused, why)
}

// method is how the repository allows a pull request to be merged, a merge commit first, and base
// its default branch.
func (f *Forge) method(ctx context.Context, r forge.Repository, account string) (method, base string, err error) {
	var allow struct {
		Base   string `json:"default_branch"`
		Merge  *bool  `json:"allow_merge_commit"`
		Squash *bool  `json:"allow_squash_merge"`
		Rebase *bool  `json:"allow_rebase_merge"`
	}
	if err := f.get(ctx, r, account, "", &allow); err != nil {
		return "", "", err
	}
	for _, m := range []struct {
		allowed *bool
		name    string
	}{{allow.Merge, "merge"}, {allow.Squash, "squash"}, {allow.Rebase, "rebase"}} {
		if m.allowed != nil && *m.allowed {
			return m.name, allow.Base, nil
		}
	}
	return "", "", notMerged("the repository names no merge method that " + account + " may use")
}

// MergeUnchecked is Merge that also takes a commit on which no check ran.
func (f *Forge) MergeUnchecked(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	return f.merge(ctx, r, account, number, commit, true)
}

// Merge merges a pull request as the commit and as no other.
//
// GitHub's API lets an account that may bypass a branch's rules merge past them without being
// asked to. So the pull request is read first, and it is merged only when GitHub says that nothing
// stands against it.
func (f *Forge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	return f.merge(ctx, r, account, number, commit, false)
}

// merge is Merge and, with unchecked, MergeUnchecked.
func (f *Forge) merge(ctx context.Context, r forge.Repository, account string, number int, commit string, unchecked bool) error {
	// Without a commit GitHub would merge whatever the branch holds.
	if !fullHash.MatchString(commit) {
		return failed(executors.Configuration, "the commit to merge is not a full hash")
	}
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return err
	}
	defer done()
	method, base, err := f.method(ctx, r, account)
	if err != nil {
		return err
	}
	p, err := f.pullRequest(ctx, r, account, number)
	if err != nil {
		return err
	}
	switch {
	case p.Head.SHA != commit:
		return notMerged("the branch holds another commit, " + p.Head.SHA)
	case p.Merged:
		return nil
	case p.State != "open":
		return notMerged("the pull request is closed")
	case p.Base.Ref == "" || p.Base.Ref != base:
		// Somebody may have pointed it at another branch, which the person said no yes to.
		return notMerged("it no longer goes into the default branch")
	case p.Draft:
		return notMerged("the pull request is a draft")
	}
	switch p.MergeableState {
	case "clean", "has_hooks", "unstable":
	case "dirty":
		return notMerged("it conflicts with its base")
	case "blocked":
		return notMerged("a rule of the base branch still asks for something, such as a review")
	case "behind":
		return notMerged("the branch is behind its base")
	default:
		// Nothing was sent, and GitHub may know a moment later.
		return failed(executors.Network, "not merged: GitHub has not yet worked out whether it can be")
	}
	// "unstable" is said of a failed check and of a pending one alike, and one may have failed since
	// the caller looked.
	passed, broken, pending, err := f.checks(ctx, r, account, commit)
	switch {
	case err != nil:
		return err
	case broken > 0:
		return notMerged("a check failed")
	case pending > 0:
		return failed(executors.Network, "not merged: a check has not ended")
	case passed == 0 && !unchecked:
		return notMerged("no check ran")
	}

	res, err := f.ask(ctx, r, account, http.MethodPut, "/pulls/"+strconv.Itoa(number)+"/merge",
		map[string]string{"sha": commit, "merge_method": method})
	if err != nil {
		return err
	}
	lost := failed(executors.Unknown, "GitHub's answer to the merge cannot be read", forge.ErrUnknown)
	switch res.status {
	case http.StatusOK:
		var done struct {
			Merged bool `json:"merged"`
		}
		if err := json.Unmarshal(res.content, &done); err != nil || !done.Merged {
			return lost
		}
		return nil
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnprocessableEntity:
		// GitHub says so when another pull request was merged a moment before. Nothing was merged, and
		// the next try may.
		if res.status == http.StatusMethodNotAllowed && strings.Contains(res.message, "Base branch was modified") {
			return failed(executors.Network, "not merged: "+res.message)
		}
		// A 403 may also ask to wait, which is no refusal.
		if res.header.Get("Retry-After") == "" && res.header.Get("X-RateLimit-Remaining") != "0" {
			return notMerged(strings.TrimSpace(fmt.Sprintf("%d %s", res.status, res.message)))
		}
	}
	if res.status < 300 {
		return lost
	}
	return refused(r, account, http.MethodPut, res)
}
