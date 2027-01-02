package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A project is disconnected, never deleted: its records and its folder stay as they are, and the store
// finds it no more, so that nothing is led, watched or shown of it. The same folder added again is the
// same project, with its tasks and runs. Its autopilot is off then, and no board is allowed: its team may have
// described another one meanwhile that reads the same as the one a person said yes to.

const (
	projectDisconnected = "project.disconnected"
	projectConnected    = "project.connected"
)

// DisconnectProject is a person's word that Reel leaves a project alone. It is refused while anything
// of it goes on or waits: nobody would see how that ended, and a merge would begin by itself once the project is back. A pull
// request that waits for somebody else's merge is watched no more.
func (e *Engine) DisconnectProject(ctx context.Context, project string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		if err := e.idle(c, p.ID); err != nil {
			return err
		}
		// Told first: once it is disconnected nothing is written of it.
		if err := c.event(journal.Scope{Project: p.ID}, projectDisconnected, p.Path); err != nil {
			return err
		}
		p.Disconnected, p.Autopilot, p.Trust = true, Off, TrustWaits
		return c.UpdateProject(p)
	})
}

// idle refuses while a run of the project is not finished or anything else of it is under way.
func (e *Engine) idle(tx Tx, project string) error {
	var open []string
	for _, status := range []RunStatus{RunReady, RunRunning, RunWaiting} {
		runs, err := tx.Runs(RunFilter{Project: project, Status: status})
		if err != nil {
			return err
		}
		for _, r := range runs {
			open = append(open, r.Task)
		}
	}
	if len(open) > 0 {
		slices.Sort(open)
		return fmt.Errorf("%w: %s", ErrRefused, unfinished(open))
	}
	work, err := e.InTheWay(tx)
	if err != nil {
		return err
	}
	if at := slices.IndexFunc(work, func(w Work) bool { return w.Project == project }); at >= 0 {
		return fmt.Errorf("%w: %s", ErrRefused, underWay[work[at].Kind])
	}
	if err := unmerged(tx, project); err != nil {
		return err
	}
	scripts, err := openScripts(tx, project)
	if err != nil {
		return err
	}
	if len(scripts) > 0 {
		return fmt.Errorf("%w: %s", ErrRefused, underWay[WorkScript])
	}
	for _, kind := range ChangeKinds() {
		sent, err := tx.FileChanges(project, kind)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(sent, func(c FileChange) bool { return c.State.UnderWay() }) {
			return fmt.Errorf("%w: %s", ErrRefused, underWay[WorkSend])
		}
	}
	return nil
}

// unmerged refuses while Reel is to merge a pull request of the project, or asks whether to.
func unmerged(tx Tx, project string) error {
	runs, err := tx.Runs(RunFilter{Project: project, Status: RunCompleted})
	if err != nil {
		return err
	}
	for _, r := range runs {
		pull, err := PullOf(tx, r.ID)
		if err != nil {
			return err
		}
		if pull.Waits() || r.Reach == reach.Merge && pull.Sent && !pull.Ended && !pull.Unwatched {
			return fmt.Errorf("%w: the pull request of %s waits to be merged: let it be merged or leave it open first", ErrRefused, r.Task)
		}
	}
	return nil
}

// namedTasks is how many tasks a refusal names; the rest are counted.
const namedTasks = 3

func unfinished(tasks []string) string {
	if len(tasks) == 1 {
		return "the run of " + tasks[0] + " is not finished: cancel it or let it end first"
	}
	said := strings.Join(tasks[:min(len(tasks), namedTasks)], ", ")
	if more := len(tasks) - namedTasks; more > 0 {
		said += fmt.Sprintf(" and %d more", more)
	}
	return "the runs of " + said + " are not finished: cancel them or let them end first"
}

var underWay = map[WorkKind]string{
	WorkRun:     "a run is under way: cancel it or let it end first",
	WorkScript:  "a script of the project is due or runs: let it end first",
	WorkDialog:  "a conversation is open: end it first",
	WorkIssue:   "an issue is being read: let that end first",
	WorkMerge:   "a pull request is being merged: let that end first",
	WorkUpdate:  "a branch is being brought up to date: let that end first",
	WorkSend:    "a change of the project's files is on its way: let it be merged or end first",
	WorkConnect: "its folder is being connected: let that end first",
	WorkBoard:   "its team's board is being read: let that end first",
	WorkMessage: "a message to its team is being sent: let that end first",
	WorkPlace:   "a project is being created in the tracker: let it end first",
	WorkLeave:   "a document is being left out of what a run sends: let that end first",
}

// connectedRuns are the runs without those of a disconnected project, whose files Reel leaves alone.
func connectedRuns(tx Tx, f RunFilter) ([]Run, error) {
	projects, err := tx.Projects()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, p := range projects {
		known[p.ID] = true
	}
	runs, err := tx.Runs(f)
	return slices.DeleteFunc(runs, func(r Run) bool { return !known[r.Project] }), err
}

// connect brings a disconnected project of the folder back, false when there is none. An account chosen
// while the folder was being connected is the later word, and "" leaves the one it had.
func (c *change) connect(path, account string, answer Trust) (Project, bool, error) {
	gone, err := c.Disconnected()
	if err != nil {
		return Project{}, false, err
	}
	at := slices.IndexFunc(gone, func(p Project) bool { return SameFolder(p.Path, path) })
	if at < 0 {
		return Project{}, false, nil
	}
	p := gone[at]
	p.Disconnected, p.Trust = false, answer
	if account != "" {
		p.Account = account
	}
	allowed := p.BoardDigest != ""
	p.BoardDigest, p.BoardSince, p.BoardLeads = "", 0, ""
	if err := c.UpdateProject(p); err != nil {
		return p, false, err
	}
	scope := journal.Scope{Project: p.ID}
	if err := c.event(scope, projectConnected, p.Path); err != nil || !allowed {
		return p, true, err
	}
	return p, true, c.event(scope, BoardOff, "")
}
