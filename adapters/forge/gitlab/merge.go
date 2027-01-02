package gitlab

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// lookLimit bounds one look at a merge request and the reading before one merge: it takes several
// requests, and a slow server must not hold the looks at every other project.
const lookLimit = 2 * time.Minute

// project is what of the project decides a merge.
type project struct {
	Base   string `json:"default_branch"`
	CI     string `json:"builds_access_level"`
	Squash string `json:"squash_option"`
	Trains bool   `json:"merge_trains_enabled"`
}

// standing is what GitLab's words say of an open merge request.
type standing int

const (
	canMerge standing = iota
	conflicted
	drafted
	behind
	thinking
	// piping is a word about pipelines, which Reel reads for itself.
	piping
	// ruled is a rule that asks for something else, and whatever word is not known.
	ruled
)

func (m request) standing() standing {
	switch word := m.Status; {
	case m.Conflicts || word == "conflict":
		return conflicted
	case m.Draft || word == "draft_status":
		return drafted
	case word == "mergeable":
		return canMerge
	case word == "need_rebase":
		return behind
	case word == "checking" || word == "unchecked" || word == "preparing" || word == "approvals_syncing":
		return thinking
	case word == "ci_still_running" || word == "ci_must_pass":
		return piping
	}
	return ruled
}

// notMerged is a refusal: GitLab did not merge, or Reel did not ask it to, and it will not as things
// stand.
func notMerged(why string) error { return fmt.Errorf("%w: %s", forge.ErrRefused, why) }

// later is a merge that did not happen and may at the next try.
func later(why string) error { return failed(executors.Network, "not merged: "+why) }

func mergeRequest(number int) string { return "/merge_requests/" + strconv.Itoa(number) }

func (s *session) request(ctx context.Context, number int) (request, error) {
	var m request
	_, err := s.get(ctx, s.project()+mergeRequest(number), &m)
	m.IID = number
	return m, err
}

// unfinished is a merge request that is neither open nor over, which is never taken for closed.
func (s *session) unfinished(state string) error {
	if state == "locked" {
		return failed(executors.Network, "GitLab is still merging it", forge.ErrMerging)
	}
	return failed(executors.Network, "GitLab has not finished with the merge request: it is "+safe([]byte(state), s.token))
}

var noLastCommit = failed(executors.Network, "GitLab shows the merge request without its last commit")

// never is why Reel cannot merge an open merge request at all, "" when it can.
func never(m request, p project) string {
	switch {
	case m.Status == "":
		return "GitLab does not say whether it can be merged; Reel needs GitLab 15.6 or newer"
	case p.Trains:
		return "the project merges through a merge train, which Reel does not pass by"
	}
	return ""
}

