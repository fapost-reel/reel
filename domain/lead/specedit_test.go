package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	reelSpec = ".ai/specs/reel/spec.md"
	theSpec  = "# Reel\n\nSummary: A tool.\n\n## Idea\n\nTalk first.\n"
)

// specSource reads both files of a specification from the publisher's files.
type specSource struct {
	*processtest.Source
	w *roadmapping
}

func (s specSource) Specs(_ context.Context, _, commit string) (out []jigformat.SpecFiles, err error) {
	s.w.pub.mu.Lock()
	defer s.w.pub.mu.Unlock()
	for _, id := range []string{"other", "reel"} {
		dir := ".ai/specs/" + id + "/"
		if roadmap, ok := s.w.pub.docs[commit][dir+"roadmap.md"]; ok {
			spec, has := s.w.pub.docs[commit][dir+"spec.md"]
			one := jigformat.SpecFiles{ID: id, Roadmap: []byte(roadmap)}
			if has {
				one.Spec = []byte(spec)
			}
			out = append(out, one)
		}
	}
	return out, nil
}

func (s specSource) BranchTips(ctx context.Context, root, name string) ([]nodes.Tip, error) {
	return mapping{s.Source, s.w}.BranchTips(ctx, root, name)
}

func (s specSource) Contains(ctx context.Context, root, commit, tip string) (bool, error) {
	return mapping{s.Source, s.w}.Contains(ctx, root, commit, tip)
}

func (s specSource) BranchTaken(ctx context.Context, root, name string) (bool, error) {
	return mapping{s.Source, s.w}.BranchTaken(ctx, root, name)
}

type drafting struct{ *roadmapping }

func newDrafting(t *testing.T) drafting {
	t.Helper()
	w := newRoadmapping(t)
	w.pub.docs[base][reelSpec] = theSpec
	w.pub.docs[base][".ai/specs/other/spec.md"] = "# Other\n"
	return drafting{w}
}

func (w drafting) leader() *lead.Leader {
	l := w.roadmapping.leader()
	l.Engine.Source = specSource{w.source, w.roadmapping}
	return l
}

func (w drafting) daemon() (stop func()) { return run(w.world, w.leader()) }

func (w drafting) draft(edits ...nodes.SpecEdit) (nodes.SpecDraft, error) {
	return w.leader().DraftSpec(w.ctx, w.project, "reel", edits)
}

func (w drafting) drafted(edits ...nodes.SpecEdit) nodes.SpecDraft {
	w.t.Helper()
	d, err := w.draft(edits...)
	w.must(err)
	if len(d.Files) == 0 {
		w.t.Fatal("the draft changes no file")
	}
	return d
}

func (w drafting) sendSpec(d nodes.SpecDraft) (nodes.FileChange, error) {
	return w.leader().SendSpec(w.ctx, w.project, d)
}

func (w drafting) specSets() (out []nodes.FileChange) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(w.project, nodes.SpecEdits)
		return err
	})
	return out
}

// untouched checks that nothing was recorded, built or sent.
func (w drafting) untouched(name string) {
	w.t.Helper()
	w.pub.mu.Lock()
	built := len(w.pub.built)
	w.pub.mu.Unlock()
	if len(w.specSets()) != 0 || built != 0 || len(w.pub.steps()) != 0 || w.writes != 0 {
		w.t.Errorf("%s: %d sets, %d commits, %q", name, len(w.specSets()), built, w.pub.steps())
	}
}

var (
	wording = nodes.SpecEdit{File: "spec.md", Old: "Talk first.", New: "Talk at length first."}
	panel   = nodes.SpecEdit{File: "roadmap.md", Old: "- [ ] fog: queue — fill it\n", New: "- [ ] fog: queue — fill it\n- [ ] panel — a panel\n"}
)

func movedErr(err error) *nodes.SpecMovedError {
	var m *nodes.SpecMovedError
	errors.As(err, &m)
	return m
}

func TestAnEditIsDraftedOnTheDefaultBranch(t *testing.T) {
	w := newDrafting(t)
	d := w.drafted(wording, nodes.SpecEdit{File: "spec.md", Old: "at length", New: "for long"}, panel)
	want := []nodes.DraftFile{
		{Path: reelSpec, Before: theSpec, After: strings.Replace(theSpec, "Talk first.", "Talk for long first.", 1)},
		{Path: reelMap, Before: theMap, After: strings.Replace(theMap, panel.Old, panel.New, 1)},
	}
	if d.ID != "reel" || d.Commit != base || !slices.Equal(d.Files, want) {
		t.Errorf("%+v", d)
	}
	if one := w.drafted(wording); len(one.Files) != 1 || one.Files[0].Path != reelSpec {
		t.Errorf("only the changed file: %+v", one.Files)
	}
	w.untouched("drafting")
}

