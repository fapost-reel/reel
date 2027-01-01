package nodes

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// A run that waits at a red check which the change may have nothing to do with is continued by a
// person on a newer commit of the default branch: another run takes its place, in a tree of Reel's
// own, with the same change, which no agent writes again. What the run had said yes to, had read and
// had written goes with it.

// freshDecision is a person's word to continue a run on a newer commit. It is a decision of the run
// that was replaced, and alone says that the next one continues its work: a run replaced for another
// class does not.
const freshDecision = "fresh_base"

// ContinuedOnFresh reports whether a person had the run continued on a newer commit.
func ContinuedOnFresh(tx Tx, run string) (bool, error) {
	said, err := tx.Decisions(run)
	return slices.ContainsFunc(said, func(d Decision) bool { return d.Kind == freshDecision }), err
}

// Continues reports whether the run after previous goes on with its work: on a newer commit, or to
// resolve the conflict of its pull request.
func Continues(tx Tx, previous string) (bool, error) {
	said, err := tx.Decisions(previous)
	return slices.ContainsFunc(said, func(d Decision) bool { return d.Kind == freshDecision || d.Kind == conflictDecision }), err
}

// continued are r and the runs whose work it continues, the oldest first.
func continued(tx Tx, r Run) ([]Run, error) { return followed(tx, r, Continues) }

// followed are r and the runs before it for as long as on says yes to each, the oldest first.
func followed(tx Tx, r Run, on func(Tx, string) (bool, error)) ([]Run, error) {
	runs := []Run{r}
	for runs[0].Previous != "" {
		is, err := on(tx, runs[0].Previous)
		if err != nil || !is {
			return runs, err
		}
		previous, err := tx.Run(runs[0].Previous)
		if err != nil {
			return nil, err
		}
		runs = slices.Insert(runs, 0, previous)
	}
	return runs, nil
}

// ownRuns are the ids of the runs of continued: what they read and wrote, r did.
func ownRuns(tx Tx, r Run) (map[string]bool, error) {
	runs, err := continued(tx, r)
	own := map[string]bool{}
	for _, run := range runs {
		own[run.ID] = true
	}
	return own, err
}

// sameChange reports whether two changes are one: the same tree, or the same patch on another base.
func sameChange(a, b artifacts.ChangeContent) bool {
	return a.Tree == b.Tree || a.Base != b.Base && a.Patch != "" && a.Patch == b.Patch
}

// asRead is the change read last as its reader had it, on the base of the run that reader read in: a
// run continued since has another. Zero where nobody read one.
func (c *change) asRead(steps history) (read artifacts.ChangeContent, err error) {
	reads, err := c.reads(steps)
	if err != nil || len(reads) == 0 {
		return read, err
	}
	var in string
	for _, s := range steps {
		if s.made.Kind == artifacts.Review {
			in = s.Run
		}
	}
	run, err := c.Run(in)
	if err != nil {
		return read, err
	}
	read, err = c.changeOf(reads[len(reads)-1])
	read.Base = run.BaseCommit
	return read, err
}

// Fresh says whether a run at a stop may be continued on a newer commit, and what puts that before
// another repair.
type Fresh string

const (
	// FreshOffered: it may be, and what is known asks for a repair first.
	FreshOffered Fresh = "offered"
	// FreshOld: every red check is red without the change too.
	FreshOld Fresh = "old"
	// FreshAuthor: the author of the change found nothing to repair.
	FreshAuthor Fresh = "author"
)

// FreshAt is what the page offers of a run that waits at a verification with this content, "" where it
// may not be continued. Reel says what was seen, and never whose fault the red is.
func FreshAt(r Run, content []byte) Fresh {
	switch {
	case r.Status != RunWaiting || r.Need != NeedVerification || r.Release || !heldByRed(content):
		return ""
	case len(artifacts.RedChecks(content)) == 0:
		return FreshOld
	case strings.HasPrefix(r.Reason, nothingHere):
		return FreshAuthor
	}
	return FreshOffered
}

