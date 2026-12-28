package queue_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type shown struct {
	Error    string
	Revision int64
	Items    []struct {
		ID, Title, Goal, Class, Level, Priority, Hold, Why, Run, Last, Mode string
		Message                                                             string
		Started, Finished, PauseAsked, Asks, Card                           bool
		Waits                                                               []struct{ Ref, On, State, Stop, Reason string }
	}
	Beside []struct {
		ID, Title, Hold, Run, Last, Message string
		Outside, Started, Card              bool
	}
	Next, Reason string
	Blocked      []struct{ ID, Kind string }
	Alone        []string
	NotQueued    int
}

func (s shown) order() (out []string) {
	for _, i := range s.Items {
		out = append(out, i.ID+" "+i.Priority)
	}
	return out
}

// project has tasks in the queue, in the order given, each at priority 3.
func project(t *testing.T, ids ...string) (e *reeltest.Env, at string) {
	t.Helper()
	e = reeltest.New(t)
	for _, id := range ids {
		e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: id, Title: "The " + id, Goal: "Do " + id + ".", Class: process.T1}))
		e.Must(e.Engine.Enqueue(e.Ctx, e.Project.ID, id, 3))
	}
	return e, "/projects/" + e.Project.ID + "/queue"
}

func read(e *reeltest.Env, page reeltest.Page) (s shown, refusal string) {
	e.Helper()
	if page.Component != "Queue" {
		e.Fatalf("%d %q", page.Status, page.Component)
	}
	page.Prop(e, "queue", &s)
	var errs map[string]string
	page.Prop(e, "errors", &errs)
	return s, errs["action"]
}

func send(e *reeltest.Env, at, path string, body map[string]any) (shown, string) {
	e.Helper()
	b, err := json.Marshal(body)
	e.Must(err)
	return read(e, e.Post(at, at+path, string(b)))
}

func file(e *reeltest.Env, path ...string) string {
	return filepath.Join(append([]string{e.Project.Path, ".ai"}, path...)...)
}

func TestTheQueuePage(t *testing.T) {
	e, at := project(t, "a", "b")
	e.Serve(e.Deps())
	page := e.Get(at)
	got, refusal := read(e, page)
	if refusal != "" || got.Error != "" || !slices.Equal(got.order(), []string{"a 3", "b 3"}) || got.Next != "a" || got.Revision == 0 {
		t.Fatalf("%+v %q", got, refusal)
	}
	if a := got.Items[0]; a.Title != "The a" || a.Goal != "Do a." || a.Class != "T1" || a.Level != "-" || a.Started || a.Finished {
		t.Errorf("%+v", a)
	}
	// Lists are never null, and the frame stands around.
	for _, want := range []string{`"waits":[]`, `"blocked":[]`, `"alone":[]`, `"pauseAsked":false`, `"notQueued":0`} {
		if !strings.Contains(string(page.Props["queue"]), want) {
			t.Errorf("no %s in %s", want, page.Props["queue"])
		}
	}
	if _, ok := page.Props["autopilot"]; !ok {
		t.Error("no frame")
	}
	if page := e.Get("/projects/nope/queue"); page.Status != 404 {
		t.Errorf("an unknown project: %d", page.Status)
	}
	for path, body := range map[string]string{"/projects/nope/queue/change": `{"op":"move","task":"a","place":"top","revision":1}`, "/projects/nope/queue/prune": `{"revision":1}`} {
		if page := e.Post(at, path, body); page.Status != 404 {
			t.Errorf("%s: %d", path, page.Status)
		}
	}
	if page := e.PostWithoutToken(at+"/change", `{"op":"move","task":"b","place":"top","revision":1}`); page.Status != 403 {
		t.Errorf("without the token: %d", page.Status)
	}
}

