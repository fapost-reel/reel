package acts

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// SpecDrafts is what drafts, compares and sends an edit of a specification. A draft is computed only
// from the default branch it names, a file that moved is refused with an error that is
// nodes.ErrFileChanged, and drafting and comparing record and send nothing.
type SpecDrafts interface {
	DraftSpec(ctx context.Context, project, spec string, edits []nodes.SpecEdit) (nodes.SpecDraft, error)
	SpecStanding(ctx context.Context, project string, d nodes.SpecDraft) (nodes.SpecStanding, error)
	SendSpec(ctx context.Context, project string, d nodes.SpecDraft) (nodes.FileChange, error)
}

var errNoSpecs = fmt.Errorf("%w: This Reel sends no edits of a specification.", nodes.ErrRefused)

// draftSpec has the draft of a proposal computed. It asks the forge, so it is called before the lock of
// the actions is taken: an agent's draft holds off no press.
func (a *Acts) draftSpec(ctx context.Context, project string, p *nodes.Proposal, in ProposeInput) error {
	if a.Specs == nil {
		return errNoSpecs
	}
	d, err := a.Specs.DraftSpec(ctx, project, in.Spec, in.Edits)
	if err != nil {
		return err
	}
	var seen strings.Builder
	for _, f := range d.Files {
		fmt.Fprintf(&seen, "%s\x00%d:%s", f.Path, len(f.Before), f.Before)
	}
	p.Body.Spec, p.Seen = &d, artifacts.Digest([]byte(seen.String()))
	return nil
}

// SpecStanding compares the draft of an open proposal with the default branch, for a person to see
// before they press.
func (a *Acts) SpecStanding(ctx context.Context, project string, id int64) (nodes.SpecStanding, error) {
	p, err := a.open(ctx, project, id)
	switch {
	case err != nil:
		return nodes.SpecStanding{}, err
	case p.Kind != nodes.ProposeSpec || p.Body.Spec == nil:
		return nodes.SpecStanding{}, nodes.ErrNotFound
	case a.Specs == nil:
		return nodes.SpecStanding{}, errNoSpecs
	}
	return a.Specs.SpecStanding(ctx, project, *p.Body.Spec)
}

// movedDraft says why an open draft of a specification no longer stands, "" while it does or while
// that cannot be told: then the person's dismissal stays theirs.
func (a *Acts) movedDraft(ctx context.Context, project string, id int64) (string, error) {
	p, err := a.open(ctx, project, id)
	if err != nil || p.Kind != nodes.ProposeSpec || p.Body.Spec == nil || a.Specs == nil {
		return "", err
	}
	st, err := a.Specs.SpecStanding(ctx, project, *p.Body.Spec)
	if err != nil || st.Stale != "" || len(st.Moved) == 0 && !st.Already {
		return "", nil
	}
	return (&nodes.SpecMovedError{Files: st.Moved, Already: st.Already}).Error(), nil
}

// passedDraft reports that a send refused a draft for good.
func passedDraft(err error) bool {
	var moved *nodes.SpecMovedError
	var sent *nodes.SpecSentError
	return errors.As(err, &moved) || errors.As(err, &sent)
}
