package lead_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// talker is the agent that can also be talked with.
type talker struct {
	*agent
	// does is told of each step in the order it happens.
	does *steps

	mu       sync.Mutex
	talks    []executors.Talk
	talkErr  error
	closeErr error
	// left are the conversations whose state is still there, and discardErr what keeps one.
	left       []string
	discardErr map[string]error
	last       *spoken
	// all are the conversations in the order they began, memory is what each hands back and memoryErr
	// why it does not; said is what each ends with and cost what each says it cost.
	all       []*spoken
	memory    []byte
	memoryErr error
	// remembered is what Remember finds of a lost conversation; asked are the names it was asked about.
	remembered []byte
	// unfinished is the change of a tree at work, snapshots the requests for it.
	unfinished    []byte
	unfinishedErr error
	snapshots     []executors.Request
	// starting runs while a conversation starts.
	starting func(context.Context)
}

type steps struct {
	mu   sync.Mutex
	list []string
}

func (s *steps) add(step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, step)
}

func (s *steps) all() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

func (a *talker) Talk(ctx context.Context, t executors.Talk) (executors.Conversation, error) {
	if a.starting != nil {
		a.starting(ctx)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.talks = append(a.talks, t)
	if a.talkErr != nil {
		return nil, a.talkErr
	}
	a.last = &spoken{of: a, done: make(chan struct{}), memory: a.memory, memoryErr: a.memoryErr}
	a.all = append(a.all, a.last)
	return a.last, nil
}

func (a *talker) Left(context.Context) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.left), nil
}

func (a *talker) Remember(_ context.Context, name string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.does.add("remember " + name)
	return a.remembered, nil
}

func (a *talker) Unfinished(_ context.Context, req executors.Request) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.snapshots = append(a.snapshots, req)
	return a.unfinished, a.unfinishedErr
}

func (a *talker) Discard(_ context.Context, name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.does.add("discard " + name)
	return a.discardErr[name]
}

// spoken is one conversation of a talker.
type spoken struct {
	executors.Conversation
	of        *talker
	done      chan struct{}
	ends      sync.Once
	result    []byte
	err       error
	memory    []byte
	memoryErr error
	cost      float64
	priced    bool
}

// end is the agent ending by itself, or its result being taken.
func (c *spoken) end(result []byte) {
	c.ends.Do(func() {
		c.result = result
		close(c.done)
	})
}
func (c *spoken) Cost() (float64, bool)        { <-c.done; return c.cost, c.priced }
func (c *spoken) Spent() (float64, bool)       { return c.cost, c.priced }
func (c *spoken) Waits() bool                  { return false }
func (c *spoken) Topic() string                { return "" }
func (c *spoken) Paste([]byte) (string, error) { return "", nil }
func (c *spoken) Memory() ([]byte, error)      { <-c.done; return c.memory, c.memoryErr }

func (c *spoken) Done() <-chan struct{}   { return c.done }
func (c *spoken) Result() ([]byte, error) { return c.result, c.err }
func (c *spoken) Close(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.of.does.add("stop")
	c.end(nil)
	return c.of.closeErr
}

// removing tells the steps when a tree goes.
type removing struct {
	*trees
	does *steps
}

func (r removing) Remove(ctx context.Context, tree workspace.Tree) error {
	r.does.add("remove " + tree.Run)
	return r.trees.Remove(ctx, tree)
}

// stopping tells the steps what the sandbox was asked to stop, and fails for one name.
type stopping struct {
	*box
	does  *steps
	stays string
}

func (s stopping) Stop(_ context.Context, name string) error {
	s.does.add("kill " + name)
	if name == s.stays {
		return errors.New("one is left")
	}
	return nil
}

// refusing is the store of tasks that refuses a new one with a reason of the test's.
type refusing struct {
	nodes.Tasks
	with error
}

func (r refusing) Check(string, nodes.NewTask) error { return r.with }

