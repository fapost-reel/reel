package queue_test

import (
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type leftPull struct {
	Reason, URL, Do string
	Waits, Again    bool
	End             int64
}

type leftRow struct {
	ID, Hold, Why, Last string
	Started             bool
	PullLeft            *leftPull
}

func leftRows(e *reeltest.Env, page reeltest.Page) (got struct{ Items, Beside []leftRow }) {
	e.Helper()
	page.Prop(e, "queue", &got)
	return got
}

const leftAt = "https://example.invalid/pull/7"

// leftRun is a run of the task whose stages are over and whose pull request was left open for the reason.
func leftRun(e *reeltest.Env, task, reason string) nodes.Run {
	e.Helper()
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, task, "abc")
	e.Must(err)
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		r.Status = nodes.RunCompleted
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		now := time.Now()
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: r.Task, Run: r.ID},
			Type: nodes.PullOpened, Actor: journal.Reel, Reason: leftAt, Version: "t", OccurredAt: now, RecordedAt: now})
	}))
	e.Must(e.Engine.Pull(e.Ctx, r.ID, false, reason))
	return r
}

func says(t *testing.T, row leftRow, run, reason string, waits bool) {
	t.Helper()
	said := "Reel stopped waiting for its merge: " + reason
	if !row.Started || row.Last != run || row.Hold != "in_progress" || row.Why != said {
		t.Errorf("%+v", row)
	}
	if p := row.PullLeft; p == nil || p.Reason != reason || p.URL != leftAt || p.Do == "" || p.Waits != waits || p.End == 0 {
		t.Errorf("%s: %+v", row.ID, p)
	}
}

// Neither a task of the queue nor one beside it promises a merge that Reel does not wait for.
func TestTheQueueSaysThatAPullRequestWasLeft(t *testing.T) {
	e, at := project(t, "a", "b")
	e.Serve(e.Deps())
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "lone", Title: "Lone", Goal: "It is.", Class: process.T1}))
	first := leftRun(e, "a", "the branch conflicts with main")
	chosen := leftRun(e, "b", nodes.LeftChosen)
	lone := leftRun(e, "lone", "a check failed")
	got := leftRows(e, e.Get(at))
	says(t, got.Items[0], first.ID, "the branch conflicts with main", true)
	says(t, got.Items[1], chosen.ID, nodes.LeftChosen, false)
	if len(got.Beside) != 1 {
		t.Fatalf("beside: %+v", got.Beside)
	}
	says(t, got.Beside[0], lone.ID, "a check failed", true)
}

// So too where a later run was called off and still asks about its card.
func TestTheQueueSaysItAfterACalledOffRun(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1"}))
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "lone", Title: "Lone", Goal: "It is.", Class: process.T1}))
	queued := leftRun(e, "a", "a check failed")
	beside := leftRun(e, "lone", "a check failed")
	for _, r := range []nodes.Run{queued, beside} {
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			r.ID, r.Status, r.Issue, r.Tree = r.ID+"-off", nodes.RunCancelled, "FP-"+r.Task, "/work/trees/"+r.ID
			if err := tx.InsertRun(r); err != nil {
				return err
			}
			now := time.Now()
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: r.Task, Run: r.ID}, Type: external.CardAsks, Actor: journal.Reel,
				Reason: `{"schema":1,"issue":"FP-` + r.Task + `","column":"Open","to":"Done","for":1,"why":"back"}`, Version: "t", OccurredAt: now, RecordedAt: now})
		}))
	}
	got := leftRows(e, e.Get(at))
	says(t, got.Items[0], queued.ID, "a check failed", true)
	if len(got.Beside) != 1 {
		t.Fatalf("beside: %+v", got.Beside)
	}
	says(t, got.Beside[0], beside.ID, "a check failed", true)
}
