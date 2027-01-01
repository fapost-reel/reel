package nodes

import (
	"context"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

const (
	// foundByCount says that Reel's own count of a resolved conflict found it, and no stage.
	foundByCount = "count"
	editLost     = "conflict.edit_lost"
	// ForeignStop begins the reason of a resolving run that stands because of somebody else's commit.
	ForeignStop = "somebody else's commit"
)

// countLosses has each edit of a side that the change of a resolving run does not hold stand in the
// ledger as a P1, after every writing of it. One that is sure is open: no reader's word closes it.
// One in doubt is as a repaired one, on which the next reader has to give a verdict.
func (c *change) countLosses(r *Run, n *Node) error {
	conflict, err := c.conflictGiven(*r)
	if err != nil || conflict == nil {
		return err
	}
	a, err := c.Artifact(n.Output)
	if err != nil {
		return err
	}
	now, err := c.changeOf(a)
	if err != nil {
		return err
	}
	steps, err := c.history(r)
	if err != nil {
		return err
	}
	_, moved, err := c.unread(steps.of(r.ID), a, false)
	if err != nil {
		return err
	}
	for _, loss := range artifacts.NamedLosses(now.Summary) {
		if err := c.keepLoss(r, n, FindingOpen, "the writer of the resolution names an edit that is lost: ", loss); err != nil {
			return err
		}
	}
	// Of the very change that was read last the reader has said what there is to say of the rest.
	if !moved {
		return nil
	}
	for _, loss := range artifacts.Losses(*conflict, now) {
		status, says := FindingFixed, "an edit may be lost in the resolution of the conflict: "
		if loss.Sure {
			status, says = FindingOpen, "the resolution of the conflict loses an edit: "
		}
		if err := c.keepLoss(r, n, status, says, loss); err != nil {
			return err
		}
	}
	return nil
}

// keepLoss writes one loss into the ledger: says tells its kind, of which a file has one at a time.
func (c *change) keepLoss(r *Run, n *Node, status FindingStatus, says string, loss artifacts.Loss) error {
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	found := Finding{Severity: "P1", Status: status, Where: loss.Path, FoundBy: foundByCount, Summary: says + loss.What}
	for _, f := range list {
		switch {
		case f.FoundBy != foundByCount || f.Where != found.Where:
		// A person said so of these very words, and of this resolution.
		case f.Status == FindingDismissed && f.Run == r.ID && f.Summary == found.Summary:
			return nil
		case f.Blocks() && strings.HasPrefix(f.Summary, says):
			found.ID, found.Round = f.ID, f.Round
		}
	}
	if _, err := c.keep(nodeScope(r, n), journal.Reel, found); err != nil {
		return err
	}
	return c.event(nodeScope(r, n), editLost, cutTo(loss.Path+": "+found.Summary, 4*ignoredLimit))
}

// conflictGiven is what the conflict of a resolving run holds, nil for any other run.
func (c *change) conflictGiven(r Run) (*artifacts.ConflictContent, error) {
	id, err := c.conflictOf(r)
	if err != nil || id == "" {
		return nil, err
	}
	a, err := c.Artifact(id)
	if err != nil {
		return nil, err
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return nil, err
	}
	out, err := artifacts.ParseConflict(content)
	return &out, err
}

// lostByKnowledge names the edits that the knowledge stage of a resolving run took out of the change
// it was given: nobody reads what it writes.
func (e *Engine) lostByKnowledge(ctx context.Context, run Run, verified, written artifacts.ChangeContent) (out []string, err error) {
	var conflict *artifacts.ConflictContent
	err = e.Store.Read(ctx, func(tx Tx) error {
		conflict, err = (&change{Tx: tx, ctx: ctx, content: e.Content}).conflictGiven(run)
		return err
	})
	if err != nil || conflict == nil {
		return nil, err
	}
	for _, line := range artifacts.TakenOut(*conflict, verified, written) {
		out = append(out, line+": this line of the resolved conflict was read and holds somebody's edit, and nobody reads what this stage writes: put it back word for word, and write beside it")
	}
	return out, nil
}
