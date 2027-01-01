package nodes_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// team is a board with a stage outside, of the policy.
func team(t *testing.T, policy external.Policy) external.Setup {
	t.Helper()
	d := external.DeclaredBoard{
		Server:  external.BoardServer{Command: []string{"tracker-mcp"}},
		Columns: []string{"Open", "In Progress", "In Review", "QA", "Done"},
		Policy:  policy,
		Moves:   external.BoardMoves{Started: "In Progress", Opened: "In Review", Merged: "Done", Stages: map[string]external.StageMoves{"qa": {Waiting: "QA"}}},
	}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get", map[string]any{"id": "{issue}"}, "state"
	d.Move.Tool, d.Move.Arguments = "set", map[string]any{"id": "{issue}", "state": "{column}"}
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// board is a harness whose tasks carry the issue their id begins with, and a team's board.
type board struct {
	*harness
	setup external.Setup
	// open are the task folders that are not closed, by id.
	open map[string]string
}

func newBoard(t *testing.T, policy external.Policy) *board {
	h := newHarness(t, nodes.Off)
	h.shipping()
	return &board{harness: h, setup: team(t, policy), open: map[string]string{}}
}

func (b *board) allow() {
	b.Helper()
	b.must(b.engine.AllowBoard(b.ctx, b.project, b.setup))
}

// begin starts a run of a task, a new one or another of the same.
func (b *board) begin(task string) nodes.Run {
	b.Helper()
	issue := strings.Join(strings.SplitN(task, "-", 3)[:2], "-")
	if _, there := b.files[task]; !there {
		b.task(task)
		f := b.files[task]
		f.Issue = issue
		b.files[task] = f
		b.open[task] = issue
	}
	r, err := b.engine.StartManual(b.ctx, b.project, task, "abc")
	b.must(err)
	if r.Issue != issue {
		b.Fatalf("the run carries the issue %q", r.Issue)
	}
	return r
}

func (b *board) merge(r nodes.Run) {
	b.Helper()
	b.must(b.engine.Landed(b.ctx, r.ID, time.Time{}))
}

func (b *board) card(issue string) (found nodes.IssueCard) {
	b.Helper()
	b.must(b.store.Read(b.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(b.project)
		if err != nil {
			return err
		}
		all, err := nodes.BoardCards(tx, p, nodes.BoardFiles{Open: b.open})
		for _, c := range all {
			if c.Issue == issue {
				found = c
			}
		}
		return err
	}))
	return found
}

func (b *board) look(issue, column string) nodes.CardLook {
	return nodes.CardLook{Project: b.project, Issue: issue, Setup: b.setup, Files: nodes.BoardFiles{Open: b.open}, Column: column}
}

// read has the card be read in a column, with every move landing, and says where it is then.
func (b *board) read(issue, column string) string {
	b.Helper()
	for range 6 {
		to, err := b.engine.CardRead(b.ctx, b.look(issue, column))
		b.must(err)
		if to == "" {
			return column
		}
		column = to
	}
	b.Fatal("the card does not come to rest")
	return ""
}

func (b *board) rests(what, issue, column, want string) {
	b.Helper()
	if got := b.read(issue, column); got != want {
		b.Errorf("%s: the card is in %q, not %q", what, got, want)
	}
}

func (b *board) said(run string, kinds ...string) int {
	b.Helper()
	n := 0
	b.must(b.store.Read(b.ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run, Types: kinds})
		n = len(events)
		return err
	}))
	return n
}

func TestACardFollowsItsRun(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	r := b.begin("FP-1-a")
	b.rests("begun", "FP-1", "Open", "In Progress")
	b.follow(r.ID)
	b.rests("a pull request is open", "FP-1", "In Progress", "In Review")
	if b.card("FP-1").Over {
		t.Error("it is over before the merge")
	}
	b.merge(r)
	b.rests("merged", "FP-1", "In Review", "Done")
	if c := b.card("FP-1"); !c.Over || !c.Card.ByReel {
		t.Errorf("%+v", c)
	}
}

