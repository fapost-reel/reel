package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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
	MergedAt       string `json:"merged_at"`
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
func (f *Forge) State(ctx context.Context, r forge.Repository, account string, number int, required []string) (forge.State, error) {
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
	s.Base = p.Base.Ref
	s.Conflict = p.MergeableState == "dirty"
	s.Behind = p.MergeableState == "behind"
	s.Blocked = p.MergeableState == "blocked"
	if err = f.checks(ctx, r, account, p.Head.SHA, required, &s); err != nil {
		return forge.State{}, err
	}
	return s, nil
}

// shownCommits is the most commits of a pull request that GitHub lists.
const shownCommits = 250

// ChecksRun looks at the newest pull requests, whatever became of them.
func (f *Forge) ChecksRun(ctx context.Context, r forge.Repository, account, base string) (forge.ChecksRun, error) {
	var out forge.ChecksRun
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return out, err
	}
	defer done()
	heads, err := f.newest(ctx, r, account, base)
	if err != nil {
		return out, err
	}
	for _, sha := range heads {
		names, running, err := f.ranBeside(ctx, r, account, sha, base)
		if err != nil {
			return forge.ChecksRun{}, err
		}
		out.Seen = running || len(names) > 0
		out.Looked++
		if out.Seen || out.Looked == forge.NewestPulls {
			break
		}
	}
	return out, nil
}

