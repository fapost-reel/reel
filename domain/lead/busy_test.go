package lead_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// inTheWay is what the engine of a leader says would be cut off now.
func (w *world) inTheWay(e *nodes.Engine) (out []nodes.Work) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { out, err = e.InTheWay(tx); return err })
	return out
}

// kinds are those of the list, without the runs when they are not what is asked about.
func kinds(list []nodes.Work, but ...nodes.WorkKind) (out []nodes.WorkKind) {
	for _, w := range list {
		if !slices.Contains(but, w.Kind) {
			out = append(out, w.Kind)
		}
	}
	return out
}

// A run that runs is in the way, with its task and stage. One that waits for a person, is paused,
// ready or over is not.
func TestARunningRunIsInTheWay(t *testing.T) {
	w := newWorld(t)
	r := w.auto("a", nodes.Free)
	e := w.engine(w.store)
	got := w.inTheWay(e)
	if len(got) != 1 || got[0].Kind != nodes.WorkRun || got[0].Task != "a" || got[0].Run != r.ID ||
		got[0].Project != w.project || got[0].Stage != w.nodesOf(r.ID)[0].Stage || got[0].Since.IsZero() {
		t.Fatalf("%+v", got)
	}
	for _, status := range []nodes.RunStatus{nodes.RunWaiting, nodes.RunReady, nodes.RunCompleted, nodes.RunFailed, nodes.RunCancelled} {
		w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
			r.Status = status
			return tx.UpdateRun(r)
		}))
		if got := w.inTheWay(e); len(got) != 0 {
			t.Errorf("%s: %+v", status, got)
		}
	}
}

// While Reel waits to switch no stage begins, so a run between its stages is in the way of nothing.
func TestARunBetweenStagesIsNotInTheWayWhileReelWaits(t *testing.T) {
	w := newWorld(t)
	w.auto("a", nodes.Free)
	e := w.engine(w.store)
	e.Drain(switching)
	if got := w.inTheWay(e); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAScriptAfterAMergeIsInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		a.runner.hold = true
		l := a.scripting()
		stop := run(a.world, l)
		defer stop()
		r := a.landed("a")
		settle()
		got := a.inTheWay(l.Engine)
		if len(got) != 1 || got[0].Kind != nodes.WorkScript || got[0].Run != r.ID || got[0].Task != "a" ||
			got[0].Project != a.project || got[0].What != announce {
			t.Fatalf("%+v", got)
		}
		a.runner.mu.Lock()
		for _, p := range a.runner.procs {
			p.end(0)
		}
		a.runner.mu.Unlock()
		settle()
		if got := a.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("after its end: %+v", got)
		}
	})
}

func TestADialogIsInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()
		c, err := d.talk(l)
		d.must(err)
		got := d.inTheWay(l.Engine)
		if len(got) != 1 || got[0].Kind != nodes.WorkDialog || got[0].Project != d.project || got[0].Since.IsZero() {
			t.Fatalf("%+v", got)
		}
		d.must(c.Close(d.ctx))
		if got := d.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("after its close: %+v", got)
		}
	})
}

// A dialog that could not begin holds nothing.
func TestADialogThatDidNotStartIsNotInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()
		l.Trees = broken{removing{d.trees, d.does}}
		if _, err := d.talk(l); err == nil {
			t.Fatal("it started")
		}
		if got := d.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("%+v", got)
		}
	})
}

type broken struct{ workspace.Trees }

func (broken) Create(context.Context, string, string, string, string, []string) (workspace.Tree, error) {
	return workspace.Tree{}, context.DeadlineExceeded
}

// seen takes down what is in the way at the moment the outside is asked to do something.
type seen struct {
	mu   sync.Mutex
	at   map[string][]nodes.Work
	list func() []nodes.Work
}

func (s *seen) note(step string) {
	list := s.list()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.at[step] = list
}

func (s *seen) of(step string) []nodes.Work {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at[step]
}

type watchedOutbox struct {
	lead.Outbox
	seen *seen
}

func (o watchedOutbox) State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error) {
	o.seen.note("state")
	return o.Outbox.State(ctx, root, account, pull, required)
}

func (o watchedOutbox) Merge(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) error {
	o.seen.note("merge")
	return o.Outbox.Merge(ctx, root, account, pull, required)
}

func (o watchedOutbox) Update(ctx context.Context, root, account string, pull artifacts.PullRequestContent, into, base string,
	record func(commit, base string, held bool) error) error {
	o.seen.note("update")
	return o.Outbox.Update(ctx, root, account, pull, into, base, record)
}