func TestOnlyWhatHappenedAfterTheYesMovesACard(t *testing.T) {
	b := newBoard(t, external.Free)
	r := b.begin("FP-1-a")
	b.follow(r.ID)
	if _, err := b.engine.CardRead(b.ctx, b.look("FP-1", "Open")); !refused(err) {
		t.Fatalf("with no yes: %v", err)
	}
	b.allow()
	b.rests("opened before the yes", "FP-1", "Open", "Open")
	if n := b.said(r.ID, external.CardEvents); n != 0 {
		t.Errorf("%d events", n)
	}
	b.merge(r)
	b.rests("merged after it", "FP-1", "Open", "Done")
	b.setup = team(t, external.Forward)
	b.must(b.engine.TurnBoardOff(b.ctx, b.project))
	b.allow()
	b.rests("merged before this yes", "FP-1", "Open", "Open")
	b.setup = team(t, external.Free)
	b.allow()

	// A changed text needs a new yes, and what happened meanwhile counts then.
	other := b.begin("FP-2-a")
	was := b.setup
	b.setup = team(t, external.Ask)
	if _, err := b.engine.CardRead(b.ctx, b.look("FP-2", "Open")); !refused(err) {
		t.Fatalf("another text: %v", err)
	}
	b.allow()
	b.rests("the new text", "FP-2", "Open", "In Progress")
	b.setup = was
	if _, err := b.engine.CardRead(b.ctx, b.look("FP-2", "Open")); !refused(err) {
		t.Fatalf("the old text: %v", err)
	}
	b.setup = team(t, external.Ask)

	// Taken back and given again: only what comes after counts.
	b.follow(other.ID)
	b.must(b.engine.TurnBoardOff(b.ctx, b.project))
	if _, err := b.engine.CardRead(b.ctx, b.look("FP-2", "In Progress")); !refused(err) {
		t.Fatalf("turned off: %v", err)
	}
	b.allow()
	b.rests("before the second yes", "FP-2", "In Progress", "In Progress")
	b.merge(other)
	b.rests("after it", "FP-2", "In Progress", "Done")
}

// A yes that is given with the sending of a text begins the count anew, whatever yes stood before it and though the text
// is the same: the runs until then had no board.
func TestAYesWithTheSendingBeginsTheCountAnew(t *testing.T) {
	b := newBoard(t, external.Free)
	b.allow()
	r := b.begin("FP-1-a")
	b.must(b.engine.AllowBoardAnew(b.ctx, b.project, b.setup))
	b.rests("begun under the first yes", "FP-1", "Open", "Open")
	b.follow(r.ID)
	b.rests("opened after the second", "FP-1", "Open", "In Review")
	b.setup = team(t, external.Ask)
	b.must(b.engine.AllowBoardAnew(b.ctx, b.project, b.setup))
	b.begin("FP-2-a")
	b.rests("the new text", "FP-2", "Open", "In Progress")
	b.setup = team(t, external.Free)
	if _, err := b.engine.CardRead(b.ctx, b.look("FP-2", "Open")); !refused(err) {
		t.Errorf("the text of the earlier yes: %v", err)
	}
}

// The stage the team tests in is not overtaken by the merge, whichever comes first.
func TestAMergeDoesNotOvertakeANamedStage(t *testing.T) {
	b := newBoard(t, external.Free)
	b.outside()
	b.allow()
	r := b.begin("FP-1-a")
	b.follow(r.ID)
	b.rests("a stage of no column waits", "FP-1", "In Progress", "In Review")
	b.merge(r)
	b.rests("the named one is still to come", "FP-1", "In Review", "In Review")
	waits := b.waits(r.ID)
	b.must(b.engine.EndExternal(b.ctx, r.ID, waits[0].Seq))
	b.rests("the named one waits", "FP-1", "In Review", "QA")
	if b.card("FP-1").Over {
		t.Error("it is over while the stage waits")
	}
	b.must(b.engine.EndExternal(b.ctx, r.ID, b.waits(r.ID)[1].Seq))
	b.rests("it ended", "FP-1", "QA", "Done")

	// The stage of an older run holds nothing once the task was begun anew.
	old := b.begin("FP-2-a")
	b.follow(old.ID)
	b.must(b.engine.EndExternal(b.ctx, old.ID, b.waits(old.ID)[0].Seq))
	b.rests("in QA", "FP-2", "Open", "QA")
	again := b.begin("FP-2-a")
	b.rests("begun anew", "FP-2", "QA", "In Progress")
	b.follow(again.ID)
	b.merge(again)
	for i := range 2 {
		b.must(b.engine.EndExternal(b.ctx, again.ID, b.waits(again.ID)[i].Seq))
	}
	b.rests("the new run is through", "FP-2", "In Progress", "Done")
}