// A run a person started of a task that is not in the queue is seen here as in the list of runs.
func TestATaskUnderWayBesideTheQueue(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	run := e.Start("lone")
	got, _ := read(e, e.Get(at))
	if len(got.Items) != 1 || len(got.Beside) != 1 {
		t.Fatalf("%+v", got)
	}
	if b := got.Beside[0]; b.ID != "lone" || b.Run != run.ID || b.Hold != "in_progress" || !b.Outside || !b.Started || b.Title == "" {
		t.Errorf("%+v", b)
	}
	e.Must(e.Engine.Cancel(e.Ctx, run.ID, ""))
	if got, _ = read(e, e.Get(at)); len(got.Beside) != 0 {
		t.Errorf("a cancelled one: %+v", got.Beside)
	}
}

// A task of the queue whose run asks whether to merge is under way, not in the backlog again. One that
// runs again stands where the new run does.
func TestATaskOfTheQueueThatAsksToMerge(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	over := func() nodes.Run {
		t.Helper()
		r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
		e.Must(err)
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			r.Status = nodes.RunCompleted
			if err := tx.UpdateRun(r); err != nil {
				return err
			}
			now := time.Now()
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: r.Task, Run: r.ID},
				Type: nodes.PullOpened, Actor: journal.Reel, Version: "t", OccurredAt: now, RecordedAt: now})
		}))
		e.Must(e.Engine.AskMerge(e.Ctx, r.ID, strings.Repeat("0", 40)))
		return r
	}
	first := over()
	got, _ := read(e, e.Get(at))
	if i := got.Items[0]; !i.Started || !i.Asks || i.Last != first.ID || i.Hold != "in_progress" || i.Run != "" || len(got.Beside) != 0 {
		t.Fatalf("%+v", got)
	}
	second := over()
	if got, _ = read(e, e.Get(at)); got.Items[0].Last != second.ID {
		t.Errorf("the older of two speaks: %+v", got.Items[0])
	}
	again, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	if got, _ = read(e, e.Get(at)); got.Items[0].Run != again.ID || got.Items[0].Asks || got.Items[0].Last != "" {
		t.Errorf("a task that runs again: %+v", got.Items[0])
	}
}

// A question about the card of an issue is seen on the task's card, whatever its run does.
func TestATaskWhoseCardAsks(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	e.Must(e.Engine.AllowBoard(e.Ctx, e.Project.ID, external.Setup{Digest: "d1"}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "lone", Title: "Lone", Goal: "It is.", Class: process.T1}))
	ask := func(id, task string, status nodes.RunStatus) {
		t.Helper()
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			one := r
			one.ID, one.Task, one.Status, one.Issue, one.Tree = id, task, status, "FP-"+task, "/work/trees/"+id
			if err := tx.InsertRun(one); err != nil {
				return err
			}
			now := time.Now()
			if status == nodes.RunCompleted {
				if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: task, Run: id}, Type: nodes.PullOpened,
					Actor: journal.Reel, Version: "t", OccurredAt: now, RecordedAt: now}); err != nil {
					return err
				}
			}
			return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: task, Run: id}, Type: external.CardAsks, Actor: journal.Reel,
				Reason: `{"schema":1,"issue":"FP-` + task + `","column":"Open","to":"Done","for":1,"why":"back"}`, Version: "t", OccurredAt: now, RecordedAt: now})
		}))
	}
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, ""))
	ask("r-cancelled", "a", nodes.RunCancelled)
	ask("r-lone", "lone", nodes.RunCompleted)
	ask("r-lone-again", "lone", nodes.RunCancelled)
	got, _ := read(e, e.Get(at))
	if i := got.Items[0]; !i.Card || i.Started || i.Last != "r-cancelled" {
		t.Errorf("in the queue: %+v", i)
	}
	if len(got.Beside) != 1 || got.Beside[0].ID != "lone" || !got.Beside[0].Card || got.Beside[0].Last != "r-lone" {
		t.Errorf("beside it: %+v", got.Beside)
	}
	// The run that is over speaks for the task before one that was called off after it.
	ask("r-over", "a", nodes.RunCompleted)
	ask("r-later", "a", nodes.RunCancelled)
	got, _ = read(e, e.Get(at))
	if i := got.Items[0]; !i.Card || !i.Started || i.Last != "r-over" {
		t.Errorf("with a run that is over: %+v", i)
	}
}

