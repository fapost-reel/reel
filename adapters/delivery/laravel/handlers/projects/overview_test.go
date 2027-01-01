package projects_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

type row struct {
	ID, Task, Status string
	Finished         bool
}

type queued struct {
	ID, Run           string
	Started, Finished bool
}

type overview struct {
	ID, Name, Path, Suspended, Error, Unread string
	Going                                    []row
	Waiting                                  int
	Queue                                    []queued
}

func show(e *reeltest.Env) (list []overview) {
	e.Helper()
	page := e.Get("/")
	if page.Status != 200 || page.Component != "Projects" {
		e.Fatalf("%d %q", page.Status, page.Component)
	}
	page.Prop(e, "projects", &list)
	return list
}

func tasks(of []row) (out []string) {
	for _, r := range of {
		out = append(out, r.Task)
	}
	return out
}

// stands records a run of a task as it stands, like another, without leading it there.
func stands(e *reeltest.Env, like nodes.Run, task string, status nodes.RunStatus, need nodes.Need, events ...string) nodes.Run {
	e.Helper()
	r := like
	r.ID, r.Task, r.Tree, r.Reach = "run-"+like.Project+"-"+task, task, "/work/trees/"+like.Project+task, reach.Merge
	r.Status, r.Need, r.Reason = nodes.RunReady, nodes.NeedNothing, ""
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
		of, err := tx.Task(like.Project, like.Task)
		if err != nil {
			return err
		}
		of.ID = task
		if err := tx.InsertTask(of); err != nil {
			return err
		}
		if err := tx.InsertRun(r); err != nil {
			return err
		}
		r.Status, r.Need = status, need
		if err := tx.UpdateRun(r); err != nil {
			return err
		}
		for _, said := range events {
			kind, reason, _ := strings.Cut(said, " ")
			now := time.Now()
			if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
				Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: now, RecordedAt: now}); err != nil {
				return err
			}
		}
		return nil
	}))
	return r
}

const question = `{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`

// AC-01: every number is the one of the project's own pages, whatever its runs stand at.
func TestTheNumbersAreThoseOfTheProject(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	d := e.Deps()
	d.Acts = acts.New(e.Engine, nil, "")
	e.Serve(d)
	agent := nodes.As(e.Ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})
	propose := func(in acts.ProposeInput) {
		in.Reason = "it is better so"
		_, err := d.Acts.Propose(agent, e.Project.ID, in)
		e.Must(err)
	}

	asks := e.Start("asks")
	e.Finish(e.Claim(asks.ID).ID, artifacts.Questions, []byte(question))
	runs := stands(e, asks, "runs", nodes.RunRunning, nodes.NeedNothing)
	propose(acts.ProposeInput{Kind: nodes.ProposeCancel, Run: runs.ID})
	ended := stands(e, asks, "ended", nodes.RunRunning, nodes.NeedNothing)
	propose(acts.ProposeInput{Kind: nodes.ProposeCancel, Run: ended.ID})
	ended.Status = nodes.RunCancelled
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error { return tx.UpdateRun(ended) }))
	propose(acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops})
	merge := stands(e, asks, "merge", nodes.RunCompleted, nodes.NeedNothing, "pull.opened https://example.invalid/1", "pull.ready c1")
	stands(e, asks, "paused", nodes.RunWaiting, nodes.NeedPaused)
	// A question about its card holds no run.
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1"}))
	issue := asks
	issue.Issue = "FP-1"
	stands(e, issue, "carded", nodes.RunRunning, nodes.NeedNothing, `card.asks {"schema":1,"issue":"FP-1","column":"Open","why":"back"}`)
	stands(e, asks, "open", nodes.RunCompleted, nodes.NeedNothing, "pull.opened https://example.invalid/2")
	stands(e, asks, "merged", nodes.RunCompleted, nodes.NeedNothing, "pull.opened https://example.invalid/3", "pull.merged c3")
	for _, id := range []string{"later", "last"} {
		e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: id, Title: "A", Goal: "B.", Class: process.T1}))
	}
	for _, id := range []string{"asks", "later", "last"} {
		e.Must(e.Engine.Enqueue(e.Ctx, e.Project.ID, id, 3))
	}

	list := show(e)
	if len(list) != 1 || list[0].Name != "app" || list[0].Error+list[0].Unread != "" {
		t.Fatalf("%+v", list)
	}
	one := list[0]

	own := e.Get("/projects/" + e.Project.ID + "/queue")
	var waits struct{ Runs, Queue, Specs int }
	var rows []row
	own.Prop(t, "waitingCount", &waits)
	own.Prop(t, "runs", &rows)
	if waits.Runs != 4 || waits.Queue != 1 || waits.Specs != 0 || one.Waiting != 5 {
		t.Errorf("%+v wait on its pages, %d here", waits, one.Waiting)
	}
	// What goes on is the top of the list of runs, less the runs that ask above.
	rows = slices.DeleteFunc(rows, func(r row) bool { return r.Finished || r.ID == asks.ID || r.ID == merge.ID })
	if !slices.Equal(one.Going, rows) || !slices.Equal(tasks(rows), []string{"open", "carded", "paused", "runs"}) {
		t.Errorf("%+v, in the list %+v", one.Going, rows)
	}
	var q struct {
		Items []queued
	}
	e.Get("/projects/"+e.Project.ID+"/queue").Prop(t, "queue", &q)
	if !slices.Equal(one.Queue, q.Items) || len(q.Items) != 3 {
		t.Errorf("%+v, on its page %+v", one.Queue, q)
	}
}