// heldByRed reports whether a verification did not pass and has a red check that Reel ran.
func heldByRed(content []byte) bool {
	return artifacts.DidNotPass(artifacts.Verification, content) && len(artifacts.RedChecks(content))+len(artifacts.OldRed(content)) > 0
}

// Stuck is a run as it was seen waiting at a red check, with the change it would take along.
type Stuck struct {
	Run    Run
	Change artifacts.ChangeContent
	seen   seen
	// wrote is the node that gave the change.
	wrote string
	// read is the change as its last reader saw it, zero where nobody read it.
	read artifacts.ChangeContent
}

// MayContinue is the stop of a run that may be continued on a newer commit: it waits at a
// verification that did not pass with a red check that Reel ran, and nothing holds it from being
// replaced. Only a person continues a run.
func (e *Engine) MayContinue(ctx context.Context, run string) (s Stuck, err error) {
	if byAgent(ctx) {
		return s, fmt.Errorf("%w: only a person continues a run on a newer commit, on Reel's page", ErrRefused)
	}
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		r, n, err := e.stuckAt(c, run)
		if err != nil {
			return err
		}
		output, err := c.Artifact(n.Output)
		if err != nil {
			return err
		}
		s.Run, s.seen = r, seen{run: r, node: n, output: output}
		steps, err := c.history(&r)
		if err != nil {
			return err
		}
		at := steps.wrote(r.ID)
		if at < 0 {
			return fmt.Errorf("%w: the run has written no change to take along", ErrRefused)
		}
		// What was written after the change is of the old tree and not of its patch.
		if slices.ContainsFunc(steps[at+1:], func(x step) bool { return x.Run == r.ID && x.made.Kind == artifacts.Knowledge }) {
			return fmt.Errorf("%w: the run wrote knowledge after its change, which would be left behind", ErrRefused)
		}
		s.wrote = steps[at].ID
		if s.Change, err = c.changeOf(steps[at].made); err != nil {
			return err
		}
		s.read, err = c.asRead(steps)
		return err
	})
	return s, err
}

// stuckAt is the run and its verification where they stand as a continuation asks.
func (e *Engine) stuckAt(c *change, run string) (Run, Node, error) {
	r, n, err := c.waiting(run, NeedVerification)
	if err != nil {
		return r, n, err
	}
	refuse := func(why string) (Run, Node, error) { return r, n, fmt.Errorf("%w: %s", ErrRefused, why) }
	if is, err := Resolves(c, r); err != nil || is {
		// The conflict it was given names the commit it stands on.
		return r, n, cmp.Or(err, fmt.Errorf("%w: a run that resolves a conflict is not continued on a newer commit: cancel it and press \"Check again\" on the one before", ErrRefused))
	}
	if r.Release {
		return refuse("a release is not continued on a newer commit: add to its notes")
	}
	if n.Output == "" {
		return refuse("the run waits at no verification")
	}
	a, err := c.Artifact(n.Output)
	if err != nil {
		return r, n, err
	}
	if a.Kind != artifacts.Verification {
		return refuse("the run waits at no verification")
	}
	content, err := c.content.Get(c.ctx, a.Digest)
	if err != nil {
		return r, n, err
	}
	if !heldByRed(content) {
		return refuse("no check that Reel ran is red")
	}
	return r, n, e.classFree(c, r.ID)
}