type dialogs struct {
	*world
	talker *talker
	does   *steps
	talked int
}

func newDialogs(t *testing.T) (*dialogs, *lead.Leader) {
	d := &dialogs{world: newWorld(t), does: &steps{}}
	d.talker = &talker{agent: d.agent, does: d.does}
	l := d.leader(d.store)
	l.Runtimes["claude-code"] = d.talker
	l.Trees = removing{d.trees, d.does}
	l.Sandbox = stopping{box: d.box, does: d.does}
	return d, l
}

// journalled are the events of the project's dialogs, with their reasons.
func (d *dialogs) journalled() (out []string) {
	d.t.Helper()
	d.read(func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for _, e := range events {
			if strings.HasPrefix(e.Type, "dialog.") {
				if e.Project != d.project {
					d.t.Errorf("%s of the project %q", e.Type, e.Project)
				}
				out = append(out, strings.TrimSpace(e.Type+" "+e.Reason))
			}
		}
		return err
	})
	return out
}

// talk asks the running leader for a conversation.
func (d *dialogs) talk(l *lead.Leader) (executors.Conversation, error) {
	d.talked++
	return l.Talk(d.ctx, d.project, fmt.Sprintf("dialog-T%d", d.talked), "", "Title: a filter\n", false)
}

func TestADialogWaitsForTheStartUpSweep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		// A dialog's tree made before the sweep would be taken for one an earlier daemon left.
		sweeping := make(chan struct{})
		l.Sandbox = stopping{box: d.box, does: d.does}
		l.Trees = held{removing{d.trees, d.does}, sweeping}
		early := func(when string) {
			if c, err := d.talk(l); c != nil || err == nil || !strings.Contains(err.Error(), "still starting") {
				t.Errorf("%s: %v", when, err)
			}
		}
		early("before the daemon runs")
		stop := run(d.world, l)
		defer stop()
		synctest.Wait()
		early("during the sweep")
		if made := d.trees.made(); len(made) != 0 {
			t.Errorf("made %q", made)
		}
		close(sweeping)
		settle()
		if _, err := d.talk(l); err != nil {
			t.Error(err)
		}
	})
}

// held does not list its trees until it is let.
type held struct {
	removing
	until chan struct{}
}

func (h held) List(ctx context.Context) ([]workspace.Tree, error) {
	<-h.until
	return h.removing.List(ctx)
}

func TestADialog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()

		c, err := d.talk(l)
		if err != nil {
			t.Fatal(err)
		}
		made := d.trees.made()
		if len(made) != 1 || !strings.HasPrefix(made[0], "/work/trees/dialog-") || d.trees.from[0] != head || d.trees.repos[0] != root {
			t.Fatalf("made %q from %q", made, d.trees.from)
		}
		talk := d.talker.talks[0]
		classify := d.source.Proc.Unclassed.Stages[0].Executor
		if talk.Executor != classify || talk.Tree != made[0] || "/work/trees/"+talk.Attempt != made[0] ||
			!reflect.DeepEqual(talk.Files, []executors.File{{Name: "1-opening.md", Content: []byte("Title: a filter\n")}}) ||
			talk.Result != "brief.json" || talk.Keep || talk.Memory != nil || talk.Patch != nil || string(talk.Instruction) != string(process.Dialog()) {
			t.Errorf("told %+v", talk)
		}
		if got := d.journalled(); !slices.Equal(got, []string{"dialog.started"}) {
			t.Errorf("journalled %q", got)
		}
		// The final cleaning is not the caller's to cancel.
		gone, cancel := context.WithCancel(d.ctx)
		cancel()
		if err := errors.Join(c.Close(gone), c.Close(d.ctx)); err != nil {
			t.Error(err)
		}
		if got, want := d.does.all(), []string{"stop", "remove " + talk.Attempt}; !slices.Equal(got, want) {
			t.Errorf("did %q, want %q", got, want)
		}
		if got := d.journalled(); !slices.Equal(got, []string{"dialog.started", "dialog.ended closed"}) {
			t.Errorf("journalled %q", got)
		}
		d.read(func(tx nodes.Tx) error {
			runs, err := tx.Runs(nodes.RunFilter{})
			if len(runs) != 0 {
				t.Errorf("a run was made: %v", runs)
			}
			return err
		})
	})
}

