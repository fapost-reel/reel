package acts_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// drafts stands for the leader: it records what it was asked and fails with what it is given.
type drafts struct {
	mu       sync.Mutex
	engine   *nodes.Engine
	drafted  int
	sent     int
	standing nodes.SpecStanding
	fails    error
	unknown  error
	held     chan struct{}
}

func (d *drafts) DraftSpec(_ context.Context, _, spec string, edits []nodes.SpecEdit) (nodes.SpecDraft, error) {
	d.mu.Lock()
	d.drafted++
	held := d.held
	d.mu.Unlock()
	if held != nil {
		held <- struct{}{}
		<-held
	}
	return nodes.SpecDraft{ID: spec, Commit: "abc", Files: []nodes.DraftFile{
		{Path: ".ai/specs/" + spec + "/spec.md", Before: "# a\n", After: "# a\n" + edits[0].New}}}, nil
}

func (d *drafts) SpecStanding(context.Context, string, nodes.SpecDraft) (nodes.SpecStanding, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.standing, d.unknown
}

func (d *drafts) SendSpec(ctx context.Context, project string, draft nodes.SpecDraft) (nodes.FileChange, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fails != nil {
		return nodes.FileChange{}, d.fails
	}
	d.sent++
	c := nodes.FileChange{ID: fmt.Sprint("set", d.sent), Project: project, Kind: nodes.SpecEdits, Level: reach.Merge, State: nodes.ChangeSending,
		Files: []nodes.WrittenFile{{Path: draft.Files[0].Path}}}
	return c, d.engine.RecordFileChange(ctx, c, nodes.Anew{Since: time.Now()})
}

func specFixture(t *testing.T) (*fixture, *drafts) {
	t.Helper()
	f := newFixture(t)
	d := &drafts{engine: f.engine}
	f.acts.Specs = d
	return f, d
}

func (f *fixture) proposeSpec(spec, text string) (nodes.Proposal, error) {
	return f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeSpec, Spec: spec, Reason: "agreed",
		Edits: []nodes.SpecEdit{{File: "spec.md", Old: "# a", New: text}}})
}

func (f *fixture) specChanges() (out []nodes.FileChange) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(f.project, nodes.SpecEdits)
		return err
	}))
	return out
}

// A draft is written as a proposal and nothing else: nothing is sent until the person presses.
func TestAProposedSpecEditSendsNothing(t *testing.T) {
	f, d := specFixture(t)
	p, err := f.proposeSpec("reel", "more")
	f.must(err)
	if got := f.proposal(p.ID); got.State != nodes.ProposalOpen || got.Body.Spec == nil || got.Body.Spec.Files[0].After != "# a\nmore" || got.Seen == "" {
		t.Errorf("%+v", got)
	}
	if d.drafted != 1 || d.sent != 0 || len(f.specChanges()) != 0 {
		t.Errorf("drafted %d, sent %d, %d records", d.drafted, d.sent, len(f.specChanges()))
	}
}

// A key an agent wrote is neither kept nor repeated.
func TestASecretInASpecEditIsRefused(t *testing.T) {
	f, d := specFixture(t)
	const key = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	p, err := f.proposeSpec("reel", "use "+key)
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), key) {
		t.Errorf("%v", err)
	}
	if p.ID != 0 || d.drafted != 0 {
		t.Errorf("%+v, drafted %d", p, d.drafted)
	}
}

// The forge is asked for a draft before the lock of the actions is taken.
func TestADraftHoldsOffNoPress(t *testing.T) {
	f, d := specFixture(t)
	d.held = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := f.proposeSpec("reel", "more")
		done <- err
	}()
	select {
	case <-d.held:
	case err := <-done:
		t.Fatalf("no draft was asked for: %v", err)
	}
	locked := make(chan struct{})
	go func() {
		f.acts.Acting()()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Error("the lock of the actions is held while the draft is computed")
	}
	d.held <- struct{}{}
	f.must(<-done)
}

