package lead

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/release"
	"github.com/fapost-reel/reel/domain/settings"
)

// Releases tells what the default branch of a project holds since its last release.
//
// An implementation MAY ask the repository of the checkout's origin for its tags and branches, and
// take one tag of it into Reel's own copy. It MUST return every commit of the branch's first-parent
// line that no release described, read at the branch as the forge gave it in this call, take the tags
// of one prefix alone where there are several (the one given, none of them without it), and fail
// where the forge did not answer. It MUST NOT write in the person's folder, create, move or delete a
// tag, or give a branch or tag as it was seen before for the one that is there now: a commit that is
// missed goes out in a release untold, and a tag that is sent is not taken back.
type Releases interface {
	SinceRelease(ctx context.Context, root, account string, prefix *string, known release.Described) (release.Since, error)
	// Brought says how the branch up to tip, which SinceRelease read, shows that what was sent of a
	// release is on it. It is asked of a release that is not known to be merged.
	Brought(ctx context.Context, root, account, tip string, sent release.Described) (release.Evidence, error)
}

// releaseTask is how the id of a release's task begins, as Jig's planning of a release names it.
const releaseTask = "release-notes-"

// Release is what the next release of a project holds: what was merged since the last one, what its
// plan still waits for and what the queue holds beside that.
type Release struct {
	// Since is the branch as it was read, zero where Why says that it was not.
	Since release.Since
	// Why says why the branch was not read.
	Why     string
	Changes []ReleaseChange
	// Plan is nil while no release is planned.
	Plan  *ReleasePlan
	Queue []ReleaseTask
	// Revision is the queue's, which a change of the plan is made against.
	Revision int64
	// Next is the name the task of a plan would have, "" while one is planned.
	Next string
	// QueueErr is why the queue cannot be read; Plan and Queue are then empty.
	QueueErr error
	// Run is the run that prepares the release or has sent it, Held the hold on Reel's own merges.
	Run  *ReleaseRun
	Held *ReleaseHeld
	// Failed is the last run of the planned release, where that one failed.
	Failed *ReleaseFailed
}

// ReleaseChange is one commit of the branch since the last release, with the task it was made for,
// "" where nothing tells one.
type ReleaseChange struct {
	release.Landed
	Task string
}

// ReleaseTask is a task as a release sees it in the queue.
type ReleaseTask struct {
	ID, Title, Priority string
	// Place is where it stands among the queued tasks that are not started, from 1; 0 for one that is
	// started or not queued.
	Place   int
	Queued  bool
	Started bool
	Hold    nodes.Hold
	Run     string
	Mode    nodes.Mode
	// After are the tasks it waits for itself.
	After []string
}

// ReleaseWait is a task the release waits for, with the state of the wait as the queue names it.
type ReleaseWait struct {
	ReleaseTask
	State string
}

// ReleasePlan is the release's own task in the queue.
type ReleasePlan struct {
	Task string
	// Chosen counts all it was made to wait for, Waits are those that are not merged.
	Chosen int
	Waits  []ReleaseWait
	// Others are further release tasks in the queue, which a project should not have.
	Others []string
	// Started says that the release's task is under way in Jig, so that the plan is not changed any more.
	Started bool
	// Run is Reel's own unfinished run of the release, "" for none.
	Run string
	// Left says that the task was taken out of the queue and not given up: a drop finishes it.
	Left bool
}