// So is a message to the team, in the queue and beside it, until the person has said what comes of it.
func TestATaskWhoseMessageToTheTeamAsks(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "lone", Title: "Lone", Goal: "It is.", Class: process.T1}))
	say := func(id, task, kind string, record external.MessageRecord) (seq int64) {
		t.Helper()
		record.Pull, record.Moment, record.Name = "https://example.invalid/pull/"+task, external.MomentMerged, "backend"
		reason, err := record.Reason()
		e.Must(err)
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			now := time.Now()
			if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: task, Run: id}, Type: kind, Actor: journal.Reel,
				Reason: reason, Version: "t", OccurredAt: now, RecordedAt: now}); err != nil {
				return err
			}
			seq, err = tx.LastEvent()
			return err
		}))
		return seq
	}
	merged := func(id, task string) int64 {
		t.Helper()
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			one := r
			one.ID, one.Task, one.Status, one.Tree = id, task, nodes.RunCompleted, "/work/trees/"+id
			if err := tx.InsertRun(one); err != nil {
				return err
			}
			now := time.Now()
			for _, one := range [][2]string{{nodes.PullOpened, "https://example.invalid/pull/" + task}, {nodes.PullMerged, ""}} {
				if err := tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: e.Project.ID, Task: task, Run: id}, Type: one[0], Actor: journal.Reel,
					Reason: one[1], Version: "t", OccurredAt: now, RecordedAt: now}); err != nil {
					return err
				}
			}
			return nil
		}))
		return say(id, task, external.MessageAsks, external.MessageRecord{Text: "It is in", Place: &external.ChannelPlace{Channel: "C1", Name: "backend"}})
	}
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, ""))
	merged("r-a", "a")
	lone := merged("r-lone", "lone")
	got, _ := read(e, e.Get(at))
	if i := got.Items[0]; i.Message != "r-a" || i.Card || i.Last != "r-a" {
		t.Errorf("in the queue: %+v", i)
	}
	if len(got.Beside) != 1 || got.Beside[0].ID != "lone" || got.Beside[0].Message != "r-lone" || got.Beside[0].Last != "r-lone" {
		t.Errorf("beside it: %+v", got.Beside)
	}
	// The task is started again: its new run has no such question, and the message names the one that does.
	again, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	if got, _ = read(e, e.Get(at)); got.Items[0].Run != again.ID || got.Items[0].Message != "r-a" {
		t.Errorf("started again: %+v", got.Items[0])
	}
	say("r-lone", "lone", external.MessageSkipped, external.MessageRecord{Asks: lone})
	if got, _ = read(e, e.Get(at)); len(got.Beside) != 0 {
		t.Errorf("after the answer: %+v", got.Beside)
	}
}

func TestAMoveAndAStaleOne(t *testing.T) {
	e, at := project(t, "a", "b", "c")
	e.Serve(e.Deps())
	got, _ := read(e, e.Get(at))
	moved, refusal := send(e, at, "/change", map[string]any{"op": "move", "task": "c", "place": "before", "anchor": "a", "priority": 1, "revision": got.Revision})
	if refusal != "" || !slices.Equal(moved.order(), []string{"c 1", "a 3", "b 3"}) {
		t.Fatalf("%v %q", moved.order(), refusal)
	}
	var said []string
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(0, 100)
		for _, v := range events {
			if v.Type == "queue.changed" {
				said = append(said, v.Reason)
			}
		}
		return err
	}))
	if !slices.Equal(said, []string{"move c priority 1"}) {
		t.Errorf("the journal: %q", said)
	}
	// A page that read before that moves by the old order.
	after, refusal := send(e, at, "/change", map[string]any{"op": "move", "task": "b", "place": "top", "revision": got.Revision})
	if !strings.Contains(refusal, "changed elsewhere") || !slices.Equal(after.order(), moved.order()) || after.Revision != moved.Revision {
		t.Errorf("%v %q", after.order(), refusal)
	}
	for name, body := range map[string]map[string]any{
		"no revision":  {"op": "move", "task": "b", "place": "top"},
		"a removal":    {"op": "remove", "task": "b", "revision": after.Revision},
		"another edit": {"op": "absorb", "task": "b", "revision": after.Revision},
		"a priority":   {"op": "move", "task": "b", "place": "top", "priority": 9, "revision": after.Revision},
		"a gone task":  {"op": "move", "task": "nobody", "place": "top", "revision": after.Revision},
		"itself":       {"op": "move", "task": "b", "place": "before", "anchor": "b", "revision": after.Revision},
		"a place":      {"op": "move", "task": "b", "place": "middle", "revision": after.Revision},
	} {
		now, refusal := send(e, at, "/change", body)
		if name == "a gone task" && !strings.Contains(refusal, "not there any more") {
			t.Errorf("%s: %q", name, refusal)
		}
		if refusal == "" || strings.Contains(strings.ToLower(refusal), "jigformat") || strings.Contains(refusal, e.Project.Path) || !slices.Equal(now.order(), moved.order()) {
			t.Errorf("%s: %v %q", name, now.order(), refusal)
		}
	}
}