func TestTheCardStandsWhereTheSlowestTaskIs(t *testing.T) {
	b := newBoard(t, external.Forward)
	before := b.begin("FP-1-before")
	b.allow()
	a := b.begin("FP-1-a")
	b.rests("a task nothing is known of holds it", "FP-1", "Open", "Open")
	b.must(b.engine.Cancel(b.ctx, before.ID, ""))
	b.rests("its run is cancelled, the task is open", "FP-1", "Open", "Open")
	delete(b.open, "FP-1-before")
	b.rests("the task is closed", "FP-1", "Open", "In Progress")
	b.follow(a.ID)
	second := b.begin("FP-1-b")
	b.rests("the second began", "FP-1", "In Progress", "In Progress")
	b.follow(second.ID)
	b.rests("both sent", "FP-1", "In Progress", "In Review")
	b.merge(a)
	b.rests("one merged", "FP-1", "In Review", "In Review")
	b.open["FP-1-later"] = "FP-1"
	b.merge(second)
	b.rests("a task that nobody began is left", "FP-1", "In Review", "In Review")
	if b.card("FP-1").Over {
		t.Error("it is over with a task left")
	}
	delete(b.open, "FP-1-later")
	b.rests("none is left", "FP-1", "In Review", "Done")

	// One given up without a merge holds nothing for good, and alone it leaves the card.
	c, d := b.begin("FP-2-c"), b.begin("FP-2-d")
	b.rests("both begun", "FP-2", "Open", "In Progress")
	b.follow(c.ID)
	b.merge(c)
	b.rests("one merged, one begun", "FP-2", "In Progress", "In Progress")
	b.must(b.engine.Cancel(b.ctx, d.ID, ""))
	delete(b.open, "FP-2-d")
	b.rests("the other given up", "FP-2", "In Progress", "Done")
	e := b.begin("FP-3-e")
	b.rests("alone", "FP-3", "Open", "In Progress")
	b.must(b.engine.Cancel(b.ctx, e.ID, ""))
	delete(b.open, "FP-3-e")
	b.rests("alone and given up", "FP-3", "In Progress", "In Progress")
	if !b.card("FP-3").Over {
		t.Error("an issue with no task left is read on")
	}
}

func TestACardOfAnotherProjectWithTheSameNumberStays(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	b.begin("FP-1-a")
	other, err := b.engine.AddProject(b.ctx, "/work/other")
	b.must(err)
	b.must(b.engine.AllowBoard(b.ctx, other.ID, b.setup))
	look := b.look("FP-1", "Open")
	look.Project = other.ID
	if to, err := b.engine.CardRead(b.ctx, look); to != "" || err != nil && !refused(err) {
		t.Errorf("moved to %q, %v", to, err)
	}
	if c := b.card("FP-1"); c.Card.Column != "" {
		t.Errorf("%+v", c.Card)
	}
}