// ReadRelease reads what the next release of a project holds. known, when set, is an earlier
// reading: its branch and the tasks of its changes stand, and only the queue and the tasks' files are
// read anew. prefix chooses the tags of a project that has several prefixes.
func (l *Leader) ReadRelease(ctx context.Context, project string, known *Release, prefix *string) (Release, error) {
	var out Release
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return out, err
	}
	switch level, _ := reach.Effective(p.Reach, p.Reach); {
	case known != nil:
		out.Since, out.Changes = known.Since, known.Changes
	case level == reach.Commit:
		out.Why = "At the level Commit Reel asks the forge nothing, so it cannot tell what is released. Choose the level Branch or a higher one."
	default:
		forge, cancel := context.WithTimeout(ctx, forgeWithin)
		defer cancel()
		known, err := l.described(ctx, p.ID)
		if err != nil {
			return out, err
		}
		since, err := l.Releases.SinceRelease(forge, p.Path, p.Account, prefix, known)
		switch {
		case err == nil:
			out.Since = since
		// What was under way when the time ran out says less than that.
		case forge.Err() != nil:
			out.Why = "the default branch was not fetched within a minute"
		default:
			out.Why = err.Error()
		}
	}
	if known == nil {
		if err := l.changesOfRelease(ctx, p, &out); err != nil {
			return out, err
		}
	}
	out.QueueErr = l.planOfRelease(ctx, p, &out)
	planned := ""
	if out.Plan != nil {
		planned = out.Plan.Task
	}
	if known == nil && planned != "" {
		landed, err := l.shipped(ctx, p, out.Since.Tip, planned)
		if err != nil {
			return out, err
		}
		if landed {
			out.Plan, out.Queue, planned = nil, nil, ""
			out.QueueErr = l.planOfRelease(ctx, p, &out)
			if out.Plan != nil {
				planned = out.Plan.Task
			}
		}
	}
	var err error
	if out.Run, out.Failed, err = l.releaseRun(ctx, p.ID, planned); err != nil {
		return out, err
	}
	until, held, err := l.HeldMerges(ctx, p.ID)
	if held {
		out.Held = &ReleaseHeld{until}
	}
	return out, err
}

// changesOfRelease gives each commit of the branch its task: by Reel's record of the pull request it
// merged, else by the name of its branch.
func (l *Leader) changesOfRelease(ctx context.Context, p nodes.Project, out *Release) error {
	if len(out.Since.Commits) == 0 {
		return nil
	}
	merged, err := l.mergedRequests(ctx, p.ID)
	if err != nil {
		return err
	}
	// Without the team's rules no branch is taken for a task's.
	var before, after string
	named := false
	if team, err := l.Engine.Source.Team(ctx, p.Path, out.Since.Tip); err != nil {
		l.log().Warn("the branches of a release name no tasks: the team's file cannot be read", "project", p.Path, "error", err)
	} else {
		template := team.BranchTemplate
		if template == "" {
			template = settings.DefaultBranchTemplate
		}
		before, after, named = strings.Cut(template, "{id}")
	}
	for _, c := range out.Since.Commits {
		change := ReleaseChange{Landed: release.Land(c)}
		change.Task = merged[change.Request]
		if id, ok := strings.CutPrefix(change.Branch, before); change.Task == "" && named && ok {
			if id, ok = strings.CutSuffix(id, after); ok && !strings.Contains(id, "/") {
				change.Task = id
			}
		}
		out.Changes = append(out.Changes, change)
	}
	return nil
}

