package nodes

import (
	"context"
	"fmt"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// The notes of a release that are no longer all that is on the default branch are written again by
// a new run, which takes the place of the old one. So does a run with the rules a person corrected.

// NotesReplaceable refuses to write the notes of r again unless it is the last run of its release
// and waits to be sent, was refused at ship, or ended without a merge. Whoever asks also sees that
// something new is on the branch.
func NotesReplaceable(tx Tx, r Run) error {
	refuse := func(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }
	if !r.Release {
		return refuse("this is not the run of a release")
	}
	runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(runs, func(x Run) bool { return x.ID != r.ID && (x.Previous == r.ID || !x.Status.Finished()) }) {
		return refuse("the notes of this release are written again already: look at the release page")
	}
	switch {
	case r.Status == RunWaiting && r.Need == NeedSend:
		return nil
	case r.Status == RunWaiting && r.Need == NeedAttempts:
		list, err := tx.Nodes(r.ID)
		if err != nil {
			return err
		}
		if len(list) > 0 && list[len(list)-1].Stage == process.Ship {
			return nil
		}
	case r.Status == RunCompleted:
		merged, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{PullMerged}, Limit: 1})
		if err != nil {
			return err
		}
		// What may have been merged would be told twice.
		unknown, err := MergeUnknown(tx, r.ID)
		if err != nil {
			return err
		}
		if len(merged) == 0 && !unknown {
			return nil
		}
	}
	return refuse("notes are written again only while they wait to be sent, after their sending was refused, or when their release was left unmerged")
}

// RulesCorrectable are the questions r waits with, while the rules it was told may still be corrected:
// until a person answers them. Whoever asks also sees that no number was given before.
func RulesCorrectable(tx Tx, r Run) (asked string, err error) {
	if r.Release && r.Status == RunWaiting && r.Need == NeedAnswer {
		list, err := tx.Nodes(r.ID)
		if err != nil {
			return "", err
		}
		// "" would stand for notes that are written again.
		if len(list) > 0 && list[len(list)-1].Output != "" {
			return list[len(list)-1].Output, nil
		}
	}
	return "", fmt.Errorf("%w: the rules of a release are corrected only while its run waits for its number: reload the page to see where it is now", ErrRefused)
}

// MergeUnknown reports whether the last word on the run's request leaves it open that it was merged.
func MergeUnknown(tx Tx, run string) (bool, error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{PullMerged, PullLeft, PullUnwatched}})
	if err != nil || slices.ContainsFunc(events, func(e journal.Event) bool { return e.Type == PullMerged }) {
		return false, err
	}
	return len(events) > 0 && MayBeMerged(events[len(events)-1].Reason), nil
}

// replaceRelease ends the run the one being written takes the place of: its notes are written again, or
// with asked its rules were corrected while it waited with these questions. A run that finished stays as
// it is.
func (c *change) replaceRelease(previous, asked, project, task string) error {
	old, err := c.Run(previous)
	if err != nil {
		return err
	}
	if old.Project != project || old.Task != task {
		return fmt.Errorf("%w: the run %s is not of this release", ErrRefused, previous)
	}
	// Asked again in this transaction: a yes or a number may have landed while the tree was made.
	why := "the notes are written again"
	if asked == "" {
		err = NotesReplaceable(c, old)
	} else {
		why = "the rules of the release were corrected"
		var now string
		if now, err = RulesCorrectable(c, old); err == nil && now != asked {
			err = fmt.Errorf("%w: the run has moved on since", ErrRefused)
		}
	}
	if err != nil {
		return err
	}
	if old.Status.Finished() {
		return nil
	}
	if err := c.notCancelled(old.ID); err != nil {
		return err
	}
	n, err := c.lastNode(old.ID)
	if err != nil {
		return err
	}
	if !n.Status.Finished() {
		if err := c.moveNode(&old, &n, NodeCancelled, why); err != nil {
			return err
		}
	}
	return c.moveRun(&old, RunSuperseded, why)
}

// EarlierNotes are what a new writing is told of the run it replaces: the report of its last change
// and the address of the request the latest run of its chain opened.
func (e *Engine) EarlierNotes(ctx context.Context, run string) (earlier artifacts.EarlierNotes, told artifacts.ReleaseContent, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		list, err := tx.Nodes(r.ID)
		if err != nil || len(list) == 0 {
			return err
		}
		if told, err = e.told(ctx, tx, list[0]); err != nil {
			return err
		}
		if earlier.Report, err = ReleaseReportOf(ctx, tx, e.Content, r); err != nil {
			return err
		}
		runs, err := chain(tx, r)
		if err != nil {
			return err
		}
		for _, x := range runs {
			opened, err := tx.RunEvents(EventFilter{Run: x.ID, Types: []string{PullOpened}})
			if err != nil {
				return err
			}
			if len(opened) > 0 {
				earlier.Request = opened[len(opened)-1].Reason
			}
		}
		return nil
	})
	return earlier, told, err
}

// ReleaseReportOf is the report of the latest change of a release's run.
func ReleaseReportOf(ctx context.Context, tx Tx, content Content, r Run) (artifacts.ReleaseReport, error) {
	var none artifacts.ReleaseReport
	list, err := tx.Nodes(r.ID)
	if err != nil {
		return none, err
	}
	for _, n := range slices.Backward(list) {
		if n.Output == "" {
			continue
		}
		a, err := tx.Artifact(n.Output)
		if err != nil {
			return none, err
		}
		if a.Kind != artifacts.Change {
			continue
		}
		b, err := content.Get(ctx, a.Digest)
		if err != nil {
			return none, err
		}
		change, err := artifacts.ParseChange(b)
		if err != nil {
			return none, err
		}
		return artifacts.ParseReleaseReport(change.Summary)
	}
	return none, fmt.Errorf("%w: the run has written no notes", ErrNotFound)
}

// ToldRelease is what the run of a release was told, as its first node has it.
func ToldRelease(ctx context.Context, tx Tx, content Content, r Run) (artifacts.ReleaseContent, error) {
	list, err := tx.Nodes(r.ID)
	if err != nil || len(list) == 0 {
		return artifacts.ReleaseContent{}, err
	}
	return (&Engine{Content: content}).told(ctx, tx, list[0])
}