// State is how a merge request stands now, with the pipelines of its last commit. Those of one that
// is over are not asked for.
func (f *Forge) State(ctx context.Context, r forge.Repository, account string, number int, required []string) (forge.State, error) {
	var none forge.State
	if number < 1 {
		return none, failed(executors.Configuration, "there is no merge request with this number")
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(ctx, r, account)
	if err != nil {
		return none, err
	}
	defer s.done()
	m, err := s.request(ctx, number)
	switch {
	case err != nil:
		return none, err
	case m.State != "opened" && m.State != "merged" && m.State != "closed":
		return none, s.unfinished(m.State)
	case !fullHash.MatchString(m.SHA):
		return none, noLastCommit
	}
	state := forge.State{Merged: m.State == "merged", Closed: m.State == "closed", Head: m.SHA, Base: m.Target}
	if m.State != "opened" {
		return state, nil
	}
	var p project
	if _, err := s.get(ctx, s.project(), &p); err != nil {
		return none, err
	}
	if why := never(m, p); why != "" {
		return none, notMerged(why)
	}
	stands := m.standing()
	state.Draft = m.Draft || m.Status == "draft_status"
	state.Conflict, state.Behind, state.Blocked = stands == conflicted, stands == behind, stands == ruled
	var red []int
	var took forge.Span
	if state.Passed, state.Failed, state.Pending, err = s.checks(ctx, m, p, func(one pipeline) {
		// A time that cannot be read is no time.
		began, _ := time.Parse(time.RFC3339, one.Created)
		done, _ := time.Parse(time.RFC3339, one.Updated)
		// One that is still being canceled is red and not over.
		if one.Status != "canceling" {
			took.Add(began, done)
		}
		if one.Status != "success" {
			red = append(red, one.ID)
		}
	}); err != nil {
		return none, err
	}
	if state.Missing, err = s.missing(ctx, m, p, required); err != nil {
		return none, err
	}
	// Last, so that a slow answer takes no time from what the merge is decided by.
	state.Took = took.Said()
	state.Red, state.Unnamed = s.redJobs(ctx, red)
	return state, nil
}

// ChecksRun looks at the newest merge requests, whatever became of them.
func (f *Forge) ChecksRun(ctx context.Context, r forge.Repository, account, base string) (forge.ChecksRun, error) {
	var out, none forge.ChecksRun
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(ctx, r, account)
	if err != nil {
		return none, err
	}
	defer s.done()
	var p project
	if _, err := s.get(ctx, s.project(), &p); err != nil {
		return none, err
	}
	newest, err := s.newest(ctx, base)
	if err != nil {
		return none, err
	}
	for _, listed := range newest {
		// Only one asked for by itself names its pipeline.
		m, err := s.request(ctx, listed)
		if err != nil {
			return none, err
		}
		// One that was moved into base has base's own commit for its last, with base's pipelines.
		passed, broken, pending, err := s.checksBeside(ctx, m, p, base, nil)
		if err != nil {
			return none, err
		}
		out.Looked++
		if out.Seen = passed+broken+pending > 0; out.Seen || out.Looked == forge.NewestPulls {
			break
		}
	}
	return out, nil
}

// Signed asks for the push rule, which holds of every branch alike. A plan of GitLab without such rules has none, and a
// project that never set one has nothing in its place.
func (f *Forge) Signed(ctx context.Context, r forge.Repository, account, _ string) (bool, error) {
	s, err := f.as(ctx, r, account)
	if err != nil {
		return false, err
	}
	defer s.done()
	res, err := s.ask(ctx, http.MethodGet, s.project()+"/push_rule", nil)
	switch {
	case err != nil:
		return false, err
	// A project the account does not see is told by its name.
	case res.status == http.StatusNotFound && !strings.Contains(string(res.content), "Project"):
		return false, nil
	case res.status != http.StatusOK:
		return false, s.refused(http.MethodGet, res)
	}
	var rule struct {
		Signed bool `json:"reject_unsigned_commits"`
	}
	if err := json.Unmarshal(res.content, &rule); err != nil {
		return false, failed(executors.Network, "GitLab's answer about the push rule cannot be read")
	}
	return rule.Signed, nil
}

// CheckNames are the names of the jobs that ran on the newest merge requests.
func (f *Forge) CheckNames(ctx context.Context, r forge.Repository, account, base string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(ctx, r, account)
	if err != nil {
		return nil, err
	}
	defer s.done()
	var p project
	if _, err := s.get(ctx, s.project(), &p); err != nil {
		return nil, err
	}
	if p.CI == "disabled" {
		return nil, nil
	}
	newest, err := s.newest(ctx, base)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, listed := range newest[:min(len(newest), forge.NewestPulls)] {
		m, err := s.request(ctx, listed)
		if err != nil {
			return nil, err
		}
		ours, _, err := s.pipelines(ctx, m)
		if err != nil {
			return nil, err
		}
		for _, one := range ours {
			if one.Ref == base {
				continue
			}
			jobs, err := s.jobs(ctx, one.ID)
			if err != nil {
				return nil, err
			}
			for _, j := range jobs {
				if j.Status != "skipped" && j.Status != "manual" && j.Status != "created" {
					out = append(out, j.Name)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// newest are the numbers of the newest merge requests of the project's own branches into base, open
// or not, the newest first.
func (s *session) newest(ctx context.Context, base string) ([]int, error) {
	var listed []request
	query := url.Values{"state": {"all"}, "target_branch": {base}, "order_by": {"created_at"}, "sort": {"desc"}, "per_page": {strconv.Itoa(forge.NewestListed)}}
	if _, err := s.get(ctx, s.project()+"/merge_requests?"+query.Encode(), &listed); err != nil {
		return nil, err
	}
	var out []int
	for _, m := range listed {
		if m.Target == base && m.From == m.Project && fullHash.MatchString(m.SHA) {
			out = append(out, m.IID)
		}
	}
	return out, nil
}

// job is one of a pipeline. GitLab lists the latest try of each alone.
type job struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	AllowFailure bool   `json:"allow_failure"`
}

func (s *session) jobs(ctx context.Context, pipeline int) ([]job, error) {
	return pages[job](ctx, s, s.project()+"/pipelines/"+strconv.Itoa(pipeline)+"/jobs", url.Values{}, "jobs of a pipeline")
}

// Reviews are not read here yet: an approval of GitLab is no review of a commit.
func (*Forge) Reviews(context.Context, forge.Repository, string, int) (forge.Reviews, error) {
	return forge.Reviews{}, failed(executors.Configuration, "Reel does not read reviews on GitLab yet", forge.ErrNoReviews)
}

// Asked is nobody: whose turn it is follows from the reviews.
func (*Forge) Asked(context.Context, forge.Repository, string, []int) ([]forge.Asked, error) {
	return nil, failed(executors.Configuration, "Reel does not read reviews on GitLab yet", forge.ErrNoReviews)
}

// Ending is how a merge request ended, if it has.
func (f *Forge) Ending(ctx context.Context, r forge.Repository, account string, number int, commit string) (forge.Ending, error) {
	var none forge.Ending
	if number < 1 || !fullHash.MatchString(commit) {
		return none, failed(executors.Configuration, "there is no merge request with this number, or the commit is not a full hash")
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(ctx, r, account)
	if err != nil {
		return none, err
	}
	defer s.done()
	m, err := s.request(ctx, number)
	switch {
	case err != nil:
		return none, err
	case m.State == "opened":
		return forge.Ending{Open: true}, nil
	case m.State == "closed":
		return none, nil
	case m.State != "merged":
		return none, s.unfinished(m.State)
	case !fullHash.MatchString(m.SHA):
		return none, noLastCommit
	}
	out := forge.Ending{Merged: true, Base: m.Target, Holds: m.SHA == commit}
	// A time that cannot be read is no time.
	out.At, _ = time.Parse(time.RFC3339, m.MergedAt)
	if !out.Holds {
		if out.Holds, err = s.holds(ctx, number, commit); err != nil {
			return none, err
		}
	}
	return out, nil
}

// holds reports whether the commit is among those of a merge request. One beyond the pages that are
// read is not known to be there.
func (s *session) holds(ctx context.Context, number int, commit string) (bool, error) {
	for page := 1; page <= maxPages; page++ {
		var found []struct {
			ID string `json:"id"`
		}
		path := fmt.Sprintf("%s%s/commits?per_page=%d&page=%d", s.project(), mergeRequest(number), pageSize, page)
		header, err := s.get(ctx, path, &found)
		if err != nil {
			return false, err
		}
		for _, c := range found {
			if c.ID == commit {
				return true, nil
			}
		}
		// As pages reads: GitLab names the next one, or a full page without the header may not be the last.
		_, told := header["X-Next-Page"]
		if header.Get("X-Next-Page") == "" && (told || len(found) < pageSize) {
			break
		}
	}
	return false, nil
}

// Merge merges a merge request as the commit and as no other.
//
// GitLab merges with a red or running pipeline where the project does not ask for a passed one, so
// everything is read again right before the request.
func (f *Forge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string, required []string) error {
	return f.merge(ctx, r, account, number, commit, required, false)
}

// MergeUnchecked is Merge that also takes a commit on which no check ran.
func (f *Forge) MergeUnchecked(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	return f.merge(ctx, r, account, number, commit, nil, true)
}

func (f *Forge) merge(ctx context.Context, r forge.Repository, account string, number int, commit string, required []string, unchecked bool) error {
	// Without a commit GitLab would merge whatever the branch holds.
	if number < 1 || !fullHash.MatchString(commit) {
		return failed(executors.Configuration, "there is no merge request with this number, or the commit is not a full hash")
	}
	reading, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(reading, r, account)
	if err != nil {
		return err
	}
	defer s.done()
	squash, merged, err := s.mayMerge(reading, number, commit, required, unchecked)
	if err != nil || merged {
		return err
	}
	return s.send(ctx, number, commit, squash)
}

// over settles a merge of a merge request that is not open with the commit: merged already, or the
// reason why it is not to be merged now.
func (s *session) over(m request, commit string) (merged bool, err error) {
	switch {
	case !fullHash.MatchString(m.SHA):
		return false, noLastCommit
	case m.SHA != commit:
		return false, notMerged("the branch holds another commit, " + m.SHA)
	case m.State == "merged":
		return true, nil
	case m.State == "closed":
		return false, notMerged("the merge request is closed")
	case m.State != "opened":
		return false, s.unfinished(m.State)
	}
	return false, nil
}

// held is what GitLab's words hold an open merge request for, nil when the pipelines decide.
func (s *session) held(m request) error {
	switch m.standing() {
	case conflicted:
		return fmt.Errorf("%w: it conflicts with its base", forge.ErrConflict)
	case drafted:
		return notMerged("the merge request is a draft")
	case behind:
		return later("the branch is behind its base")
	case thinking:
		return later("GitLab has not yet worked out whether it can be")
	case ruled:
		return notMerged("a rule of the merge request still asks for something: " + safe([]byte(m.Status), s.token))
	}
	return nil
}

// mayMerge reads all that a merge depends on and says how to ask for it.
func (s *session) mayMerge(ctx context.Context, number int, commit string, required []string, unchecked bool) (squash, merged bool, err error) {
	m, err := s.request(ctx, number)
	if err != nil {
		return false, false, err
	}
	if merged, err = s.over(m, commit); merged || err != nil {
		return false, merged, err
	}
	var p project
	if _, err := s.get(ctx, s.project(), &p); err != nil {
		return false, false, err
	}
	switch why := never(m, p); {
	case m.From != m.Project:
		return false, false, notMerged("it comes from another project")
	case p.Base == "" || m.Target != p.Base:
		// Somebody may have pointed it at another branch, which the person said no yes to.
		return false, false, notMerged("it no longer goes into the default branch")
	case why != "":
		return false, false, notMerged(why)
	}
	if err := s.held(m); err != nil {
		return false, false, err
	}
	passed, broken, pending, err := s.checks(ctx, m, p, nil)
	switch {
	case err != nil:
	case broken > 0:
		err = notMerged("a check failed")
	case pending > 0:
		err = later("a check has not ended")
	case passed == 0 && !unchecked:
		err = notMerged("no check ran")
	case m.standing() == piping:
		err = later("GitLab still waits for its pipeline")
	default:
		var missing []string
		if missing, err = s.missing(ctx, m, p, required); err == nil && len(missing) > 0 {
			err = notMerged("the check `" + missing[0] + "` did not pass on this commit")
		}
	}
	return p.Squash == "always" || p.Squash == "default_on", false, err
}

// send asks for the merge. It never asks GitLab to merge later by itself: that would merge what Reel
// has not looked at.
func (s *session) send(ctx context.Context, number int, commit string, squash bool) error {
	res, err := s.ask(ctx, http.MethodPut, s.project()+mergeRequest(number)+"/merge",
		map[string]any{"sha": commit, "squash": squash, "should_remove_source_branch": false})
	if err != nil {
		return err
	}
	said := fmt.Sprintf("%d %s", res.status, res.content)
	switch {
	case res.status < 300:
		var m request
		if res.status == http.StatusOK && json.Unmarshal(res.content, &m) == nil && m.State == "merged" && m.SHA == commit {
			return nil
		}
		return failed(executors.Unknown, "GitLab's answer to the merge does not say that it merged", forge.ErrUnknown)
	case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
		// The token was taken a moment before: it is this merge the account may not make.
		return notMerged(s.account + " is not allowed to merge it: " + said)
	case res.status < 400 || res.status == http.StatusTooManyRequests || res.status >= 500:
		return s.refused(http.MethodPut, res)
	}
	return s.readAgain(ctx, number, commit, said)
}

// readAgain tells what a merge GitLab would not make stands on: it says the same of a rule, of another
// commit and of a main branch that moved a moment before.
func (s *session) readAgain(ctx context.Context, number int, commit, said string) error {
	m, err := s.request(ctx, number)
	if err != nil {
		// Neither wrapped as it is nor taken for a refusal: nothing was merged, and the next try may.
		return later("GitLab refused (" + said + ") and the merge request cannot be read again: " + err.Error())
	}
	if merged, err := s.over(m, commit); merged || err != nil {
		return err
	}
	if err := s.held(m); err != nil {
		return fmt.Errorf("%w (GitLab said: %s)", err, said)
	}
	return later("GitLab refused: " + said)
}

type pipeline struct {
	ID      int    `json:"id"`
	SHA     string `json:"sha"`
	Ref     string `json:"ref"`
	Status  string `json:"status"`
	Source  string `json:"source"`
	Created string `json:"created_at"`
	Updated string `json:"updated_at"`
}

// checks counts the pipelines of the merge request's commit by how they stand. One that was skipped,
// or passed with no job that did, is in none of the counts. over, unless nil, is told each passed and
// each red one.
func (s *session) checks(ctx context.Context, m request, p project, over func(pipeline)) (passed, broken, pending int, err error) {
	return s.checksBeside(ctx, m, p, "", over)
}

// checksBeside is checks without the pipelines of the branch, none for "".
func (s *session) checksBeside(ctx context.Context, m request, p project, branch string, over func(pipeline)) (passed, broken, pending int, err error) {
	if p.CI == "disabled" {
		return 0, 0, 0, nil
	}
	ours, unproven, err := s.pipelines(ctx, m)
	if err != nil {
		return 0, 0, 0, err
	}
	pending = len(unproven)
	// The lists lag behind: what GitLab names as the pipeline of the merge request is waited for.
	if m.Head != nil && !unproven[m.Head.ID] {
		if _, listed := ours[m.Head.ID]; !listed {
			pending++
		}
	}
	for _, one := range ours {
		if branch != "" && one.Ref == branch {
			continue
		}
		switch one.Status {
		case "success":
			ran, err := s.ran(ctx, one)
			if err != nil {
				return 0, 0, 0, err
			}
			if ran {
				passed++
				if over != nil {
					over(one)
				}
			}
		case "failed", "canceled", "canceling":
			broken++
			if over != nil {
				over(one)
			}
		case "skipped":
		default:
			// Whatever is not known to be over is waited for.
			pending++
		}
	}
	return passed, broken, pending, nil
}

// redJobs are the names of the jobs that broke the pipelines, sorted and each once, and how many of the
// pipelines have none. They only tell which check it was: a pipeline whose jobs cannot be had is red
// all the same.
func (s *session) redJobs(ctx context.Context, pipelines []int) (names []string, unnamed int) {
	slices.Sort(pipelines)
	for _, id := range pipelines {
		jobs, err := s.jobs(ctx, id)
		if err != nil {
			jobs = nil
		}
		before := len(names)
		for _, j := range jobs {
			if (j.Status == "failed" || j.Status == "canceled") && !j.AllowFailure && j.Name != "" {
				names = append(names, j.Name)
			}
		}
		if len(names) == before {
			unnamed++
		}
	}
	slices.Sort(names)
	return slices.Compact(names), unnamed
}

// missing are the required names that no job of the counted pipelines proves: every latest try of that
// name succeeded, one that may fail too.
func (s *session) missing(ctx context.Context, m request, p project, required []string) ([]string, error) {
	if len(required) == 0 {
		return nil, nil
	}
	succeeded := map[string]bool{}
	if p.CI != "disabled" {
		ours, _, err := s.pipelines(ctx, m)
		if err != nil {
			return nil, err
		}
		for _, one := range ours {
			jobs, err := s.jobs(ctx, one.ID)
			if err != nil {
				return nil, err
			}
			for _, j := range jobs {
				before, seen := succeeded[j.Name]
				succeeded[j.Name] = j.Status == "success" && (before || !seen)
			}
		}
	}
	return forge.Missing(required, succeeded), nil
}

// ran reports whether a passed pipeline checked anything: a job of it passed, or it stands for an
// outside check, which has no job.
func (s *session) ran(ctx context.Context, p pipeline) (bool, error) {
	if p.Source == "external" {
		return true, nil
	}
	var jobs []struct {
		Status string `json:"status"`
	}
	// One is enough, so this list is not read to its end.
	_, err := s.get(ctx, s.project()+"/pipelines/"+strconv.Itoa(p.ID)+"/jobs?scope[]=success&per_page=1", &jobs)
	return err == nil && len(jobs) > 0 && jobs[0].Status == "success", err
}

// pipelines are those that ran on the commit, by their number: those of its hash, those of a merged
// result of it, and the children of all these. unproven are those of which it could not be told.
func (s *session) pipelines(ctx context.Context, m request) (ours map[int]pipeline, unproven map[int]bool, err error) {
	ours, unproven = map[int]pipeline{}, map[int]bool{}
	take := func(list []pipeline, sha string) {
		for _, p := range list {
			// One of a merge train runs on what is to come. The whole ref is compared: a branch may be
			// named so.
			if p.SHA == sha && p.Ref != "refs/merge-requests/"+strconv.Itoa(m.IID)+"/train" {
				ours[p.ID] = p
			}
		}
	}
	of := func(sha string, query url.Values) error {
		query.Set("sha", sha)
		list, err := pages[pipeline](ctx, s, s.project()+"/pipelines", query, "pipelines")
		take(list, sha)
		return err
	}
	if err := of(m.SHA, url.Values{}); err != nil {
		return nil, nil, err
	}
	listed, err := pages[pipeline](ctx, s, s.project()+mergeRequest(m.IID)+"/pipelines", url.Values{}, "pipelines of the merge request")
	if err != nil {
		return nil, nil, err
	}
	take(listed, m.SHA)
	var pushed *time.Time
	for _, p := range listed {
		if p.SHA == m.SHA || p.Ref != "refs/merge-requests/"+strconv.Itoa(m.IID)+"/merge" {
			continue
		}
		if pushed == nil {
			first, err := s.pushed(ctx, m)
			if err != nil {
				return nil, nil, err
			}
			pushed = &first
		}
		created, err := time.Parse(time.RFC3339, p.Created)
		if err != nil || pushed.IsZero() {
			unproven[p.ID] = true
			continue
		}
		// An older one is of an earlier commit, and its own commit may be gone by now.
		if created.Before(*pushed) {
			continue
		}
		is, known, err := s.mergeOf(ctx, p.SHA, m.SHA)
		switch {
		case err != nil:
			return nil, nil, err
		case !known:
			unproven[p.ID] = true
		case is:
			ours[p.ID] = p
		}
	}
	// A child runs on the hash of its parent, at any depth.
	hashes := map[string]bool{}
	for _, p := range ours {
		hashes[p.SHA] = true
	}
	for sha := range hashes {
		if err := of(sha, url.Values{"source": {"parent_pipeline"}}); err != nil {
			return nil, nil, err
		}
	}
	return ours, unproven, nil
}

// pushed is when the merge request first had its commit, zero when that cannot be told.
func (s *session) pushed(ctx context.Context, m request) (time.Time, error) {
	var first time.Time
	versions, err := pages[struct {
		SHA     string `json:"head_commit_sha"`
		Created string `json:"created_at"`
	}](ctx, s, s.project()+mergeRequest(m.IID)+"/versions", url.Values{}, "versions of the merge request")
	if err != nil {
		return first, err
	}
	for _, v := range versions {
		if v.SHA != m.SHA {
			continue
		}
		at, err := time.Parse(time.RFC3339, v.Created)
		if err != nil {
			return time.Time{}, nil
		}
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	return first, nil
}

// mergeOf reports whether the commit joins ours into another, as a merged result does: of two
// parents, ours second. A commit somebody put on top of ours has ours first. known is false where
// GitLab does not serve the commit.
func (s *session) mergeOf(ctx context.Context, commit, ours string) (is, known bool, err error) {
	if !fullHash.MatchString(commit) {
		return false, false, nil
	}
	res, err := s.ask(ctx, http.MethodGet, s.project()+"/repository/commits/"+commit, nil)
	switch {
	case err != nil:
		return false, false, err
	case res.status == http.StatusNotFound:
		return false, false, nil
	case res.status != http.StatusOK:
		return false, false, s.refused(http.MethodGet, res)
	}
	var found struct {
		Parents []string `json:"parent_ids"`
	}
	if json.Unmarshal(res.content, &found) != nil {
		return false, false, failed(executors.Network, "GitLab's answer cannot be read")
	}
	return len(found.Parents) == 2 && found.Parents[1] == ours, true, nil
}

// Close closes an open merge request whose last commit is commit, without a merge. It reads the
// request itself and not its State, which refuses one that Reel can never merge.
func (f *Forge) Close(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	if number < 1 || !fullHash.MatchString(commit) {
		return failed(executors.Configuration, "there is no merge request with this number, or the commit is not a full hash")
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.looking, lookLimit))
	defer cancel()
	s, err := f.as(ctx, r, account)
	if err != nil {
		return err
	}
	defer s.done()
	m, err := s.request(ctx, number)
	switch {
	case err != nil:
		return err
	case m.State == "merged":
		return notMerged("the merge request is merged already")
	case m.State == "closed":
		return nil
	case m.State != "opened":
		return s.unfinished(m.State)
	case m.SHA != commit:
		return notMerged("the branch holds another commit than " + commit)
	}
	res, err := s.ask(ctx, http.MethodPut, s.project()+mergeRequest(number), map[string]string{"state_event": "close"})
	if err != nil {
		return err
	}
	if res.status >= 300 {
		return s.refused(http.MethodPut, res)
	}
	var now request
	if res.status != http.StatusOK || json.Unmarshal(res.content, &now) != nil || now.State != "closed" {
		return failed(executors.Unknown, "GitLab did not say that the merge request is closed", forge.ErrUnknown)
	}
	return nil
}

// Touching returns the open merge requests from the branch of this repository and into it, from
// whatever repository.
func (f *Forge) Touching(ctx context.Context, r forge.Repository, account, branch string) ([]forge.PullRequest, error) {
	s, err := f.as(ctx, r, account)
	if err != nil {
		return nil, err
	}
	defer s.done()
	var all []forge.PullRequest
	seen := map[int]bool{}
	for _, side := range []string{"source_branch", "target_branch"} {
		found, err := pages[request](ctx, s, s.project()+"/merge_requests",
			url.Values{"state": {"opened"}, side: {branch}}, "merge requests of the branch")
		if err != nil {
			return nil, err
		}
		for _, m := range found {
			// A fork's branch of the same name is listed too.
			from := m.Source == branch && m.From == m.Project
			if !from && m.Target != branch || seen[m.IID] {
				continue
			}
			pr, err := m.checked(r.Host)
			if err != nil {
				return nil, failed(executors.Validation, "GitLab named a merge request: "+err.Error())
			}
			seen[m.IID], all = true, append(all, pr)
		}
	}
	return all, nil
}