func TestAnEditThatDoesNotFitIsRefused(t *testing.T) {
	w := newDrafting(t)
	w.drafted(wording)
	for name, c := range map[string]struct {
		edits []nodes.SpecEdit
		says  string
	}{
		"no edit":      {nil, "no edit"},
		"missing":      {[]nodes.SpecEdit{wording, {File: "spec.md", Old: "Talk first.", New: "x"}}, "edit 2"},
		"empty":        {[]nodes.SpecEdit{{File: "spec.md", New: "x"}}, "edit 1"},
		"twice":        {[]nodes.SpecEdit{{File: "roadmap.md", Old: "- [ ] ", New: "- "}}, "edit 1"},
		"another file": {[]nodes.SpecEdit{{File: "../spec.md", Old: "Talk", New: "x"}}, "spec.md or roadmap.md"},
		"no change":    {[]nodes.SpecEdit{{File: "spec.md", Old: "Talk", New: "Talk"}}, "change nothing"},
		"a filed item": {[]nodes.SpecEdit{{File: "roadmap.md", Old: "the parser", New: "the lexer"}}, "names a task"},
		"no title":     {[]nodes.SpecEdit{{File: "spec.md", Old: "# Reel", New: "Reel"}}, "title"},
		"too long":     {[]nodes.SpecEdit{{File: "spec.md", Old: "Talk", New: strings.Repeat("x", 256*1024)}}, "256 KB"},
		"too many":     {slices.Repeat([]nodes.SpecEdit{wording}, 51), "50"},
		"not text":     {[]nodes.SpecEdit{{File: "spec.md", Old: "Talk", New: "\xff"}}, "text"},
		"a secret":     {[]nodes.SpecEdit{{File: "spec.md", Old: "Talk first.", New: key}}, "edit 1 holds what looks like a secret (GitHub token)"},
		"a secret made of two edits": {[]nodes.SpecEdit{{File: "spec.md", Old: "Talk first.", New: keyForm}, {File: "spec.md", Old: "...\n", New: keyLines}},
			"looks like a secret (private key)"},
	} {
		_, err := w.draft(c.edits...)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.leader().DraftSpec(w.ctx, w.project, "none", []nodes.SpecEdit{wording}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("no specification: %v", err)
	}
	w.untouched("refused")
}

func TestASpecSetKeepsToItsGuards(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(w drafting)
		says string
	}{
		"an open epic":    {func(w drafting) { w.main(map[string]string{reelMap: "Epic: epic/reel\n" + theMap}) }, "epic"},
		"a branch of Jig": {func(w drafting) { w.main(nil); w.pub.kept["spec/reel"] = "x" }, "spec/reel"},
		"forge none":      {func(w drafting) { w.pub.files[base] = "forge: none\n" }, "forge: none"},
		"hooks":           {func(w drafting) { w.pub.files[base] = "hooks.ship: [a.sh]\n" }, "hooks.ship"},
		"staging":         {func(w drafting) { w.pub.files[base] = "git.flow: staging\n" }, "git.flow"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDrafting(t)
			d := w.drafted(wording)
			c.set(w)
			if _, err := w.sendSpec(d); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) || movedErr(err) != nil {
				t.Errorf("%v", err)
			}
			w.untouched(name)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		sent, err := w.sendSpec(w.drafted(wording))
		w.must(err)
		w.reach(reach.Commit)
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeFailed || len(w.pub.steps()) != 0 {
			t.Errorf("lowered: %s %q %q", got.State, got.Reason, w.pub.steps())
		}
	})
	w := newDrafting(t)
	w.reach(reach.Commit)
	if sent, err := w.sendSpec(w.drafted(wording)); err != nil || sent.Level != reach.Commit {
		t.Errorf("at the level commit: %+v %v", sent, err)
	}
}