func TestHowADialogEndedIsJournalled(t *testing.T) {
	for name, tt := range map[string]struct {
		result []byte
		err    error
		want   string
	}{
		"a brief":     {[]byte(`{"title":"secret plans"}`), nil, "brief written"},
		"no brief":    {nil, nil, "ended without a brief"},
		"a bad brief": {nil, errors.New("secret plans"), "brief not taken"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newDialogs(t)
				defer run(d.world, l)()
				settle()
				c, err := d.talk(l)
				if err != nil {
					t.Fatal(err)
				}
				d.talker.last.err = tt.err
				d.talker.last.end(tt.result)
				if err := c.Close(d.ctx); err != nil {
					t.Error(err)
				}
				// Nothing of what was said.
				if got := d.journalled(); !slices.Equal(got, []string{"dialog.started", "dialog.ended " + tt.want}) {
					t.Errorf("journalled %q", got)
				}
			})
		})
	}
}

// What the form holds becomes a file the agent reads, so a key in it stops the start, as it stops
// the creation of the task.
func TestAKeyInTheOpeningStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()
		_, err := l.Talk(d.ctx, d.project, "dialog-K", "", "What and why:\n\nthe key is AKIAABCDEFGHIJKLMNOP", false)
		if err == nil || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "AKIA") {
			t.Errorf("the refusal is %v", err)
		}
		if made := d.trees.made(); len(made) != 0 || len(d.talker.talks) != 0 {
			t.Errorf("made %q, talks %d", made, len(d.talker.talks))
		}
	})
}

func TestADialogWhoseStopIsNotProvenKeepsItsTree(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		defer run(d.world, l)()
		settle()
		c, err := d.talk(l)
		if err != nil {
			t.Fatal(err)
		}
		d.talker.closeErr = workspace.ErrAlive
		if err := c.Close(d.ctx); !errors.Is(err, workspace.ErrAlive) {
			t.Error(err)
		}
		if got := d.trees.gone(); len(got) != 0 {
			t.Errorf("removed %q", got)
		}
		// The journal says so, once.
		_ = c.Close(d.ctx)
		if got := d.journalled(); !slices.Equal(got, []string{"dialog.started", "dialog.ended not cleaned up"}) {
			t.Errorf("journalled %q", got)
		}
	})
}

func TestADialogThatDoesNotStart(t *testing.T) {
	for name, tt := range map[string]struct {
		err     error
		removed int
	}{
		"nothing runs":        {errors.New("no token is saved"), 1},
		"something may still": {workspace.ErrAlive, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newDialogs(t)
				defer run(d.world, l)()
				settle()
				d.talker.talkErr = tt.err
				if c, err := d.talk(l); c != nil || !errors.Is(err, tt.err) {
					t.Error(err)
				}
				if got := d.trees.gone(); len(got) != tt.removed {
					t.Errorf("removed %q", got)
				}
				if got := d.journalled(); len(got) != 0 {
					t.Errorf("journalled %q", got)
				}
			})
		})
	}
}

func TestADialogNeedsARuntimeThatCanTalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		l.Runtimes["claude-code"] = d.agent
		defer run(d.world, l)()
		settle()
		if c, err := d.talk(l); c != nil || err == nil || !strings.Contains(err.Error(), "claude-code") {
			t.Error(err)
		}
		if made := d.trees.made(); len(made) != 0 {
			t.Errorf("made %q", made)
		}
	})
}