// CheckNames are the names of the checks that ran on the newest pull requests.
func (f *Forge) CheckNames(ctx context.Context, r forge.Repository, account, base string) ([]string, error) {
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return nil, err
	}
	defer done()
	heads, err := f.newest(ctx, r, account, base)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, sha := range heads[:min(len(heads), forge.NewestPulls)] {
		names, _, err := f.ranBeside(ctx, r, account, sha, base)
		if err != nil {
			return nil, err
		}
		out = append(out, names...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// newest are the last commits of the newest pull requests of the repository's own branches into base,
// open or not, the newest first.
func (f *Forge) newest(ctx context.Context, r forge.Repository, account, base string) ([]string, error) {
	var listed []struct {
		Head struct {
			SHA  string `json:"sha"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	query := url.Values{"state": {"all"}, "base": {base}, "sort": {"created"}, "direction": {"desc"}, "per_page": {strconv.Itoa(forge.NewestListed)}}
	if err := f.get(ctx, r, account, "/pulls?"+query.Encode(), &listed); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range listed {
		// GitHub passes over a filter it cannot read and lists everything. A fork's may have to be let run first.
		if p.Base.Ref == base && strings.EqualFold(p.Head.Repo.FullName, r.Owner+"/"+r.Name) && fullHash.MatchString(p.Head.SHA) {
			out = append(out, p.Head.SHA)
		}
	}
	return out, nil
}

// Ending is how a pull request ended, if it has.
func (f *Forge) Ending(ctx context.Context, r forge.Repository, account string, number int, commit string) (forge.Ending, error) {
	var none forge.Ending
	if !fullHash.MatchString(commit) {
		return none, failed(executors.Configuration, "the commit asked about is not a full hash")
	}
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return none, err
	}
	defer done()
	p, err := f.pullRequest(ctx, r, account, number)
	switch {
	case err != nil:
		return none, err
	case p.State == "open":
		return forge.Ending{Open: true}, nil
	case !p.Merged:
		return none, nil
	}
	out := forge.Ending{Merged: true, Base: p.Base.Ref, Holds: p.Head.SHA == commit}
	// A time that cannot be read is no time.
	out.At, _ = time.Parse(time.RFC3339, p.MergedAt)
	if !out.Holds {
		if out.Holds, err = f.holds(ctx, r, account, number, commit); err != nil {
			return none, err
		}
	}
	return out, nil
}

// holds reports whether the commit is among those of a pull request. One beyond what GitHub lists is
// not known to be there.
func (f *Forge) holds(ctx context.Context, r forge.Repository, account string, number int, commit string) (bool, error) {
	for page := 1; (page-1)*pageSize < shownCommits; page++ {
		var found []struct {
			SHA string `json:"sha"`
		}
		path := fmt.Sprintf("/pulls/%d/commits?per_page=%d&page=%d", number, pageSize, page)
		if err := f.get(ctx, r, account, path, &found); err != nil {
			return false, err
		}
		for _, c := range found {
			if c.SHA == commit {
				return true, nil
			}
		}
		if len(found) < pageSize {
			break
		}
	}
	return false, nil
}

// ranBeside are the names of the checks that ran or run on the commit and were no workflow run of the
// branch base: a pull request that was moved into base has base's own commit for its last. GitHub names
// the branch of a workflow run alone, so another app's check always counts. running says that a run of a
// workflow is not over, which may not have listed its checks yet.
func (f *Forge) ranBeside(ctx context.Context, r forge.Repository, account, sha, base string) (names []string, running bool, err error) {
	listed, err := counted[checkRun](ctx, f, r, account, "/commits/"+sha+"/check-runs?filter=all", "check_runs", "check runs")
	if err != nil {
		return nil, false, err
	}
	flows, _, err := f.flows(ctx, r, account, sha, nil)
	if err != nil {
		return nil, false, err
	}
	statuses, err := f.statuses(ctx, r, account, sha)
	if err != nil {
		return nil, false, err
	}
	for _, w := range flows {
		running = running || w.Branch != base && !w.ended()
	}
	for _, c := range listed {
		if w, known := flows[c.Suite.ID]; !(known && w.Branch == base) && c.Conclusion != "skipped" && c.Conclusion != "neutral" {
			names = append(names, c.Name)
		}
	}
	for _, s := range statuses {
		names = append(names, s.name)
	}
	return names, running, nil
}

// checks counts into state the check runs and statuses of a commit by how they stand, names the red
// ones and tells which of the required names none of them proves.
func (f *Forge) checks(ctx context.Context, r forge.Repository, account, sha string, required []string, state *forge.State) error {
	words, err := f.checkRuns(ctx, r, account, sha)
	if err != nil {
		return err
	}
	statuses, err := f.statuses(ctx, r, account, sha)
	if err != nil {
		return err
	}
	var took forge.Span
	succeeded := map[string]bool{}
	for _, s := range append(words, statuses...) {
		// Of whatever app or group of runs, and a status too: every one of the name.
		before, seen := succeeded[s.name]
		succeeded[s.name] = s.word == "success" && (before || !seen)
		switch {
		case s.word == "success":
			state.Passed++
		case red(s.word):
			state.Failed++
			if s.name == "" {
				state.Unnamed++
			} else {
				state.Red = append(state.Red, s.name)
			}
		case s.word == "skipped" || s.word == "neutral":
		default:
			// Whatever is not known to be over is waited for.
			state.Pending++
		}
		took.Add(s.took.Began, s.took.Done)
	}
	// Out of maps, so in no order of its own.
	slices.Sort(state.Red)
	state.Red = slices.Compact(state.Red)
	state.Took, state.Missing = took.Said(), forge.Missing(required, succeeded)
	return nil
}

// checkWord is how a check stands, under its name; "" is a workflow run that no check speaks for.
type checkWord struct {
	name, word string
	// took is that of what of it ended.
	took forge.Span
}

// short refuses checks that cannot all be read: a part of them must never pass for all of them.
func short(why string) error {
	return failed(executors.Validation, "the checks of the commit cannot all be read: "+why)
}

var tooMany = fmt.Sprintf("there are more than %d of them", pageSize*maxPages)

// red reports whether the word says that a check broke.
func red(word string) bool {
	switch word {
	case "failure", "cancelled", "timed_out", "action_required", "startup_failure", "error":
		return true
	}
	return false
}

// passes reports whether the word says that nothing stands against the commit.
func passes(word string) bool { return word == "success" || word == "skipped" || word == "neutral" }

// counted is a list that GitHub says the size of, read to its end. path ends with a query.
func counted[T any](ctx context.Context, f *Forge, r forge.Repository, account, path, key, what string) ([]T, error) {
	var all []T
	for number := 1; ; number++ {
		var page map[string]json.RawMessage
		if err := f.get(ctx, r, account, fmt.Sprintf("%s&per_page=%d&page=%d", path, pageSize, number), &page); err != nil {
			return nil, err
		}
		var total *int
		var items []T
		if json.Unmarshal(page["total_count"], &total) != nil || total == nil {
			return nil, short("GitHub does not say how many " + what + " there are")
		}
		if *total > pageSize*maxPages {
			return nil, short("there are too many " + what)
		}
		if err := json.Unmarshal(page[key], &items); err != nil {
			return nil, failed(executors.Network, "GitHub's answer cannot be read")
		}
		if all = append(all, items...); len(all) >= *total {
			return all, nil
		}
		if len(items) == 0 || number == maxPages {
			return nil, short("GitHub lists fewer " + what + " than it counts")
		}
	}
}

// checkRun is one check run as GitHub lists it, of whatever attempt.
type checkRun struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	Suite       struct {
		ID int64 `json:"id"`
	} `json:"check_suite"`
	App struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
	} `json:"app"`
}

// flow is a run of a workflow, whose id grows with each new one and stays when it is run again.
type flow struct {
	ID       int64  `json:"id"`
	Suite    int64  `json:"check_suite_id"`
	Workflow int64  `json:"workflow_id"`
	Event    string `json:"event"`
	Branch   string `json:"head_branch"`
	Status   string `json:"status"`
	// Conclusion and Started are those of the latest attempt.
	Conclusion string     `json:"conclusion"`
	Started    string     `json:"run_started_at"`
	Attempt    int        `json:"run_attempt"`
	Pulls      []struct{} `json:"pull_requests"`
}

// ended reports whether the run is over and says how.
func (w flow) ended() bool {
	return w.Status == "completed" && (red(w.Conclusion) || passes(w.Conclusion))
}

// group names the runs whose checks a later one of them may answer for: those of one workflow, at
// one event, on one branch. A run whose inputs or base may have been others stands for itself.
func (w flow) group() string {
	if w.Event == "workflow_dispatch" || w.Event == "repository_dispatch" || len(w.Pulls) > 1 {
		return fmt.Sprint("suite ", w.Suite)
	}
	return fmt.Sprintf("%d %q %q", w.Workflow, w.Event, w.Branch)
}

// instance is a check run with its place among those of the same check.
type instance struct {
	id   int64
	word string
	// started is zero when GitHub does not say, done too, which it is of one that has not ended.
	started, done time.Time
	// run and attempt order the instances; attempt is 0 when it is not known.
	run     int64
	attempt int
	// sealed says that nothing may answer for this one, whatever its place.
	sealed bool
}

func (i instance) after(j instance) bool {
	return i.run > j.run || i.run == j.run && i.attempt > j.attempt
}

// check is one name of one app: everything that ran under it on the commit, and the runs that may
// still run it again.
type check struct {
	actions bool
	runs    []instance
	flows   []flow
}

// answers reports whether s is a success that is known to be later than the red old.
func (c check) answers(s, old instance) bool {
	// Two jobs of one name in one attempt cannot be told apart.
	alone := func(i instance) bool {
		return !c.actions || !slices.ContainsFunc(c.runs, func(o instance) bool {
			return o.id != i.id && o.run == i.run && o.attempt == i.attempt
		})
	}
	return s.word == "success" && !old.sealed && !s.sealed && old.attempt != 0 && s.attempt != 0 && s.after(old) &&
		!old.started.IsZero() && !s.started.IsZero() && !s.started.Before(old.started) && alone(old) && alone(s)
}

// word says how the check stands, by its latest run. A red one holds until a success that is known
// to be later answers for it; whatever cannot be told keeps the red.
func (c check) word() string {
	at := map[[2]int64]int{}
	newest := int64(0)
	unfinished, unordered := false, false
	for _, i := range c.runs {
		at[[2]int64{i.run, int64(i.attempt)}]++
		newest = max(newest, i.run)
		unfinished = unfinished || i.word == "pending"
		unordered = unordered || i.attempt == 0
	}
	// A repeat is under way: something of the check runs, or a run that may hold it has not listed it.
	repeat, current := unfinished, map[[2]int64]bool{}
	for _, w := range c.flows {
		if w.Status == "completed" {
			continue
		}
		now := [2]int64{w.ID, int64(max(w.Attempt, 1))}
		current[now] = true
		repeat = repeat || at[now] == 0 && (w.ID > newest || w.Attempt > 1)
	}
	broken, here := false, false
	for _, i := range c.runs {
		if red(i.word) && !slices.ContainsFunc(c.runs, func(s instance) bool { return c.answers(s, i) }) {
			broken = true
			here = here || current[[2]int64{i.run, int64(i.attempt)}]
		}
	}
	switch {
	case broken && (here || !repeat):
		return "failure"
	// Without an order the latest is not known, unless all say the same.
	case repeat || unordered && slices.ContainsFunc(c.runs, func(i instance) bool { return i.word != c.runs[0].word }):
		return "pending"
	}
	last := c.runs[0]
	for _, i := range c.runs[1:] {
		if i.after(last) || !last.after(i) && i.id > last.id {
			last = i
		}
	}
	return last.word
}

// checkRuns are the words that say how each check of the commit stands, one for a check. A check is a
// name of an app: of GitHub Actions within a group of workflow runs, of another app within a suite.
// Every attempt is read, so that a failure a later attempt passed over is still seen. To these come
// the words of workflow runs that no check speaks for.
func (f *Forge) checkRuns(ctx context.Context, r forge.Repository, account, sha string) ([]checkWord, error) {
	listed, err := counted[checkRun](ctx, f, r, account, "/commits/"+sha+"/check-runs?filter=all", "check_runs", "check runs")
	if err != nil {
		return nil, err
	}
	actions := func(c checkRun) bool { return c.App.Slug == "github-actions" }
	flows, attempts, err := f.flows(ctx, r, account, sha, listed)
	if err != nil {
		return nil, err
	}
	type key struct {
		app         int64
		group, name string
	}
	checks := map[key]*check{}
	of := func(k key) *check {
		if checks[k] == nil {
			checks[k] = &check{}
		}
		return checks[k]
	}
	byRun := map[int64][]named{}
	for _, c := range listed {
		i := instance{id: c.ID, word: "pending", attempt: 1, run: c.ID}
		if c.Status == "completed" {
			i.word = c.Conclusion
		}
		i.started, _ = time.Parse(time.RFC3339, c.StartedAt)
		if c.Status == "completed" {
			i.done, _ = time.Parse(time.RFC3339, c.CompletedAt)
		}
		group := fmt.Sprint("suite ", c.Suite.ID)
		if actions(c) {
			w, known := flows[c.Suite.ID]
			switch {
			case !known:
				// Nothing is known of its run: the latest by id stands, and answers for no red one.
				i.sealed = true
			case w.Attempt > 1:
				group, i.run, i.attempt = w.group(), w.ID, attempts[c.ID]
			default:
				group, i.run = w.group(), w.ID
			}
			if known {
				byRun[w.ID] = append(byRun[w.ID], named{c.Name, i})
			}
		}
		k := of(key{c.App.ID, group, c.Name})
		k.actions, k.runs = actions(c), append(k.runs, i)
	}
	for k, c := range checks {
		for _, w := range flows {
			if c.actions && w.group() == k.group {
				c.flows = append(c.flows, w)
			}
		}
	}
	words := make([]checkWord, 0, len(checks))
	// within are the words of the checks of each group of runs, explained the runs with a red check
	// that the run did not answer itself: that check holds, or a later success of its own answered it.
	within, explained := map[string][]string{}, map[int64]bool{}
	for k, c := range checks {
		word := c.word()
		var took forge.Span
		for _, i := range c.runs {
			if !i.done.IsZero() && i.word != "skipped" {
				took.Add(i.started, i.done)
			}
		}
		words = append(words, checkWord{name: k.name, word: word, took: took})
		if !c.actions {
			continue
		}
		within[k.group] = append(within[k.group], word)
		for _, i := range c.runs {
			if red(i.word) && !slices.ContainsFunc(c.runs, func(s instance) bool { return s.run == i.run && c.answers(s, i) }) {
				explained[i.run] = true
			}
		}
	}
	ran := map[int64]bool{}
	for id, list := range byRun {
		ran[id] = ranAll(list)
	}
	for _, word := range unlisted(flows, within, explained, ran) {
		words = append(words, checkWord{word: word})
	}
	return words, nil
}

// named is an instance under the name of its check.
type named struct {
	name string
	instance
}

// ranAll reports whether a workflow run ran every check it listed in any attempt: the latest
// instance of each is a success. A re-run of the failed jobs alone may not list again what an
// earlier attempt skipped. An instance of no known attempt has no place among the others, and of two
// of one name in one attempt a later success answers for neither: which of them it is cannot be told.
func ranAll(list []named) bool {
	twin := func(i named) bool {
		return slices.ContainsFunc(list, func(o named) bool { return o.id != i.id && o.name == i.name && o.attempt == i.attempt })
	}
	return !slices.ContainsFunc(list, func(i named) bool {
		ranAgain := !twin(i) && slices.ContainsFunc(list, func(o named) bool {
			return o.name == i.name && o.attempt > i.attempt
		})
		return i.attempt == 0 || i.word != "success" && !ranAgain
	})
}

// unlisted are the words of the workflow runs themselves, one for a group of runs at the most: a run
// may not have listed a check yet, and may have broken without ever making one. Such a red run is
// answered for only by a later one that ran all it listed. A group whose checks already hold the
// commit adds none, and a run that passed is no passed check.
func unlisted(flows map[int64]flow, said map[string][]string, explained, ran map[int64]bool) []string {
	groups := map[string][]flow{}
	for _, w := range flows {
		groups[w.group()] = append(groups[w.group()], w)
	}
	var words []string
	for group, runs := range groups {
		// broken and open are the newest red run that nothing answers for and the newest one that has
		// not ended, by id.
		var broken, open int64
		for _, w := range runs {
			switch {
			case !w.ended():
				open = max(open, w.ID)
			case red(w.Conclusion) && !explained[w.ID] &&
				!slices.ContainsFunc(runs, func(v flow) bool { return ran[v.ID] && w.answeredBy(v) }):
				broken = max(broken, w.ID)
			}
		}
		holds := slices.ContainsFunc(said[group], func(word string) bool { return !passes(word) })
		switch {
		case holds:
		// A later run that is not over may still answer for the red one.
		case open > broken:
			words = append(words, "pending")
		case broken > 0:
			words = append(words, "failure")
		}
	}
	return words
}

// answeredBy reports whether a later run passed, and is known to have started no earlier than w.
func (w flow) answeredBy(s flow) bool {
	was, err := time.Parse(time.RFC3339, w.Started)
	if err != nil {
		return false
	}
	now, err := time.Parse(time.RFC3339, s.Started)
	return err == nil && s.ID > w.ID && s.ended() && s.Conclusion == "success" && !now.Before(was)
}

// flows are the workflow runs of the commit by their check suite, and the attempt each check run of
// a run that was run again ran in, by its id, which is the job's. A list that cannot be read is an
// error, one that is closed to the account too: what only it would show is not known to be absent.
func (f *Forge) flows(ctx context.Context, r forge.Repository, account, sha string, listed []checkRun) (map[int64]flow, map[int64]int, error) {
	flows, attempts := map[int64]flow{}, map[int64]int{}
	all, err := counted[flow](ctx, f, r, account, "/actions/runs?head_sha="+sha, "workflow_runs", "workflow runs")
	if err != nil {
		return nil, nil, err
	}
	for _, w := range all {
		flows[w.Suite] = w
	}
	for _, w := range all {
		if w.Attempt <= 1 || !slices.ContainsFunc(listed, func(c checkRun) bool { return c.Suite.ID == w.Suite }) {
			continue
		}
		jobs, err := counted[struct {
			ID      int64 `json:"id"`
			Attempt int   `json:"run_attempt"`
		}](ctx, f, r, account, fmt.Sprintf("/actions/runs/%d/jobs?filter=all", w.ID), "jobs", "jobs")
		if err != nil {
			return nil, nil, err
		}
		for _, j := range jobs {
			attempts[j.ID] = j.Attempt
		}
	}
	return flows, attempts, nil
}

// statuses are the states of the commit's statuses, the latest of each context.
func (f *Forge) statuses(ctx context.Context, r forge.Repository, account, sha string) ([]checkWord, error) {
	type one struct {
		id    int64
		state string
		// said is from the first status of the context to its latest.
		said forge.Span
	}
	latest := map[string]one{}
	for number := 1; ; number++ {
		var page []struct {
			ID      int64  `json:"id"`
			Context string `json:"context"`
			State   string `json:"state"`
			Created string `json:"created_at"`
		}
		path := fmt.Sprintf("/commits/%s/statuses?per_page=%d&page=%d", sha, pageSize, number)
		if err := f.get(ctx, r, account, path, &page); err != nil {
			return nil, err
		}
		for _, s := range page {
			before, ok := latest[s.Context]
			if !ok || s.ID > before.id {
				before.id, before.state = s.ID, s.State
			}
			at, _ := time.Parse(time.RFC3339, s.Created)
			before.said.Add(at, at)
			latest[s.Context] = before
		}
		if len(page) < pageSize {
			break
		}
		// A full last page does not say that it was the last.
		if number == maxPages {
			return nil, short(tooMany)
		}
	}
	states := make([]checkWord, 0, len(latest))
	for name, s := range latest {
		word := checkWord{name: name, word: s.state}
		if s.state != "pending" {
			word.took = s.said
		}
		states = append(states, word)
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
	return f.merge(ctx, r, account, number, commit, nil, true)
}

// Merge merges a pull request as the commit and as no other.
//
// GitHub's API lets an account that may bypass a branch's rules merge past them without being
// asked to. So the pull request is read first, and it is merged only when GitHub says that nothing
// stands against it.
func (f *Forge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string, required []string) error {
	return f.merge(ctx, r, account, number, commit, required, false)
}

// merge is Merge and, with unchecked, MergeUnchecked.
func (f *Forge) merge(ctx context.Context, r forge.Repository, account string, number int, commit string, required []string, unchecked bool) error {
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
		return fmt.Errorf("%w: it conflicts with its base", forge.ErrConflict)
	case "blocked":
		return notMerged("a rule of the base branch still asks for something, such as a review")
	case "behind":
		// Nothing was sent: the branch is brought up to date and tried again.
		return failed(executors.Network, "not merged: the branch is behind its base")
	default:
		// Nothing was sent, and GitHub may know a moment later.
		return failed(executors.Network, "not merged: GitHub has not yet worked out whether it can be")
	}
	// "unstable" is said of a failed check and of a pending one alike, and one may have failed since
	// the caller looked.
	var seen forge.State
	err = f.checks(ctx, r, account, commit, required, &seen)
	switch {
	case err != nil:
		return err
	case seen.Failed > 0:
		return notMerged("a check failed")
	case seen.Pending > 0:
		return failed(executors.Network, "not merged: a check has not ended")
	case len(seen.Missing) > 0:
		return notMerged("the check `" + seen.Missing[0] + "` did not pass on this commit")
	case seen.Passed == 0 && !unchecked:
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
		// Nor does it always know of a conflict before it is asked, when another one was merged just then.
		if res.status == http.StatusMethodNotAllowed {
			now, err := f.pullRequest(ctx, r, account, number)
			if err == nil && now.MergeableState == "dirty" {
				return fmt.Errorf("%w: it conflicts with its base", forge.ErrConflict)
			}
			if err == nil && (now.MergeableState == "unknown" || now.MergeableState == "") {
				return failed(executors.Network, "not merged: "+res.message)
			}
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

// Close closes an open pull request whose last commit is commit, without a merge.
func (f *Forge) Close(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	if !fullHash.MatchString(commit) {
		return failed(executors.Configuration, "the commit of the pull request to close is not a full hash")
	}
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return err
	}
	defer done()
	p, err := f.pullRequest(ctx, r, account, number)
	switch {
	case err != nil:
		return err
	case p.Merged:
		return notMerged("the pull request is merged already")
	case p.State == "closed":
		return nil
	case p.Head.SHA != commit:
		return notMerged("the branch holds another commit, " + p.Head.SHA)
	}
	res, err := f.ask(ctx, r, account, http.MethodPatch, "/pulls/"+strconv.Itoa(number), map[string]string{"state": "closed"})
	if err != nil {
		return err
	}
	if res.status >= 300 {
		return refused(r, account, http.MethodPatch, res)
	}
	var now struct {
		State string `json:"state"`
	}
	if res.status != http.StatusOK || json.Unmarshal(res.content, &now) != nil || now.State != "closed" {
		return failed(executors.Unknown, "GitHub did not say that the pull request is closed", forge.ErrUnknown)
	}
	return nil
}

// Touching returns the open pull requests from the branch of this repository and into it, from
// whatever repository.
func (f *Forge) Touching(ctx context.Context, r forge.Repository, account, branch string) ([]forge.PullRequest, error) {
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return nil, err
	}
	defer done()
	var all []forge.PullRequest
	seen := map[int]bool{}
	for _, side := range []url.Values{{"head": {r.Owner + ":" + branch}}, {"base": {branch}}} {
		side.Set("state", "open")
		side.Set("per_page", strconv.Itoa(pageSize))
		for page := 1; ; page++ {
			side.Set("page", strconv.Itoa(page))
			var found []pull
			if err := f.get(ctx, r, account, "/pulls?"+side.Encode(), &found); err != nil {
				return nil, err
			}
			for _, p := range found {
				// GitHub passes over a filter it cannot read and lists everything.
				from := p.Head.Ref == branch && strings.EqualFold(p.Head.Repo.FullName, r.Owner+"/"+r.Name)
				if !from && p.Base.Ref != branch || seen[p.Number] {
					continue
				}
				pr, err := p.checked()
				if err != nil {
					return nil, failed(executors.Validation, "GitHub named a pull request: "+err.Error())
				}
				seen[p.Number], all = true, append(all, pr)
			}
			if len(found) < pageSize {
				break
			}
			if page == maxPages {
				return nil, failed(executors.Validation, "the pull requests of the branch cannot all be read: there are too many")
			}
		}
	}
	return all, nil
}