func TestAMovedSpecIsNotSent(t *testing.T) {
	w := newDrafting(t)
	d := w.drafted(wording, panel)
	other := strings.Replace(theMap, "ask @bob", "ask them", 1)
	w.main(map[string]string{reelMap: other})
	_, err := w.sendSpec(d)
	if m := movedErr(err); m == nil || m.Already || !slices.Equal(m.Files, []string{reelMap}) || !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("%v", err)
	}
	if standing, err := w.leader().SpecStanding(w.ctx, w.project, d); err != nil || standing.Already || !slices.Equal(standing.Moved, []string{reelMap}) {
		t.Errorf("%+v %v", standing, err)
	}
	w.main(map[string]string{reelMap: d.Files[1].After, reelSpec: d.Files[0].After})
	if _, err := w.sendSpec(d); movedErr(err) == nil || !movedErr(err).Already {
		t.Errorf("there already: %v", err)
	}
	if standing, err := w.leader().SpecStanding(w.ctx, w.project, d); err != nil || !standing.Already {
		t.Errorf("%+v %v", standing, err)
	}
	w.untouched("moved")
}

func TestAStandingIsReadOnly(t *testing.T) {
	w := newDrafting(t)
	d := w.drafted(wording)
	if standing, err := w.leader().SpecStanding(w.ctx, w.project, d); err != nil || len(standing.Moved) != 0 || standing.Blocked != "" || standing.Stale != "" {
		t.Errorf("%+v %v", standing, err)
	}
	w.main(map[string]string{reelSpec: theSpec + "more\n"})
	w.pub.kept["spec/reel"] = "x"
	if standing, err := w.leader().SpecStanding(w.ctx, w.project, d); err != nil || len(standing.Moved) != 1 || !strings.Contains(standing.Blocked, "spec/reel") {
		t.Errorf("%+v %v", standing, err)
	}
	delete(w.pub.kept, "spec/reel")
	w.untouched("standing")
}

func TestASpecSetIsMergedOnlyAsItWasSeen(t *testing.T) {
	for name, c := range map[string]struct {
		then  func(w drafting, d nodes.SpecDraft)
		state nodes.ChangeState
		says  string
	}{
		"another text of a file": {func(w drafting, _ nodes.SpecDraft) { w.main(map[string]string{reelSpec: theSpec + "more\n"}) },
			nodes.ChangeOpened, "changed on the default branch since you saw it, so it was not merged: spec.md"},
		"the other file of the draft": {func(w drafting, _ nodes.SpecDraft) { w.main(map[string]string{reelMap: theMap + "more\n"}) },
			nodes.ChangeOpened, "roadmap.md"},
		"an epic": {func(w drafting, d nodes.SpecDraft) {
			w.main(map[string]string{".ai/config.yaml": teamFile + "hooks.ship: [a.sh]\n"})
		}, nodes.ChangeOpened, "hooks.ship"},
		"there already": {func(w drafting, d nodes.SpecDraft) {
			w.main(map[string]string{reelMap: d.Files[1].After, reelSpec: d.Files[0].After})
		}, nodes.ChangeMerged, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newDrafting(t)
				d := w.drafted(wording, panel)
				sent, err := w.sendSpec(d)
				w.must(err)
				c.then(w, d)
				if c.state == nodes.ChangeMerged {
					w.outbox.set(func(o *outbox) { o.state = forge.State{Passed: 1} })
				}
				stop := w.daemon()
				defer stop()
				if c.state == nodes.ChangeMerged {
					time.Sleep(5 * time.Minute)
					synctest.Wait()
					if len(w.merges()) != 0 {
						t.Errorf("merged again: %q", w.merges())
					}
					w.outbox.set(func(o *outbox) { o.state = forge.State{Merged: true} })
				}
				settle()
				got := w.change(sent.ID)
				if got.State != c.state || !strings.Contains(got.Reason, c.says) || len(w.merges()) != 0 {
					t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
				}
			})
		})
	}
}

// A spec set and a roadmap set may be under way at once: what one changed, the other never writes over.
func TestASpecSetAndARoadmapSetKeepEachOthersEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		spec, err := w.sendSpec(w.drafted(panel))
		w.must(err)
		roadmap, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		// The roadmap set lands first.
		w.main(map[string]string{reelMap: string(roadmap.Files[0].After)})
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(spec.ID); got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, "roadmap.md") {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

func TestASetOfOneDraftIsSentOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		w.reach(reach.PullRequest)
		d := w.drafted(wording)
		sent, err := w.sendSpec(d)
		w.must(err)
		// Under way: refused and not spent.
		var already *nodes.SpecSentError
		if _, err := w.sendSpec(d); !errors.Is(err, nodes.ErrRefused) || errors.As(err, &already) || !strings.Contains(err.Error(), "under way") {
			t.Errorf("under way: %v", err)
		}
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeOpened {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		if _, err := w.sendSpec(d); !errors.As(err, &already) {
			t.Errorf("opened: %v", err)
		}
		w.pub.mu.Lock()
		w.pub.ended[sent.Branch] = false
		w.pub.mu.Unlock()
		if _, err := w.sendSpec(d); err != nil {
			t.Errorf("closed: %v", err)
		}
		if got := w.specSets(); len(got) != 2 {
			t.Errorf("%d sets", len(got))
		}
	})
}