func TestAnAnswerActsOnceAndOnlyOnItsQuestion(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	r := b.begin("FP-1-a")
	b.follow(r.ID)
	b.rests("sent", "FP-1", "Open", "In Review")
	b.rests("taken back", "FP-1", "Open", "Open")
	first := b.card("FP-1").Card.Ask
	if first == nil || first.Why != external.AskBack {
		t.Fatalf("%+v", first)
	}
	b.rests("taken elsewhere", "FP-1", "In Progress", "In Progress")
	if err := b.engine.AnswerCard(b.ctx, r.ID, first.Seq, false); !refused(err) {
		t.Errorf("an old page: %v", err)
	}
	ask := b.card("FP-1").Card.Ask
	b.must(b.engine.AnswerCard(b.ctx, r.ID, ask.Seq, false))
	for _, leave := range []bool{false, true} {
		if err := b.engine.AnswerCard(b.ctx, r.ID, ask.Seq, leave); !refused(err) {
			t.Errorf("a second press: %v", err)
		}
	}
	b.rests("carried out", "FP-1", "In Progress", "In Review")
	b.rests("taken back again", "FP-1", "Open", "Open")
	b.must(b.engine.AnswerCard(b.ctx, r.ID, b.card("FP-1").Card.Ask.Seq, true))
	b.rests("left", "FP-1", "Open", "Open")
	b.merge(r)
	b.rests("a new event", "FP-1", "Open", "Done")

	// Without the yes nothing is asked, so nothing is answered.
	b.rests("taken back", "FP-1", "Open", "Open")
	last := b.card("FP-1").Card.Ask
	b.must(b.engine.TurnBoardOff(b.ctx, b.project))
	if err := b.engine.AnswerCard(b.ctx, r.ID, last.Seq, false); !refused(err) {
		t.Errorf("turned off: %v", err)
	}
}

func TestAMoveAnsweredWithoutEffectIsAskedAboutAtOnce(t *testing.T) {
	b := newBoard(t, external.Free)
	b.allow()
	r := b.begin("FP-1-a")
	to, err := b.engine.CardRead(b.ctx, b.look("FP-1", "Open"))
	b.must(err)
	look := b.look("FP-1", "Open")
	look.Moved = true
	if to != "In Progress" {
		t.Fatalf("moved to %q", to)
	}
	if to, err = b.engine.CardRead(b.ctx, look); to != "" || err != nil {
		t.Fatalf("again to %q, %v", to, err)
	}
	if ask := b.card("FP-1").Card.Ask; ask == nil || ask.Why != external.AskFailed || b.said(r.ID, external.CardFailed) != 1 {
		t.Errorf("%+v", ask)
	}
	b.rests("read again", "FP-1", "Open", "Open")
}

// The words are those of now: what stood in the way first may be gone while something else does.
func TestADayOfSilenceIsWrittenOnce(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	r := b.begin("FP-1-a")
	for range 3 {
		b.must(b.engine.CardUnread(b.ctx, b.look("FP-1", ""), "no answer"))
	}
	if b.said(r.ID, external.CardUnread) != 1 || b.card("FP-1").Card.Unread != "no answer" {
		t.Errorf("%+v", b.card("FP-1").Card)
	}
	since := b.card("FP-1").Card.UnreadAt
	later := b.engine.Now().Add(time.Hour)
	b.engine.Now = func() time.Time { return later }
	// A service numbers its answers, and that makes no other reason of them.
	for _, request := range []string{"8F2A:01", "77C0:5D"} {
		b.must(b.engine.CardUnread(b.ctx, b.look("FP-1", ""), "it has nothing there: request "+request))
	}
	if c := b.card("FP-1").Card; b.said(r.ID, external.CardUnread) != 2 || c.Unread != "it has nothing there: request 8F2A:01" || !c.UnreadAt.Equal(since) {
		t.Errorf("another reason: %+v", c)
	}
	b.rests("it answers", "FP-1", "Open", "In Progress")
	b.must(b.engine.CardUnread(b.ctx, b.look("FP-1", ""), "no answer"))
	if b.said(r.ID, external.CardUnread) != 3 {
		t.Error("a second silence is not written")
	}
}

// A board that answers and gives the card no place is not silent: each of the two begins at its own time.
func TestACardWithoutAPlaceIsNoSilence(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	r := b.begin("FP-1-a")
	b.must(b.engine.CardUnread(b.ctx, b.look("FP-1", ""), "no answer"))
	silent := b.card("FP-1").Card.UnreadAt
	later := b.engine.Now().Add(time.Hour)
	b.engine.Now = func() time.Time { return later }
	for range 2 {
		b.must(b.engine.CardUnclear(b.ctx, b.look("FP-1", ""), "it is in two columns", false))
	}
	if c := b.card("FP-1").Card; b.said(r.ID, external.CardUnread) != 2 || !c.Unclear || c.Unread != "it is in two columns" || !c.UnreadAt.After(silent) {
		t.Errorf("%+v", c)
	}
	b.rests("it was put right", "FP-1", "Open", "In Progress")
	if c := b.card("FP-1").Card; c.Unclear || c.Unread != "" || !c.UnreadAt.IsZero() {
		t.Errorf("%+v", c)
	}
}