// What asks for a merge waits since it was asked: a reading of the reviews does not make it new again.
func TestAReadingOfReviewsLeavesAWaitAsOld(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Serve(e.Deps())
	merge := stands(e, e.Start("a"), "merge", nodes.RunCompleted, nodes.NeedNothing, "pull.opened https://example.invalid/1", "pull.ready c1")
	since := func() (at time.Time) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
			list, err := acts.ForPerson(tx, e.Project.ID)
			if err == nil && len(list.Rest) != 1 {
				t.Fatalf("%+v", list)
			}
			at = list.Rest[0].At
			return err
		}))
		return at
	}
	before := since()
	e.Must(e.Engine.RecordReviews(e.Ctx, merge.ID, forge.Reviews{Author: "a"}))
	e.Must(e.Engine.ReviewsUnread(e.Ctx, merge.ID, "no account", true))
	if after := since(); !after.Equal(before) {
		t.Errorf("waits since %v, before the readings since %v", after, before)
	}
}

// heard closes said once a line of the log holds says.
type heard struct {
	says string
	once sync.Once
	said chan struct{}
}

func (h *heard) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte(h.says)) {
		h.once.Do(func() { close(h.said) })
	}
	return len(line), nil
}

// AC-03: a folder that is gone, cannot be read or never answers says so in its own row.
func TestAProjectThatCannotBeRead(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	run := e.Start("goes-on")
	gone, closed, hangs := e.AddProject("gone"), e.AddProject("closed"), e.AddProject("hangs")
	e.Must(os.Remove(gone.Path))
	for _, p := range []nodes.Project{closed, hangs} {
		e.Must(os.MkdirAll(filepath.Join(p.Path, ".ai", "runtime"), 0o700))
	}
	e.Must(os.WriteFile(filepath.Join(closed.Path, ".ai", "runtime", "queue"), nil, 0o000))
	// A pipe nobody writes to answers no reader, as a disk that is gone does.
	pipe := filepath.Join(hangs.Path, ".ai", "runtime", "queue")
	e.Must(syscall.Mkfifo(pipe, 0o600))
	// The reading of the pipe outlives its page and writes to the test's log once the pipe is closed,
	// so the test ends only after that line was written.
	late := &heard{says: "project=" + hangs.ID + " ", said: make(chan struct{})}
	asked := false
	t.Cleanup(func() {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			_ = f.Close()
		}
		if !asked {
			return
		}
		select {
		case <-late.said:
		case <-time.After(10 * time.Second):
			t.Error("the reading of the folder that hangs did not end")
		}
	})
	d := e.Deps()
	d.Log = slog.New(slog.NewTextHandler(io.MultiWriter(e.Output(), late), &slog.HandlerOptions{Level: slog.LevelWarn}))
	e.Serve(d)

	for again := range 2 {
		began := time.Now()
		asked = true
		list := show(e)
		if len(list) != 4 || list[0].Unread != "" || len(list[0].Going) != 1 || list[0].Going[0].ID != run.ID {
			t.Fatalf("%+v", list)
		}
		for i, why := range map[int]string{1: gone.Path + " is not there", 2: "permission denied", 3: hangs.Path + " does not answer"} {
			if !strings.Contains(list[i].Unread, why) || len(list[i].Queue) != 0 {
				t.Errorf("%s: %q", list[i].Name, list[i].Unread)
			}
		}
		// The folder that hangs is waited for once, not at every refresh.
		if took := time.Since(began); again == 1 && took > 2*time.Second {
			t.Errorf("asked again: %v", took)
		}
	}
}

// Records of one project that cannot be read are its own trouble.
func TestAProjectWhoseRunsCannotBeRead(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	broken := e.Start("broken")
	stands(e, broken, "update", nodes.RunCompleted, nodes.NeedNothing, nodes.PullUpdated+" x")
	e.Project = e.AddProject("other")
	e.Start("fine")
	e.Serve(e.Deps())
	list := show(e)
	if len(list) != 2 || !strings.HasPrefix(list[0].Error, "Its runs cannot be read. ") || list[1].Error != "" || len(list[1].Going) != 1 {
		t.Errorf("%+v", list)
	}
}

// counted counts the queries for the events of runs.
type counted struct {
	nodes.Store
	asked atomic.Int64
}