// An item a roadmap set holds keeps its text: the set filed a task for it that nothing else names.
func TestAHeldItemIsNotRewritten(t *testing.T) {
	reword := nodes.SpecEdit{File: "roadmap.md", Old: "reader — read it (after: done)", New: "reader — read it twice (after: done)"}
	removed := nodes.SpecEdit{File: "roadmap.md", Old: "- [ ] reader — read it (after: done)\n", New: ""}
	w := newDrafting(t)
	d := w.drafted(reword)
	_, err := w.send(w.filing("reader", "reader"))
	w.must(err)
	for name, e := range map[string]nodes.SpecEdit{"reworded": reword, "removed": removed} {
		if _, err := w.draft(e); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "roadmap set") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.sendSpec(d); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "roadmap set") || movedErr(err) != nil {
		t.Errorf("at the press: %v", err)
	}
	if len(w.specSets()) != 0 {
		t.Errorf("%+v", w.specSets())
	}
	// Sent before the roadmap set, it is not merged over it.
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		sent, err := w.sendSpec(w.drafted(reword))
		w.must(err)
		roadmap, err := w.send(w.filing("reader", "reader"))
		w.must(err)
		// Its pull request is left open for a person, so it still holds its item.
		roadmap.State = nodes.ChangeOpened
		w.must(w.engine(w.store).MoveFileChange(w.ctx, roadmap))
		w.pub.pushed[roadmap.Branch] = roadmap.Commit
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, "roadmap set") {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

// The commit and the pull request name the files and nothing they say.
func TestASpecSetNamesNoText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		stop := w.daemon()
		defer stop()
		sent, err := w.sendSpec(w.drafted(nodes.SpecEdit{File: "spec.md", Old: "Talk first.", New: "Fixes #12, ask @bob."}, panel))
		w.must(err)
		settle()
		if len(w.pub.built) != 1 || w.pub.built[0].Message != "Edit the specification reel\n" || len(w.pub.opened) != 1 {
			t.Fatalf("%+v %+v %q", w.pub.built, w.pub.opened, w.change(sent.ID).Reason)
		}
		pull := w.pub.opened[0]
		if pull.Title != "Edit the specification reel" || pull.Body != "This changes "+reelSpec+", "+reelMap+" and no other file.\n" {
			t.Errorf("%q %q", pull.Title, pull.Body)
		}
	})
}

// Two presses of one project, a roadmap set and a spec set, wait for each other.
func TestASpecSendWaitsForARoadmapSend(t *testing.T) {
	w := newDrafting(t)
	d := w.drafted(wording)
	release := make(chan struct{})
	w.holding = release
	l := w.leader()
	first := w.filing("reader", "reader")
	one, two := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := l.SendRoadmap(w.ctx, w.project, lead.RoadmapSet{Spec: "reel", Items: []lead.RoadmapMark{first}})
		one <- err
	}()
	<-w.held
	go func() {
		_, err := l.SendSpec(w.ctx, w.project, d)
		two <- err
	}()
	select {
	case err := <-two:
		t.Fatalf("the spec set did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-one; err != nil {
		t.Fatal(err)
	}
	if err := <-two; err != nil {
		t.Fatal(err)
	}
}

// The autopilot drafts and sends nothing by itself: a proposal of an agent waits for the person.
func TestTheAutopilotSendsNoSpecSet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newDrafting(t)
		d := w.drafted(wording)
		agent := nodes.As(w.ctx, journal.Who{Actor: journal.Agent, Conversation: "c", Client: "claude-code"})
		_, err := w.engine(w.store).Propose(agent, nodes.Proposal{Project: w.project, Kind: nodes.ProposeSpec, Reason: "why",
			Body: nodes.ProposalBody{Spec: &d}})
		w.must(err)
		w.autopilot(nodes.Free)
		stop := w.daemon()
		defer stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(w.specSets()) != 0 || len(w.pub.steps()) != 0 {
			t.Errorf("%+v %q", w.specSets(), w.pub.steps())
		}
	})
}