// Where a card is says nothing of the run: a question about the merge keeps its age.
func TestAReadingOfACardIsNoMoveOfTheRun(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	r := b.begin("FP-1-a")
	b.follow(r.ID)
	last := func() (seq int64) {
		b.must(b.store.Read(b.ctx, func(tx nodes.Tx) error {
			e, err := nodes.LastMove(tx, r.ID)
			if len(e) > 0 {
				seq = e[0].Seq
			}
			return err
		}))
		return seq
	}
	before := last()
	b.rests("sent", "FP-1", "Open", "In Review")
	b.rests("taken back", "FP-1", "Open", "Open")
	if got := last(); before == 0 || got != before {
		t.Errorf("the last move is %d, it was %d", got, before)
	}
}

// A task given a class goes on in a second run: its card follows that one.
func TestTheNewestRunOfAnIssueHoldsItsCard(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	first := b.begin("FP-1-a")
	b.rests("begun", "FP-1", "Open", "In Progress")
	b.must(b.engine.Cancel(b.ctx, first.ID, ""))
	second := b.begin("FP-1-a")
	b.follow(second.ID)
	b.rests("sent", "FP-1", "In Progress", "In Review")
	if c := b.card("FP-1"); c.Run.ID != second.ID || b.said(second.ID, external.CardMoved) != 1 || b.said(first.ID, external.CardMoved) != 1 {
		t.Errorf("%+v", c)
	}
}

// Reel took the card back for a second task of the issue. Once that one is given up, the card goes to where
// the first is, though it was there before.
func TestACardReelTookBackFollowsTheTaskThatIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		merged bool
		want   string
	}{"merged": {true, "Done"}, "in review": {false, "In Review"}} {
		t.Run(name, func(t *testing.T) {
			b := newBoard(t, external.Free)
			b.allow()
			first := b.begin("FP-1-a")
			b.follow(first.ID)
			if c.merged {
				b.merge(first)
				delete(b.open, "FP-1-a")
			}
			b.rests("the first task", "FP-1", "Open", c.want)
			second := b.begin("FP-1-b")
			b.rests("a second one begins", "FP-1", c.want, "In Progress")
			b.must(b.engine.Cancel(b.ctx, second.ID, "given up"))
			delete(b.open, "FP-1-b")
			if b.card("FP-1").Over {
				t.Error("the card is let be")
			}
			b.rests("it is given up", "FP-1", "In Progress", c.want)
			if got := b.card("FP-1"); got.Over != c.merged {
				t.Errorf("%+v", got)
			}
		})
	}
}

// A yes to another text is no new beginning for what acted by the one before: finished issues stay where
// they are.
func TestAFinishedIssueStaysThoughTheTextLeadsElsewhere(t *testing.T) {
	for _, policy := range []external.Policy{external.Forward, external.Ask, external.Free} {
		b := newBoard(t, policy)
		b.allow()
		r := b.begin("FP-1-a")
		b.follow(r.ID)
		b.merge(r)
		delete(b.open, "FP-1-a")
		b.rests("merged", "FP-1", "Open", "Done")
		b.setup.Columns = append(slices.Clone(b.setup.Columns), "Released")
		b.setup.Moves.Merged, b.setup.Digest = "Released", "another"
		b.allow()
		if c := b.card("FP-1"); !c.Over {
			t.Errorf("%s: %+v", policy, c)
		}
		b.rests("the text leads on", "FP-1", "Done", "Done")
		next := b.begin("FP-2-a")
		b.follow(next.ID)
		b.merge(next)
		delete(b.open, "FP-2-a")
		b.rests("a new merge", "FP-2", "Open", "Released")
	}
}