type countedTx struct {
	nodes.Tx
	asked *atomic.Int64
}

func (s *counted) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Read(ctx, func(tx nodes.Tx) error { return fn(countedTx{tx, &s.asked}) })
}

func (t countedTx) RunEvents(f nodes.EventFilter) ([]journal.Event, error) {
	t.asked.Add(1)
	return t.Tx.RunEvents(f)
}

func (t countedTx) Run(id string) (nodes.Run, error) {
	t.asked.Add(1)
	return t.Tx.Run(id)
}

// A project keeps every run it had, so none that has ended may cost a query at each refresh.
func TestFinishedRunsCostNoQuery(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	like := e.Start("goes-on")
	store := &counted{Store: e.Store}
	d := e.Deps()
	d.Store = store
	e.Serve(d)
	ask := func() int64 {
		store.asked.Store(0)
		show(e)
		return store.asked.Load()
	}
	// Once the team was written to, every pull request is looked at for what waits to be said of it.
	const pull = "https://example.invalid/told"
	asks, err := external.MessageRecord{Pull: pull, Moment: external.MomentOpened, Name: "backend", Text: "Look", Place: &external.ChannelPlace{Channel: "C1"}}.Reason()
	e.Must(err)
	stands(e, like, "told", nodes.RunCompleted, nodes.NeedNothing, "pull.opened "+pull, external.MessageAsks+" "+asks)
	before := ask()
	for i := range 20 {
		stands(e, like, fmt.Sprintf("done-%d", i), nodes.RunCompleted, nodes.NeedNothing, fmt.Sprintf("pull.opened https://example.invalid/%d", i), "pull.merged c")
	}
	if after := ask(); after != before {
		t.Errorf("%d queries, with 20 more finished runs %d", before, after)
	}
	// Nor does a pull request that a conversation's hold left open.
	for i := range 3 {
		stands(e, like, fmt.Sprintf("held-%d", i), nodes.RunCompleted, nodes.NeedNothing, fmt.Sprintf("pull.opened https://example.invalid/held/%d", i),
			"pull.hold "+nodes.TalkHold, "talk.started t", "talk.ended t "+string(nodes.TalkBroke), "pull.left "+nodes.LeftHeld)
	}
	if after := ask(); after != before {
		t.Errorf("%d queries, with 3 left pull requests %d", before, after)
	}
}

// With no project the start says how to add one. The first one must then lead to a whole page, not to
// a part of it under the name of the empty one.
func TestTheEmptyPageReachesTheFirstProject(t *testing.T) {
	t.Parallel()
	e := reeltest.Empty(t)
	e.Serve(e.Deps())
	if page := e.Get("/"); page.Status != 200 || page.Component != "Empty" {
		t.Fatalf("%d %q", page.Status, page.Component)
	}
	e.AddProject("app")
	page := e.Get("/", "X-Inertia: true", "X-Inertia-Version: "+e.Get("/").Version, "X-Inertia-Partial-Component: Empty", "X-Inertia-Partial-Data: projects")
	for _, prop := range []string{"projects", "notice", "now"} {
		if _, ok := page.Props[prop]; !ok {
			t.Errorf("no %q in %q", prop, page.Component)
		}
	}
	if page.Component != "Projects" || page.URL != "/" {
		t.Errorf("%q at %q", page.Component, page.URL)
	}
}

// A project a person disconnects is off the list and its pages, and comes back with its folder.
func TestAProjectIsDisconnected(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	run := e.Start("goes-on")
	other := e.AddProject("other")
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID
	disconnect := func() (refusal string) {
		var errs map[string]string
		e.Post("/", at+"/disconnect", `{}`).Prop(t, "errors", &errs)
		return errs["action"]
	}
	if got := disconnect(); got != "The run of goes-on is not finished: cancel it or let it end first." || len(show(e)) != 2 {
		t.Fatalf("%q, %+v", got, show(e))
	}
	e.Must(e.Engine.Cancel(e.Ctx, run.ID, "not needed"))
	if got := disconnect(); got != "" {
		t.Fatal(got)
	}
	if list := show(e); len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("%+v", list)
	}
	for _, page := range []string{"", "/queue", "/settings", "/conversations", "/runs/" + run.ID} {
		if got := e.Get(at + page); got.Status != 404 {
			t.Errorf("%s: %d", page, got.Status)
		}
	}
	if got := e.Post("/", at+"/disconnect", `{}`); got.Status != 404 {
		t.Errorf("again: %d", got.Status)
	}
	e.Must(os.MkdirAll(filepath.Join(e.Project.Path, ".git"), 0o700))
	e.Post("/", "/projects", `{"path":"`+e.Project.Path+`"}`)
	if list := show(e); len(list) != 2 || !slices.ContainsFunc(list, func(p overview) bool { return p.ID == e.Project.ID }) {
		t.Errorf("%+v", list)
	}
}