// Only what the agent can mend holds the conversation: a taken id is the person's to change in the
// form.
func TestTheBriefOfADialogIsChecked(t *testing.T) {
	const secret = `{"title":"t","goal":"the key is AKIAABCDEFGHIJKLMNOP"}`
	for name, tt := range map[string]struct {
		content string
		refusal error
		taken   bool
	}{
		"good":                {`{"title":"t","goal":"g"}`, nil, true},
		"a taken id":          {`{"title":"t","id":"a","goal":"g"}`, nodes.ErrTaskExists, true},
		"an odd id":           {`{"title":"t","id":"A B","goal":"g"}`, nodes.ErrInvalidID, true},
		"the queue's refusal": {`{"title":"t","goal":"g"}`, errors.Join(nodes.ErrRefused, nodes.ErrTaskExists), true},
		"no goal for Jig":     {`{"title":"t","goal":"g"}`, errors.Join(nodes.ErrInvalidID, nodes.ErrNoGoal), false},
		"a refused title":     {`{"title":"t","goal":"g"}`, errors.Join(nodes.ErrTaskExists, nodes.ErrInvalidTask), false},
		"no brief at all":     {`{"title":"t"}`, nil, false},
		"a secret":            {secret, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newDialogs(t)
				l.Engine.Tasks = refusing{d.tasks, tt.refusal}
				defer run(d.world, l)()
				settle()
				if _, err := d.talk(l); err != nil {
					t.Fatal(err)
				}
				err := d.talker.talks[0].Check(d.ctx, []byte(tt.content))
				if (err == nil) != tt.taken {
					t.Errorf("taken: %v", err)
				}
				if err != nil && strings.Contains(err.Error(), "AKIA") {
					t.Errorf("the reason quotes the key: %v", err)
				}
			})
		})
	}
}

// The clean of the trees of runs never takes a dialog's: its tree goes only after a proven stop,
// which this clean does not ask for.
func TestTheCleanOfTreesLeavesDialogsAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		d.box.check = errors.New("sandbox-exec is not there")
		d.trees.list = []workspace.Tree{{Run: "dialog-A", Path: "/work/trees/dialog-A"}, {Run: "orphan", Path: "/work/trees/orphan"}}
		d.talker.left = []string{"dialog-A", "dialog-B"}
		defer run(d.world, l)()
		settle()
		// With no sandbox that works nothing is proved, so nothing of a dialog is touched.
		if got, want := d.does.all(), []string{"remove orphan"}; !slices.Equal(got, want) {
			t.Errorf("did %q, want %q", got, want)
		}
	})
}

func TestWhatADaemonLeftOfDialogsIsCleanedAtAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newDialogs(t)
		tree := func(name string) workspace.Tree { return workspace.Tree{Run: name, Path: "/work/trees/" + name} }
		d.trees.list = []workspace.Tree{tree("dialog-A"), tree("dialog-ALIVE"), tree("dialog-KEPT")}
		// One has a state directory and no tree, one a tree and no state.
		d.talker.left = []string{"dialog-ALIVE", "dialog-KEPT", "dialog-STATE"}
		d.talker.discardErr = map[string]error{"dialog-KEPT": errors.New("the disk is read-only")}
		l.Sandbox = stopping{box: d.box, does: d.does, stays: "dialog-ALIVE"}
		defer run(d.world, l)()
		settle()

		of := func(name string) (out []string) {
			for _, step := range d.does.all() {
				if verb, who, _ := strings.Cut(step, " "); who == name {
					out = append(out, verb)
				}
			}
			return out
		}
		for name, want := range map[string][]string{
			// Stopped, then its state, then its tree.
			"dialog-A":     {"kill", "discard", "remove"},
			"dialog-STATE": {"kill", "discard"},
			// A stop that is not proven keeps both, and so does a state that stays.
			"dialog-ALIVE": {"kill"},
			"dialog-KEPT":  {"kill", "discard"},
		} {
			if got := of(name); !slices.Equal(got, want) {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
		}
	})
}
