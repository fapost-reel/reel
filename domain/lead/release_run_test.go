package lead_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// The page reads of the run what a person decides by: the number, the notes, and whether they may
// be written again. A cancelled run says nothing.
func TestTheRunOfAReleaseIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := led(t, nil)
		defer func() { stop() }()
		read := func() lead.Release {
			p.t.Helper()
			got, err := l.ReadRelease(p.ctx, p.project, nil, nil)
			p.must(err)
			return got
		}
		got := read()
		if got.Run == nil || got.Run.Run.ID != r.ID || got.Run.Stage != "ship" || got.Run.Number != "1.1.0" || got.Run.Report == nil ||
			len(got.Run.Told.Changes) != 2 || !got.Run.Again || got.Held == nil || !got.Held.Until.IsZero() && got.Run.Run.Status != nodes.RunWaiting {
			t.Fatalf("%+v %+v", got.Run, got.Held)
		}
		p.mergedSince(tip)
		next := p.again(l, r)
		p.waitingToSend(next)
		if got = read(); got.Run.Run.ID != next.ID || len(got.Run.Changed) != 0 || len(got.Run.Told.Changes) != 3 {
			t.Errorf("%+v", got.Run)
		}
		p.must(p.engine(p.store).Cancel(p.ctx, next.ID, ""))
		settle()
		if got = read(); got.Run != nil {
			t.Errorf("a cancelled run is shown: %+v", got.Run)
		}
	})
}

// What a project shows of how it releases: only what is there, and nothing where nothing is.
func TestWhatAProjectShowsOfItsReleases(t *testing.T) {
	p := newPreparing(t)
	p.origin.since.Tag.Number, p.origin.since.Tag.Prefix = "1.0.0", "v"
	p.files = releaseBase{"VERSION": "1.0.0\n", "CHANGELOG.md": "## 1.0.0\n", "README.md": "Version 11.0.0\n", "go.lock": "1.0.0",
		"CONTRIBUTING.md": "# Contributing\nA release is tagged with make release.\nBe kind.\n"}
	got, err := p.leading().ReleaseFound(p.ctx, p.project, nil)
	p.must(err)
	if !slices.Equal(got.Number, []string{"VERSION"}) || !slices.Equal(got.Notes, []string{"CHANGELOG.md"}) || got.Prefix != "v" || !got.Tagged ||
		!slices.Equal(got.Hints, []string{"A release is tagged with make release."}) || !slices.Equal(got.Looked, []string{"CONTRIBUTING.md", "README.md", "VERSION"}) {
		t.Errorf("%+v", got)
	}
	p.files = releaseBase{}
	p.origin.since.Tag.Number, p.origin.since.Tag.Name = "", ""
	got, err = p.leading().ReleaseFound(p.ctx, p.project, nil)
	p.must(err)
	if len(got.Number)+len(got.Notes)+len(got.Hints)+len(got.Looked) != 0 || got.Tagged {
		t.Errorf("%+v", got)
	}
}

// At the level Commit the forge is asked nothing, for the look at the project neither.
func TestTheLookAtAProjectAsksNothingAtTheLevelCommit(t *testing.T) {
	p := newPreparing(t)
	p.reach(reach.Commit)
	if _, err := p.leading().ReleaseFound(p.ctx, p.project, nil); !errors.Is(err, nodes.ErrRefused) || p.origin.asked != 0 {
		t.Errorf("%v, asked %d", err, p.origin.asked)
	}
}