func TestAPressSendsTheDraftOnce(t *testing.T) {
	f, d := specFixture(t)
	p, err := f.proposeSpec("reel", "more")
	f.must(err)
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{}) }()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), nodes.ErrRefused) {
		t.Errorf("%v, %v", first, second)
	}
	if got := f.proposal(p.ID); got.State != nodes.ProposalTaken || got.Outcome != "as proposed" || d.sent != 1 || len(f.specChanges()) != 1 {
		t.Errorf("%+v, sent %d", got, d.sent)
	}
}

// A passed state is settled by Reel with its sentence; any other refusal leaves the draft open.
func TestAPressOnAMovedSpecSpendsTheDraft(t *testing.T) {
	for name, c := range map[string]struct {
		fails error
		state nodes.ProposalState
		says  string
	}{
		"moved":                              {&nodes.SpecMovedError{Files: []string{".ai/specs/reel/roadmap.md"}}, nodes.ProposalRefused, "(roadmap.md). Nothing was sent"},
		"already":                            {&nodes.SpecMovedError{Already: true}, nodes.ProposalRefused, "on the default branch already"},
		"sent":                               {&nodes.SpecSentError{Spec: "reel"}, nodes.ProposalRefused, "sent already"},
		"another specification merged since": {fmt.Errorf("%w: another edit was merged", nodes.ErrFileChanged), nodes.ProposalOpen, ""},
		"under way":                          {fmt.Errorf("%w: under way", nodes.ErrRefused), nodes.ProposalOpen, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, d := specFixture(t)
			p, err := f.proposeSpec("reel", "more")
			f.must(err)
			d.fails = c.fails
			err = f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{})
			got := f.proposal(p.ID)
			if !errors.Is(err, nodes.ErrRefused) && !errors.Is(err, nodes.ErrFileChanged) || got.State != c.state || !strings.Contains(got.Outcome, c.says) {
				t.Errorf("%v: %s %q", err, got.State, got.Outcome)
			}
			if c.state == nodes.ProposalRefused && got.SettledBy != "reel" {
				t.Errorf("settled by %s", got.SettledBy)
			}
		})
	}
}

func TestAMovedDraftIsNotDismissedAsThePersons(t *testing.T) {
	for name, c := range map[string]struct {
		standing nodes.SpecStanding
		unknown  error
		state    nodes.ProposalState
	}{
		"moved":        {nodes.SpecStanding{Moved: []string{".ai/specs/reel/spec.md"}}, nil, nodes.ProposalRefused},
		"there":        {nodes.SpecStanding{Already: true}, nil, nodes.ProposalRefused},
		"standing":     {nodes.SpecStanding{}, nil, nodes.ProposalDeclined},
		"not read":     {nodes.SpecStanding{}, errors.New("the forge is down"), nodes.ProposalDeclined},
		"not compared": {nodes.SpecStanding{Stale: "the default branch was not fetched"}, nil, nodes.ProposalDeclined},
	} {
		t.Run(name, func(t *testing.T) {
			f, d := specFixture(t)
			p, err := f.proposeSpec("reel", "more")
			f.must(err)
			d.standing, d.unknown = c.standing, c.unknown
			f.must(f.acts.Decline(f.ctx, f.project, p.ID))
			if got := f.proposal(p.ID); got.State != c.state {
				t.Errorf("%s %q", got.State, got.Outcome)
			}
		})
	}
}

// Only a person asks how their draft stands, and only of an open one.
func TestTheStandingOfADraft(t *testing.T) {
	f, d := specFixture(t)
	p, err := f.proposeSpec("reel", "more")
	f.must(err)
	d.standing = nodes.SpecStanding{Moved: []string{"x"}}
	if got, err := f.acts.SpecStanding(f.ctx, f.project, p.ID); err != nil || !slices.Equal(got.Moved, []string{"x"}) {
		t.Errorf("%+v %v", got, err)
	}
	if got := f.proposal(p.ID); got.State != nodes.ProposalOpen {
		t.Errorf("%+v", got)
	}
	if _, err := f.acts.SpecStanding(f.agent, f.project, p.ID); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("an agent: %v", err)
	}
}