func TestAPauseAWaitAndTheirRefusals(t *testing.T) {
	e, at := project(t, "a", "b")
	e.Start("busy")
	e.Must(e.Engine.Enqueue(e.Ctx, e.Project.ID, "busy", 2))
	e.Serve(e.Deps())
	got, _ := read(e, e.Get(at))
	change := func(body map[string]any) string {
		t.Helper()
		body["revision"] = got.Revision
		var refusal string
		got, refusal = send(e, at, "/change", body)
		return refusal
	}
	for _, i := range got.Items {
		if i.ID == "busy" && (!i.Started || i.Run == "" || i.Mode != "manual") {
			t.Errorf("busy: %+v", i)
		}
	}
	if refusal := change(map[string]any{"op": "request", "task": "busy"}); !strings.Contains(refusal, "pause the run on its page") {
		t.Errorf("a pause of a run: %q", refusal)
	}
	if refusal := change(map[string]any{"op": "depend", "task": "b", "on": "a", "reason": " "}); !strings.Contains(refusal, "why it waits") {
		t.Errorf("no reason: %q", refusal)
	}
	if refusal := change(map[string]any{"op": "depend", "task": "b", "on": "a", "reason": "it needs a"}); refusal != "" {
		t.Fatal(refusal)
	}
	if refusal := change(map[string]any{"op": "depend", "task": "a", "on": "b", "reason": "r"}); !strings.Contains(refusal, "wait for each other") || strings.Contains(refusal, "jigformat") {
		t.Errorf("a circle: %q", refusal)
	}
	b := got.Items[slices.Index(got.order(), "b 3")]
	if len(b.Waits) != 1 || b.Waits[0].On != "task:a" || b.Waits[0].Ref != "task:b" || b.Waits[0].Reason != "it needs a" || b.Hold != "waiting" {
		t.Errorf("%+v", b)
	}
	if refusal := change(map[string]any{"op": "undepend", "task": "b", "on": "task:a"}); refusal != "" {
		t.Fatal(refusal)
	}
	if refusal := change(map[string]any{"op": "request", "task": "a"}); refusal != "" || !got.Items[slices.Index(got.order(), "a 3")].PauseAsked {
		t.Errorf("a pause: %q %+v", refusal, got.Items)
	}
	if refusal := change(map[string]any{"op": "request", "task": "a"}); !strings.Contains(refusal, "already") {
		t.Errorf("twice: %q", refusal)
	}
	if refusal := change(map[string]any{"op": "cancel", "task": "a"}); refusal != "" || got.Items[slices.Index(got.order(), "a 3")].PauseAsked {
		t.Errorf("a cancel: %q", refusal)
	}
}

