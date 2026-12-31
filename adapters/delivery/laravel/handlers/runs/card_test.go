package runs_test

import (
	"fmt"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

type card struct {
	Issue, Column, Instead, Moving, Order, Unread string
	ByReel, Left                                  bool
	At, UnreadAt                                  *string
	Unclear                                       bool
	Ask                                           *struct {
		Seq             int64
		Why, Column, To string
	}
}

// The page of a run has the card of its issue as it was last read, and an answer names the question that was
// shown.
func TestARunShowsTheCardOfItsIssue(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	like := e.Start("a")
	r := like
	r.ID, r.Task, r.Issue, r.Tree, r.Status = "carded", "FP-1-a", "FP-1", "/work/trees/carded", nodes.RunCompleted
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		of, err := tx.Task(like.Project, like.Task)
		if err != nil {
			return err
		}
		of.ID = r.Task
		if err := tx.InsertTask(of); err != nil {
			return err
		}
		return tx.InsertRun(r)
	}))
	say := func(kind string, record external.CardRecord) {
		t.Helper()
		record.Issue = r.Issue
		reason, err := record.Reason()
		e.Must(err)
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			now := e.Engine.Now()
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
				Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now})
		}))
	}
	address := "/projects/" + e.Project.ID + "/runs/"
	read := func(run string) *card {
		t.Helper()
		var out struct{ Card *card }
		e.Get(address+run).Prop(e, "run", &out)
		return out.Card
	}
	answer := func(run string, seq int64, leave bool) string {
		t.Helper()
		return refusal(e, e.Post(address+run, address+run+"/card", fmt.Sprintf(`{"ask":%d,"leave":%t}`, seq, leave)), "action")
	}

	if read(r.ID) != nil {
		t.Error("a card without a yes to the board")
	}
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1"}))
	if read(like.ID) != nil {
		t.Error("a card of a run with no issue")
	}
	if c := read(r.ID); c == nil || c.Issue != "FP-1" || c.Column != "" || c.At != nil || c.Ask != nil {
		t.Fatalf("not read yet: %+v", c)
	}
	say(external.CardMoving, external.CardRecord{Column: "Open", To: "In Review", For: 5})
	if c := read(r.ID); c.Moving != "In Review" {
		t.Errorf("under way: %+v", c)
	}
	say(external.CardMoved, external.CardRecord{Column: "In Review", To: "In Review", For: 5})
	if c := read(r.ID); c.Column != "In Review" || !c.ByReel || c.At == nil || c.Moving != "" || c.Instead != "" {
		t.Errorf("moved: %+v", c)
	}
	say(external.CardFound, external.CardRecord{Column: "In Review", To: "In Progress", For: 6})
	if c := read(r.ID); c.Instead != "In Progress" || !c.ByReel {
		t.Errorf("let be: %+v", c)
	}
	say(external.CardUnread, external.CardRecord{Why: "the server's program is not found"})
	if c := read(r.ID); c.Unread == "" || c.UnreadAt == nil || c.Unclear {
		t.Errorf("not read for a day: %+v", c)
	}
	say(external.CardUnread, external.CardRecord{Why: "it is in two columns", Unclear: true})
	if c := read(r.ID); c.Unread != "it is in two columns" || c.UnreadAt == nil || !c.Unclear {
		t.Errorf("without a place: %+v", c)
	}
	say(external.CardAsks, external.CardRecord{Column: "<b>Odd</b>", To: "Done", For: 7, Why: external.AskUnknown})
	c := read(r.ID)
	if c.Ask == nil || c.Ask.Why != external.AskUnknown || c.Ask.Column != "<b>Odd</b>" || c.Ask.To != "Done" || c.Unread != "" {
		t.Fatalf("asked: %+v", c)
	}
	// It is where it was read when it was asked about, whoever put it where it was before.
	if c.Column != "<b>Odd</b>" || c.ByReel || c.At != nil {
		t.Errorf("asked, and shown elsewhere: %+v", c)
	}
	if answer(r.ID, c.Ask.Seq-1, true) == "" {
		t.Error("an old page answered")
	}
	if status := e.Post(address+r.ID, "/projects/other/runs/"+r.ID+"/card", fmt.Sprintf(`{"ask":%d,"leave":true}`, c.Ask.Seq)).Status; status != 404 {
		t.Errorf("through another project: %d", status)
	}
	if why := answer(r.ID, c.Ask.Seq, false); why != "" {
		t.Fatal(why)
	}
	if c := read(r.ID); c.Ask != nil || c.Order != "Done" || c.Column != "<b>Odd</b>" || c.ByReel {
		t.Errorf("ordered: %+v", c)
	}
	if answer(r.ID, c.Ask.Seq, true) == "" {
		t.Error("a second press answered")
	}
}