type watchedPublisher struct {
	lead.Publisher
	seen *seen
}

func (p watchedPublisher) Push(ctx context.Context, root, account, branch string, c nodes.Commit, sha string, may func() error) error {
	p.seen.note("push")
	return p.Publisher.Push(ctx, root, account, branch, c, sha, may)
}

func (p watchedPublisher) MergeUnchecked(ctx context.Context, root, account string, pull artifacts.PullRequestContent) error {
	p.seen.note("merge")
	return p.Publisher.MergeUnchecked(ctx, root, account, pull)
}

func (w *world) overheard(l *lead.Leader) *seen {
	s := &seen{at: map[string][]nodes.Work{}, list: func() []nodes.Work { return w.inTheWay(l.Engine) }}
	l.Outbox = watchedOutbox{l.Outbox, s}
	return s
}

// The merge of a run that has ended is in the way while the forge is asked to merge, and the wait
// for CI before it is not.
func TestAMergeIsInTheWayAndTheWaitForItIsNot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.outbox.set(green)
		r := w.auto("a", nodes.Free)
		l := w.leader(w.store)
		s := w.overheard(l)
		stop := run(w, l)
		defer stop()
		settle()
		if got := s.of("merge"); len(got) != 1 || got[0].Kind != nodes.WorkMerge || got[0].Run != r.ID || got[0].Task != "a" {
			t.Fatalf("while merging: %+v", got)
		}
		if got := s.of("state"); len(got) != 0 {
			t.Errorf("while the forge is asked: %+v", got)
		}
		if got := w.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("after it: %+v", got)
		}
	})
}

func TestABranchUpdateIsInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.set(func(o *outbox) { o.state.Passed, o.state.Behind = 1, true })
		r := w.auto("a", nodes.Free)
		l := w.leader(w.store)
		s := w.overheard(l)
		stop := run(w, l)
		defer stop()
		w.until("updated", pushed(updated))
		settle()
		if got := s.of("update"); len(got) != 1 || got[0].Kind != nodes.WorkUpdate || got[0].Run != r.ID {
			t.Errorf("%+v", got)
		}
		// The update is done and its checks are waited for.
		if got := w.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("after it: %+v", got)
		}
	})
}

func TestASendOfTheTeamsFileIsInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.reach(reach.Merge)
		l := w.publisherLeader()
		s := w.overheard(l)
		l.Publisher = watchedPublisher{l.Publisher, s}
		stop := run(w.world, l)
		defer stop()
		_, err := w.send()
		w.must(err)
		settle()
		for step, kind := range map[string]nodes.WorkKind{"push": nodes.WorkSend, "merge": nodes.WorkMerge} {
			got := s.of(step)
			if !slices.Equal(kinds(got), []nodes.WorkKind{kind}) || got[0].Project != w.project || !strings.Contains(got[0].What, "team") {
				t.Errorf("%s: %+v", step, got)
			}
		}
		if got := w.inTheWay(l.Engine); len(got) != 0 {
			t.Errorf("after it: %+v", got)
		}
	})
}

// A conversation about a step is in the way of a stop until its end is written, and one that could
// not begin holds nothing.
func TestAConversationAboutAStepIsInTheWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		release := d.gate("analyze")
		r := d.auto("a", nodes.Free)
		defer run(d.world, l)()
		defer release()
		settle()
		trees := l.Trees
		l.Trees = broken{removing{d.trees, d.does}}
		if _, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "analyze").ID, "dialog-none", false); err == nil {
			t.Fatal("it started")
		}
		l.Trees = trees
		if got := kinds(d.inTheWay(l.Engine), nodes.WorkRun); len(got) != 0 {
			t.Errorf("after a start that failed: %v", got)
		}
		c, _ := d.discuss(l, r.ID, "analyze")
		talks := slices.DeleteFunc(d.inTheWay(l.Engine), func(w nodes.Work) bool { return w.Kind != nodes.WorkDialog })
		if len(talks) != 1 || talks[0].Run != r.ID || talks[0].Task != "a" || talks[0].Project != d.project {
			t.Errorf("%+v", talks)
		}
		d.must(c.Close(d.ctx))
		if got := kinds(d.inTheWay(l.Engine), nodes.WorkRun); len(got) != 0 {
			t.Errorf("after its close: %v", got)
		}
	})
}