func TestClearingTheFinishedTasks(t *testing.T) {
	e, at := project(t, "a", "done")
	state := file(e, "workspace", "tasks", "done", "state")
	b, err := os.ReadFile(state)
	e.Must(err)
	e.Must(os.WriteFile(state, []byte(strings.Replace(string(b), "status: active", "status: consolidated", 1)), 0o644))
	e.Serve(e.Deps())
	got, _ := read(e, e.Get(at))

	// A state nobody can read stops the prune, and the words name it.
	other := file(e, "workspace", "tasks", "a", "state")
	kept, err := os.ReadFile(other)
	e.Must(err)
	e.Must(os.Remove(other))
	e.Must(os.Symlink("state", other))
	now, refusal := send(e, at, "/prune", map[string]any{"revision": got.Revision})
	if !strings.Contains(refusal, ".ai/workspace/tasks/a/state") || strings.Contains(refusal, e.Project.Path) || len(now.Items) != 2 || now.Error != "" {
		t.Errorf("%q %+v", refusal, now)
	}
	e.Must(os.Remove(other))
	e.Must(os.WriteFile(other, kept, 0o644))

	now, refusal = send(e, at, "/prune", map[string]any{"revision": got.Revision})
	if refusal != "" || !slices.Equal(now.order(), []string{"a 3"}) {
		t.Errorf("%v %q", now.order(), refusal)
	}
	if _, refusal = send(e, at, "/prune", map[string]any{}); refusal == "" {
		t.Error("a prune with no revision")
	}
}

func TestAQueueThatCannotBeRead(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	queue := file(e, "runtime", "queue")
	e.Must(os.WriteFile(queue, []byte("# jig queue 2\n"), 0o644))
	page := e.Get(at)
	got, _ := read(e, page)
	if page.Status != 200 || !strings.Contains(got.Error, "cannot be read") || !strings.Contains(got.Error, "Update Reel") ||
		strings.Contains(got.Error, "jigformat") || len(got.Items) != 0 || !strings.Contains(string(page.Props["queue"]), `"items":[]`) {
		t.Errorf("%d %+v", page.Status, got)
	}
	e.Must(os.Remove(queue))
	e.Must(os.Symlink("queue", queue))
	got, _ = read(e, e.Get(at))
	if !strings.Contains(got.Error, ".ai/runtime/queue") || strings.Contains(got.Error, e.Project.Path) {
		t.Errorf("%q", got.Error)
	}
}

// watched calls after when a transaction that listed the projects, which the frame does, is over.
type watched struct {
	nodes.Store
	after func()
}

type listing struct {
	nodes.Tx
	listed *atomic.Bool
}

func (l listing) Projects() ([]nodes.Project, error) {
	l.listed.Store(true)
	return l.Tx.Projects()
}

func (w watched) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	var listed atomic.Bool
	err := w.Store.Read(ctx, func(tx nodes.Tx) error { return fn(listing{tx, &listed}) })
	if listed.Load() {
		w.after()
	}
	return err
}

// The queue is read after the frame, so that a change in between is on the page and not lost.
func TestTheQueueIsReadAfterTheFrame(t *testing.T) {
	e, at := project(t, "a", "b")
	var armed atomic.Bool
	deps := e.Deps()
	deps.Store = watched{e.Store, func() {
		if armed.Swap(false) {
			if err := e.Engine.ChangeQueue(e.Ctx, e.Project.ID, nodes.QueueChange{Op: "move", Ref: "b", Place: "top"}); err != nil {
				t.Error(strconv.Quote(err.Error()))
			}
		}
	}}
	e.Serve(deps)
	armed.Store(true)
	got, _ := read(e, e.Get(at))
	if armed.Load() || !slices.Equal(got.order(), []string{"b 3", "a 3"}) {
		t.Errorf("%v", got.order())
	}
}

// A project whose folder is gone has no empty queue: it has none that can be read.
func TestAFolderThatIsGoneIsNoEmptyQueue(t *testing.T) {
	e, at := project(t, "a")
	e.Serve(e.Deps())
	e.Must(os.RemoveAll(e.Project.Path))
	if s, _ := read(e, e.Get(at)); !strings.Contains(s.Error, e.Project.Path+" is not there") || len(s.Items) != 0 {
		t.Errorf("%q %+v", s.Error, s.Items)
	}
	e.Must(os.WriteFile(e.Project.Path, nil, 0o600))
	if s, _ := read(e, e.Get(at)); !strings.Contains(s.Error, "is not a folder any more") {
		t.Errorf("%q", s.Error)
	}
}