// mergedRequests are the tasks of the pull requests of Reel's runs that were merged, by number.
func (l *Leader) mergedRequests(ctx context.Context, project string) (map[int]string, error) {
	type sent struct{ task, digest string }
	var requests []sent
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		if err != nil {
			return err
		}
		for _, run := range runs {
			events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{PullMerged}, Limit: 1})
			if err != nil {
				return err
			}
			if len(events) == 0 {
				continue
			}
			list, err := tx.Nodes(run.ID)
			if err != nil {
				return err
			}
			for _, n := range list {
				if n.Output == "" {
					continue
				}
				a, err := tx.Artifact(n.Output)
				if err != nil {
					return err
				}
				if a.Kind == artifacts.PullRequest {
					requests = append(requests, sent{run.Task, a.Digest})
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, r := range requests {
		content, err := l.Engine.Content.Get(ctx, r.digest)
		var pull artifacts.PullRequestContent
		if err == nil {
			pull, err = artifacts.ParsePullRequest(content)
		}
		if err != nil {
			l.log().Warn("the pull request of a run cannot be read", "task", r.task, "error", err)
			continue
		}
		if pull.Number > 0 {
			out[pull.Number] = r.task
		}
	}
	return out, nil
}

// planOfRelease reads the release's task and what it waits for, and the queue beside them.
func (l *Leader) planOfRelease(ctx context.Context, p nodes.Project, out *Release) error {
	q, err := l.Engine.Queue(ctx, p.ID)
	if err != nil {
		return err
	}
	out.Revision = q.Revision
	found, err := l.releaseTasks(ctx, p, q)
	if err != nil {
		return err
	}
	planned := map[string]bool{}
	for _, i := range found.queued {
		planned[i.ID] = true
	}
	tasks, place := map[string]ReleaseTask{}, 0
	for _, i := range q.Items {
		task := ReleaseTask{ID: i.ID, Title: i.Title, Priority: i.Priority, Queued: true, Started: i.Started, Hold: i.Hold, Run: i.Run, Mode: i.Mode}
		for _, w := range i.Waits {
			if id, ok := strings.CutPrefix(w.On, "task:"); ok && w.State != nodes.DepFinished {
				task.After = append(task.After, id)
			}
		}
		if !i.Started && !i.Finished {
			place++
			task.Place = place
		}
		tasks[i.ID] = task
	}
	var plan nodes.Queued
	switch {
	case len(found.queued) > 0:
		plan = found.queued[0]
		// A run of Reel makes the queue call the task started: it is said as what it is.
		out.Plan = &ReleasePlan{Task: plan.ID, Started: plan.Started && plan.Run == "", Run: plan.Run}
		for _, other := range found.queued[1:] {
			out.Plan.Others = append(out.Plan.Others, other.ID)
		}
	case found.left != "":
		out.Plan = &ReleasePlan{Task: found.left, Left: true}
	default:
		if out.Next = found.made; out.Next == "" {
			out.Next, err = l.releaseName(ctx, p.ID)
			if err != nil {
				return err
			}
		}
	}
	chosen := map[string]bool{}
	if len(plan.Waits) > 0 {
		titles, err := l.Engine.Tasks.List(p.Path)
		if err != nil {
			return err
		}
		for _, w := range plan.Waits {
			id := strings.TrimPrefix(w.On, "task:")
			chosen[id] = true
			out.Plan.Chosen++
			if w.State == nodes.DepFinished {
				continue
			}
			on := ReleaseWait{ReleaseTask: tasks[id], State: w.State}
			on.ID = id
			if at := slices.IndexFunc(titles, func(t nodes.TaskInfo) bool { return t.ID == id }); on.Title == "" && at >= 0 {
				on.Title = titles[at].Title
			}
			out.Plan.Waits = append(out.Plan.Waits, on)
		}
	}
	for _, i := range q.Items {
		if choosable(i) && !planned[i.ID] && !chosen[i.ID] {
			out.Queue = append(out.Queue, tasks[i.ID])
		}
	}
	return nil
}

// described is what Reel's record says of the last release it merged, zero where it has none. The line
// that says how far notes go may be lost on the way to the branch, as a squash loses it.
func (l *Leader) described(ctx context.Context, project string) (release.Described, error) {
	var digest string
	var last nodes.Run
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		if err != nil {
			return err
		}
		var newest time.Time
		for _, run := range runs {
			if !run.Release {
				continue
			}
			merged, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{PullMerged}, Limit: 1})
			if err != nil {
				return err
			}
			if len(merged) == 0 || merged[0].OccurredAt.Before(newest) {
				continue
			}
			made, err := tx.Nodes(run.ID)
			if err != nil {
				return err
			}
			at, output, err := sentBy(tx, made)
			if err != nil {
				return err
			}
			if at >= 0 {
				newest, digest, last = merged[0].OccurredAt, output.Digest, run
			}
		}
		return nil
	}); err != nil || digest == "" {
		return release.Described{}, err
	}
	return l.recordOf(ctx, last, digest)
}

// recordOf is what the run sent, by the pull request at digest: nothing where that cannot be read.
func (l *Leader) recordOf(ctx context.Context, run nodes.Run, digest string) (release.Described, error) {
	out := release.Described{Through: run.BaseCommit}
	content, err := l.Engine.Content.Get(ctx, digest)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(content)
	}
	if err != nil {
		l.log().Warn("what a release sent cannot be read", "project", run.Project, "error", err)
		return release.Described{}, nil
	}
	out.Request, out.Sent = pull.Number, pull.Commit
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		// What the run reports is what it wrote; an answer stands where no report does.
		if out.Number, err = nodes.NumberAnswered(ctx, tx, l.Engine.Content, run); err != nil {
			return err
		}
		if report, err := nodes.ReleaseReportOf(ctx, tx, l.Engine.Content, run); err == nil && report.Number != "" {
			out.Number = report.Number
		}
		told, err := nodes.ToldRelease(ctx, tx, l.Engine.Content, run)
		if prefix, says := (release.Rules{Tag: told.Rules.Tag}).Prefix(); err == nil && says {
			out.Prefix = &prefix
		}
		return err
	})
	return out, err
}