// The board a person allowed says in what form it is kept: one from before the forms had numbers is read, one of a newer
// Reel is not guessed at, and a Reel from before them reads this one as its own.
func TestAnAllowedBoardSaysInWhatFormItIsKept(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.allow()
	var kept string
	b.must(b.store.Read(b.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(b.project)
		kept = p.BoardLeads
		return err
	}))
	var before struct {
		Columns []string
		Moves   external.BoardMoves
		Address string
	}
	want := b.setup.Leads()
	if err := json.Unmarshal([]byte(kept), &before); err != nil || !reflect.DeepEqual(external.Leads{Columns: before.Columns, Moves: before.Moves, Address: before.Address}, want) {
		t.Errorf("%v, %+v", err, before)
	}
	if !strings.HasPrefix(kept, `{"schema":1,"columns":["Open",`) || !strings.Contains(kept, `"moves":{`) {
		t.Errorf("kept as %s", kept)
	}
	for kept, newer := range map[string]bool{
		kept: false,
		`{"Columns":["Open","Done"],"Moves":{"started":"","opened":"","merged":"Done","stages":null},"Address":"https://example.com"}`: false,
		`{"schema":2,"columns":["Open","Done"]}`: true,
	} {
		got, err := nodes.BoardOf(nodes.Project{BoardLeads: kept})
		if newer != (err != nil) || newer != (len(got.Columns) == 0) || !newer && got.Moves.Merged != "Done" || strings.Contains(kept, "example.com") != (got.Address != "") {
			t.Errorf("%s is read as %+v, %v", kept, got, err)
		}
	}
}

// AC-02: a board whose token a program holds shares none that a person saved for the same address.
func TestABoardWithTheTokenOfAProgramUsesNoSavedOne(t *testing.T) {
	b := newBoard(t, external.Forward)
	for from, users := range map[string]int{"": 1, "gh": 0} {
		b.setup.HTTP = &external.BoardHTTP{Address: "https://api.example.com", Auth: external.BoardAuth{From: from, Header: "Authorization"}}
		b.setup.Digest = "of " + from
		b.allow()
		b.must(b.store.Read(b.ctx, func(tx nodes.Tx) error {
			got, err := nodes.TrackerUsers(tx, "https://api.example.com")
			if len(got) != users {
				t.Errorf("from %q: %d use the saved token", from, len(got))
			}
			return err
		}))
	}
}

// A resolution that sent nothing says nothing of where the task stands: the stage that waits outside for
// the run before it still holds the card, and the start of the failed one does not move it.
func TestAFailedResolutionHidesNoStageOfTheRunBefore(t *testing.T) {
	t.Parallel()
	waiting := func(p *process.Process) {
		for class, route := range p.Routes {
			route.External = []external.Stage{{Name: "qa", Signal: external.Person}}
			p.Routes[class] = route
		}
	}
	h, old := waitingMerge(t, nodes.Free, process.T1, waiting)
	h.stands(old, func(r *nodes.Run) { r.Issue = "FP-1" })
	b := &board{harness: h, setup: team(t, external.Free), open: map[string]string{"a": "FP-1"}}
	b.allow()
	next := h.resolveOf(old.ID)
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	// The wait is older than the yes to the board, so the card stays where it is.
	if got := b.card("FP-1").Want.Column; got != "" {
		t.Errorf("the card is moved to %q", got)
	}
}

// Nor does its start keep the card from the column of the request, which is open still.
func TestTheCardOfAFailedResolutionStandsWithItsRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nodes.Free)
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	b := &board{harness: h, setup: team(t, external.Free), open: map[string]string{"a": "FP-1"}}
	b.allow()
	old := h.started(nodes.Free, process.T1, "")
	h.stands(old, func(r *nodes.Run) { r.Issue = "FP-1" })
	h.finishes(1)
	b.rests("the request is open", "FP-1", "In Progress", "In Review")
	next := h.resolveOf(old.ID)
	b.rests("its conflict is taken up", "FP-1", "In Review", "In Progress")
	h.must(h.engine.Cancel(h.ctx, next.ID, "no"))
	if got := b.card("FP-1").Want.Column; got != "In Review" {
		t.Errorf("the card belongs in %q", got)
	}
}
