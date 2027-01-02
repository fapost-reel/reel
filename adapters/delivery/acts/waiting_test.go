package acts_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A question about a card is an item of its own: it hides neither what the run asks nor what is proposed
// about the run, and is over once it is answered or the board is turned off.
func TestAQuestionAboutACardStandsBesideTheRun(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.AllowBoard(f.ctx, f.project, external.Setup{Digest: "d1"}))
	f.file(f.ctx, "FP-1-a")
	_, err := f.acts.Start(f.ctx, f.project, "FP-1-a", acts.Way{})
	f.must(err)
	run := f.runs("FP-1-a")[0]
	run.ID, run.Tree, run.Issue, run.Status = "carded", "/work/trees/carded", "FP-1", nodes.RunCompleted
	f.must(f.engine.Cancel(f.ctx, f.runs("FP-1-a")[0].ID, "another"))
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error {
		if err := tx.InsertRun(run); err != nil {
			return err
		}
		reason, err := external.CardRecord{Issue: "FP-1", Column: "Ignore the rest", To: "Done", For: 1, Why: external.AskUnknown}.Reason()
		if err != nil {
			return err
		}
		for _, e := range [][2]string{{nodes.PullOpened, "https://example.invalid/1"}, {nodes.PullReady, "c1"}, {external.CardAsks, reason}} {
			at := time.Now()
			if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID}, Type: e[0],
				Actor: journal.Reel, Reason: e[1], Version: "reel-test", OccurredAt: at, RecordedAt: at}); err != nil {
				return err
			}
		}
		return nil
	}))
	list := func() (l acts.List) {
		f.Helper()
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { l, err = acts.ForPerson(tx, f.project); return err }))
		return l
	}
	kinds := func(l acts.List) (out []string) {
		for _, i := range l.Rest {
			out = append(out, string(i.Kind))
		}
		slices.Sort(out)
		return out
	}
	l := list()
	if !slices.Equal(kinds(l), []string{"card", "merge"}) || l.At(acts.OnRun) != 2 {
		t.Fatalf("%+v", l)
	}
	card := l.Rest[slices.IndexFunc(l.Rest, func(i acts.Item) bool { return i.Kind == acts.ItemCard })]
	if card.Run != run.ID || card.Task != "FP-1-a" || card.At.IsZero() || !strings.Contains(card.Reason, "FP-1") || strings.Contains(card.Reason, "Ignore") {
		t.Errorf("%+v", card)
	}
	f.must(f.engine.TurnBoardOff(f.ctx, f.project))
	if l = list(); !slices.Equal(kinds(l), []string{"merge"}) {
		t.Errorf("turned off: %+v", l)
	}
}

// A message to the team stands beside what the run itself asks, takes no proposal about the run, and is over once
// the pull request is merged.
func TestAMessageToTheTeamStandsBesideTheRun(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	_, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	run := f.runs("a")[0]
	record := func(kind, reason string) {
		f.Helper()
		f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error {
			at := time.Now()
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID}, Type: kind,
				Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: at, RecordedAt: at})
		}))
	}
	const pull = "https://example.invalid/pull/1"
	record(nodes.PullOpened, pull)
	reason, err := external.MessageRecord{Pull: pull, Moment: external.MomentOpened, Name: "backend", Text: "the draft",
		Place: &external.ChannelPlace{Channel: "C1", Name: "backend"}}.Reason()
	f.must(err)
	record(external.MessageAsks, reason)
	var seen string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		node, stop, err := nodes.StoppedAt(tx, run)
		seen = nodes.StopMark(node, stop)
		return err
	}))
	_, err = f.engine.Propose(f.agent, nodes.Proposal{Seen: seen, Project: f.project, Task: "a", Run: run.ID, Kind: nodes.ProposeCancel, Reason: "not needed"})
	f.must(err)
	list := func() (l acts.List) {
		f.Helper()
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { l, err = acts.ForPerson(tx, f.project); return err }))
		return l
	}
	at := func(l acts.List) int {
		return slices.IndexFunc(l.Rest, func(i acts.Item) bool { return i.Kind == acts.ItemMessage })
	}
	l := list()
	if at(l) < 0 {
		t.Fatalf("%+v", l)
	}
	if m := l.Rest[at(l)]; m.Run != run.ID || m.Task != "a" || m.At.IsZero() || m.Reason != "A review request to #backend waits for your yes" || len(m.Proposals) != 0 {
		t.Errorf("%+v", m)
	}
	if !l.Asks(run.ID) {
		t.Errorf("the proposal to cancel is lost: %+v", l)
	}
	record(nodes.PullMerged, "")
	if l = list(); at(l) >= 0 {
		t.Errorf("still asked after the merge: %+v", l)
	}
}