// shipped records as merged the finished run of the planned release that turns out to be: where
// Reel neither merges nor watches yet, a page's reading looks. The branch says it by what the run
// sent; otherwise the forge says it of the request, asked as the watch asks. Nothing else does, and
// no watch is given up here.
func (l *Leader) shipped(ctx context.Context, p nodes.Project, tip, task string) (bool, error) {
	if tip == "" {
		return false, nil
	}
	runs, err := l.sentReleases(ctx, p.ID, task)
	if err != nil {
		return false, err
	}
	var open []sentRelease
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		for _, s := range runs {
			merged, err := tx.RunEvents(nodes.EventFilter{Run: s.run.ID, Types: []string{nodes.PullMerged}, Limit: 1})
			if err != nil {
				return err
			}
			if len(merged) == 0 {
				open = append(open, s)
			}
		}
		return nil
	}); err != nil || len(open) == 0 {
		return false, err
	}
	forge, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	var held []string
	var number string
	for _, s := range open {
		known, err := l.recordOf(ctx, s.run, s.digest)
		if err != nil {
			return false, err
		}
		how, err := l.Releases.Brought(forge, p.Path, p.Account, tip, known)
		if err != nil {
			l.log().Debug("the branch cannot be asked what it holds", "run", s.run.ID, "error", err)
			continue
		}
		switch how {
		case release.ByCommit:
			return true, l.Engine.Landed(ctx, s.run.ID, time.Time{})
		case release.ByContent:
			held, number = append(held, s.run.ID), known.Number
		}
	}
	// Two runs that sent the same files are not told apart by them, and nor is one of another task
	// with the same number, such as a release that was dropped.
	if len(held) == 1 {
		other, err := l.anotherShows(forge, p, tip, task, number)
		if err != nil {
			return false, err
		}
		if !other {
			return true, l.Engine.Landed(ctx, held[0], time.Time{})
		}
	}
	for _, s := range open {
		content, err := l.Engine.Content.Get(ctx, s.digest)
		var pull artifacts.PullRequestContent
		if err == nil {
			pull, err = artifacts.ParsePullRequest(content)
		}
		if err != nil || pull.Number == 0 || l.Outbox == nil {
			continue
		}
		if end, err := l.Outbox.Ending(forge, p.Path, p.Account, pull); err == nil && !end.Open && end.Merged && end.Holds {
			return true, l.Engine.Landed(ctx, s.run.ID, end.At)
		}
	}
	return false, nil
}

// sentRelease is a completed run of a release with what it sent, by digest.
type sentRelease struct {
	run    nodes.Run
	digest string
}

// sentReleases are the completed release runs of the project that sent something, newest first: of the
// task, or with "" of all.
func (l *Leader) sentReleases(ctx context.Context, project, task string) (out []sentRelease, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: project, Task: task})
		if err != nil {
			return err
		}
		for _, r := range slices.Backward(runs) {
			if !r.Release || r.Status != nodes.RunCompleted {
				continue
			}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			at, output, err := sentBy(tx, made)
			if err != nil {
				return err
			}
			if at >= 0 {
				out = append(out, sentRelease{r, output.Digest})
			}
		}
		return nil
	})
	return out, err
}

// anotherShows reports whether the branch may show a release of the number that is of another task.
// What cannot be asked counts as shown. Nothing is recorded of those runs.
func (l *Leader) anotherShows(ctx context.Context, p nodes.Project, tip, task, number string) (bool, error) {
	runs, err := l.sentReleases(ctx, p.ID, "")
	if err != nil {
		return false, err
	}
	for _, s := range runs {
		if s.run.Task == task {
			continue
		}
		known, err := l.recordOf(ctx, s.run, s.digest)
		if err != nil {
			return false, err
		}
		if known.Number != number {
			continue
		}
		if how, err := l.Releases.Brought(ctx, p.Path, p.Account, tip, known); err != nil || how != release.NoEvidence {
			return true, nil
		}
	}
	return false, nil
}