// ContinueOnFresh replaces the run that was seen by one on the commit base, in the tree at path whose
// files stand as hash with the change in them. The new run has the node that wrote the change, done,
// and goes on to the verification, or first to the reader of repairs where the documents that bind the
// change are others on base than its readers had.
func (e *Engine) ContinueOnFresh(ctx context.Context, s Stuck, base, path, hash string, begun ...Begun) (Run, error) {
	var next Run
	if byAgent(ctx) {
		return next, fmt.Errorf("%w: only a person continues a run on a newer commit, on Reel's page", ErrRefused)
	}
	now := artifacts.ChangeContent{Summary: s.Change.Summary, Base: base, Tree: hash, Patch: s.Change.Patch}
	// Git is asked here, and never inside the transaction.
	anew, err := e.readsAnew(ctx, s, now)
	if err != nil {
		return next, err
	}
	content, err := artifacts.EncodeChange(now)
	if err != nil {
		return next, err
	}
	digest, err := e.Content.Put(ctx, content)
	if err != nil {
		return next, err
	}
	err = e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := e.stuckAt(c, s.Run.ID)
		if err != nil {
			return err
		}
		if err := s.seen.still(r, n); err != nil {
			return err
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		if len(begun) > 0 && begun[0].Level != "" && p.Reach != begun[0].Level {
			return fmt.Errorf("%w: the level of the project changed while the tree was made: try again", ErrRefused)
		}
		wrote, err := c.Node(s.wrote)
		if err != nil {
			return err
		}
		status := r.onward()
		if err := c.decide(Decision{Scope: nodeScope(&r, &n), Kind: freshDecision, Question: "Continue on a newer commit of the default branch?",
			Options: []string{"continue", "wait"}, Choice: "continue", Reason: base}); err != nil {
			return err
		}
		if err := c.moveRun(&r, RunSuperseded, "continued on a newer commit"); err != nil {
			return err
		}
		next = r
		next.ID, next.Status, next.Reason, next.Previous = newID(), status, "", r.ID
		next.BaseCommit, next.Tree, next.OwnTree, next.CreatedAt = base, path, true, c.now
		if err := c.InsertRun(next); err != nil {
			return err
		}
		if err := c.event(runScope(&next), "run.started", string(next.Mode)); err != nil {
			return err
		}
		if len(begun) > 0 && begun[0].Programs != "" {
			if err := c.event(runScope(&next), otherPrograms, begun[0].Programs); err != nil {
				return err
			}
		}
		if err := c.carry(&next, wrote, digest, len(content)); err != nil {
			return err
		}
		if anew {
			err = c.enter(&next, next.Route.ReReview, "")
		} else {
			stage, _ := next.Route.Stage(n.Stage)
			err = c.enter(&next, stage, "")
		}
		if err != nil {
			return err
		}
		last, err := c.lastNode(next.ID)
		if err != nil {
			return err
		}
		_, err = e.holdIfAsked(c, &next, &last)
		return err
	})
	if err != nil {
		return Run{}, err
	}
	return next, nil
}

// carry gives r, done, the node that wrote the change in the run it continues, with the change as it
// lies on r's base. It is made as every node of its stage is, past the same guard, and was given what
// the writer was given but for what a repair is made of.
func (c *change) carry(r *Run, wrote Node, digest string, size int) error {
	stage, at := r.Route.Stage(wrote.Stage)
	if at < 0 {
		return fmt.Errorf("%w: the route has no stage %s", ErrRefused, wrote.Stage)
	}
	var inputs []string
	for _, id := range wrote.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return err
		}
		switch a.Kind {
		case artifacts.Change, artifacts.Verification, artifacts.Findings, artifacts.Refusal:
		default:
			inputs = append(inputs, id)
		}
	}
	_, err := c.stand(r, stage, inputs, wrote, artifacts.Change, digest, size, "carried from "+wrote.ID)
	return err
}

// readsAnew reports whether the change has to be read once more: it was read, its route has a reader
// of repairs, and the documents that bind it are others on the new base than that reader had.
func (e *Engine) readsAnew(ctx context.Context, s Stuck, now artifacts.ChangeContent) (bool, error) {
	if s.read.Base == "" || !s.Run.Route.HasReReview() || e.Reader == nil {
		return false, nil
	}
	p, err := e.project(ctx, s.Run.Project)
	if err != nil {
		return false, err
	}
	same, err := e.boundAlike(ctx, p.Path, s.Run.Task, s.read, now)
	if err != nil {
		return false, fmt.Errorf("%w: the documents that bind the change cannot be compared: %w", ErrRefused, err)
	}
	return !same, nil
}
