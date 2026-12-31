package lead_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// newTalks is a daemon whose steps can be talked about.
func newTalks(t *testing.T) (*dialogs, *lead.Leader) {
	d, l := newDialogs(t)
	l.Data = t.TempDir()
	l.Engine.Talking = l.Talking
	return d, l
}

// gate keeps the attempts of a stage from ending until it is let.
func (d *dialogs) gate(stage string) (release func()) {
	let := make(chan struct{})
	d.agent.ended = func(req executors.Request) {
		if req.Stage == stage {
			<-let
		}
	}
	var once atomic.Bool
	release = func() {
		if once.CompareAndSwap(false, true) {
			close(let)
		}
	}
	// A stopped attempt ends too.
	d.agent.cancelled = func(executors.Request) { release() }
	return release
}

func (d *dialogs) node(run, stage string) (found nodes.Node) {
	d.t.Helper()
	for _, n := range d.nodesOf(run) {
		if n.Stage == stage {
			found = n
		}
	}
	if found.ID == "" {
		d.t.Fatalf("no node of %s: %s", stage, d.state(run))
	}
	return found
}

func (d *dialogs) talkOf(run string) (t nodes.Talk) {
	d.t.Helper()
	d.read(func(tx nodes.Tx) (err error) { t, err = nodes.TalkOf(tx, run); return err })
	return t
}

// discuss opens a conversation about the newest node of the stage, as the socket of a ticket does.
func (d *dialogs) discuss(l *lead.Leader, run, stage string) (executors.Conversation, string) {
	d.t.Helper()
	d.talked++
	name := "dialog-S" + string(rune('a'+d.talked))
	c, err := l.Discuss(d.ctx, run, d.node(run, stage).ID, name, false)
	if err != nil {
		d.t.Fatal(err)
	}
	return c, name
}

// heard is what the conversation that began last was told.
func (d *dialogs) heard() executors.Talk {
	d.talker.mu.Lock()
	defer d.talker.mu.Unlock()
	return d.talker.talks[len(d.talker.talks)-1]
}

func file(t executors.Talk, part string) string {
	var all []string
	for _, f := range t.Files {
		if strings.Contains(f.Name, part) {
			all = append(all, string(f.Content))
		}
	}
	return strings.Join(all, "\n")
}

func TestNothingBeginsWhileAPersonTalks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		release := d.gate("analyze")
		d.talker.unfinished = []byte("half done")
		r := d.auto("a", nodes.Free)
		defer run(d.world, l)()
		defer release()
		settle()

		c, name := d.discuss(l, r.ID, "analyze")
		talk := d.heard()
		if talk.Attempt != name || talk.Result != "agreement.json" || string(talk.Instruction) != string(process.Discuss()) ||
			talk.Executor != d.node(r.ID, "analyze").Executor || string(talk.Patch) != "half done" || !talk.Keep {
			t.Errorf("told %+v", talk)
		}
		// The snapshot is taken under the conversation's name: under the attempt's it would stop the stage.
		if s := d.talker.snapshots; len(s) != 1 || s[0].Attempt != name || s[0].Tree != r.Tree || s[0].BaseCommit != r.BaseCommit {
			t.Errorf("snapshot %+v", s)
		}
		if about := file(talk, "about"); !strings.Contains(about, "analyze") || !strings.Contains(about, "unfinished") {
			t.Errorf("about: %q", about)
		}
		if file(talk, "brief") == "" || file(talk, "instruction") == "" || file(talk, "journal") == "" {
			t.Errorf("files %v", talk.Files)
		}
		// The runtime starts nothing for a name it does not take, or one said twice.
		plain, seen := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`), map[string]bool{}
		for _, f := range talk.Files {
			if !plain.MatchString(f.Name) || seen[f.Name] {
				t.Errorf("a file is named %q", f.Name)
			}
			seen[f.Name] = true
		}
		if !l.Talking(r.ID) {
			t.Error("nobody talks")
		}
		if _, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "analyze").ID, "dialog-other", false); err == nil {
			t.Error("a second conversation began")
		}
		release()
		settle()
		if got := d.run(r.ID); got.Need != nodes.NeedDiscussed || !slices.Equal(d.agent.stages(), []string{"analyze"}) {
			t.Fatal(d.state(r.ID))
		}
		if err := l.EndTalk(d.ctx, r.ID, name); err != nil {
			t.Fatal(err)
		}
		if l.Talking(r.ID) || d.talkOf(r.ID).End != nodes.TalkDone {
			t.Errorf("%+v", d.talkOf(r.ID))
		}
		// The socket closes it once more, and nothing more is written.
		if err := c.Close(d.ctx); err != nil {
			t.Error(err)
		}
		settle()
		if d.run(r.ID).Status != nodes.RunCompleted {
			t.Fatal(d.state(r.ID))
		}
		if !slices.Contains(d.trees.gone(), talk.Tree) {
			t.Errorf("the copy stays: %v", d.trees.gone())
		}
		// A finished stage is asked about with the change as of it.
		c, _ = d.discuss(l, r.ID, "implement")
		if talk := d.heard(); string(talk.Patch) != "patch of change" || talk.Result != "" || len(d.talker.snapshots) != 1 {
			t.Errorf("told %+v", talk)
		}
		d.must(c.Close(d.ctx))
		// Ship has no agent: that of the stage that wrote the change speaks for it.
		d.discuss(l, r.ID, "ship")
		if talk := d.heard(); talk.Executor != d.node(r.ID, "implement").Executor {
			t.Errorf("ship speaks as %+v", talk.Executor)
		}
	})
}

func TestAKilledDaemonEndsTheTalk(t *testing.T) {
	for name, works := range map[string]bool{"a sandbox that works": true, "one that does not": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newTalks(t)
				d.unasked()
				release := d.gate("analyze")
				t.Cleanup(release)
				r := d.manual("a")
				stop := run(d.world, l)
				settle()
				_, talk := d.discuss(l, r.ID, "analyze")
				release()
				settle()
				// The daemon dies: nobody closes the conversation.
				stop()

				d.talker.left = []string{talk}
				d.talker.remembered = []byte("what was said")
				d.trees.list = append(d.trees.list, treeOf(talk))
				if !works {
					d.box.check = errors.New("sandbox-exec is not there")
				}
				next := d.leader(d.store)
				next.Runtimes["claude-code"], next.Trees, next.Data = d.talker, l.Trees, l.Data
				next.Sandbox = l.Sandbox
				next.Engine.Talking = next.Talking
				before := len(d.does.all())
				defer run(d.world, next)()
				settle()

				if got := d.talkOf(r.ID); got.End != nodes.TalkBroke {
					t.Fatalf("%+v", got)
				}
				var open []nodes.OpenTalk
				d.read(func(tx nodes.Tx) (err error) { open, err = nodes.OpenTalks(tx); return err })
				if len(open) != 0 {
					t.Errorf("still open: %+v", open)
				}
				did := d.does.all()[before:]
				if !works {
					if len(did) != 0 {
						t.Errorf("did %q", did)
					}
				} else if want := []string{"kill " + talk, "remember " + talk, "discard " + talk, "remove " + talk}; !slices.Equal(did, want) {
					t.Errorf("did %q, want %q", did, want)
				}
				if got := next.Continues(d.ctx, d.project, "a"); got != works {
					t.Errorf("continues: %v", got)
				}
				// The person goes on.
				if err := next.Engine.LeaveTalk(d.ctx, r.ID); err != nil {
					t.Fatal(err)
				}
				settle()
				if d.run(r.ID).Status != nodes.RunCompleted {
					t.Fatal(d.state(r.ID))
				}
			})
		})
	}
}

func TestAMergeWaitsForTheTalk(t *testing.T) {
	merged := func(d *dialogs) int {
		var n int
		d.outbox.set(func(o *outbox) { n = len(o.merged) })
		return n
	}
	// sent is a run whose pull request waits for its checks.
	sent := func(t *testing.T) (*dialogs, *lead.Leader, nodes.Run, func()) {
		d, l := newTalks(t)
		d.reach(reach.Merge)
		d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := d.auto("a", nodes.Free)
		stop := run(d.world, l)
		time.Sleep(time.Minute)
		synctest.Wait()
		if d.run(r.ID).Status != nodes.RunCompleted {
			t.Fatal(d.state(r.ID))
		}
		return d, l, r, stop
	}
	for name, deliberate := range map[string]bool{"ended": true, "broken off": false} {
		t.Run("a finished run, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, r, stop := sent(t)
				defer stop()
				c, talk := d.discuss(l, r.ID, "implement")
				d.outbox.set(green)
				settle()
				if merged(d) != 0 {
					t.Fatalf("merged under a conversation: %+v", d.events(r.ID, "pull."))
				}
				if deliberate {
					d.must(l.EndTalk(d.ctx, r.ID, talk))
				} else {
					d.must(c.Close(d.ctx))
				}
				settle()
				if deliberate {
					if merged(d) != 1 || len(d.events(r.ID, lead.PullMerged)) != 1 {
						t.Errorf("the wait did not begin anew: %+v", d.events(r.ID, "pull."))
					}
				} else if left := d.events(r.ID, lead.PullLeft); merged(d) != 0 || len(left) != 1 || len(d.events(r.ID, nodes.PullAgain)) != 0 {
					t.Errorf("not left open: %+v", d.events(r.ID, "pull."))
				}
			})
		})
	}
	// The first conversation ends before the loop of merges has seen its hold, and another begins.
	for name, end := range map[string]struct {
		how    func(*dialogs, *lead.Leader, string, string, executors.Conversation)
		merges int
	}{
		"ended": {func(d *dialogs, l *lead.Leader, run, talk string, _ executors.Conversation) {
			d.must(l.EndTalk(d.ctx, run, talk))
		}, 1},
		"broken off": {func(d *dialogs, _ *lead.Leader, _, _ string, c executors.Conversation) { d.must(c.Close(d.ctx)) }, 0},
	} {
		t.Run("another conversation at once, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l, r, stop := sent(t)
				defer stop()
				_, first := d.discuss(l, r.ID, "implement")
				d.outbox.set(green)
				d.must(l.EndTalk(d.ctx, r.ID, first))
				c, second := d.discuss(l, r.ID, "implement")
				settle()
				if merged(d) != 0 {
					t.Fatalf("merged under a conversation: %+v", d.events(r.ID, "pull."))
				}
				end.how(d, l, r.ID, second, c)
				settle()
				if merged(d) != end.merges {
					t.Errorf("merged %d times: %+v", merged(d), d.events(r.ID, "pull."))
				}
			})
		})
	}
	t.Run("one that does not start after one that broke off", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(green)
			release := d.gate("ship")
			r := d.auto("a", nodes.Free)
			defer run(d.world, l)()
			defer release()
			settle()
			c, _ := d.discuss(l, r.ID, "implement")
			d.must(c.Close(d.ctx))
			d.talker.starting = func(context.Context) { release(); settle() }
			d.talker.talkErr = errors.New("no token is saved")
			if _, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "implement").ID, "dialog-X", false); !errors.Is(err, d.talker.talkErr) {
				t.Fatal(err)
			}
			settle()
			if d.run(r.ID).Status != nodes.RunCompleted || merged(d) != 0 {
				t.Errorf("%s %+v", d.state(r.ID), d.events(r.ID, "pull."))
			}
		})
	})
	t.Run("what a person held stays held", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, r, stop := sent(t)
			defer stop()
			d.must(l.Engine.HoldMerge(d.ctx, r.ID, "not today"))
			_, talk := d.discuss(l, r.ID, "implement")
			d.outbox.set(green)
			d.must(l.EndTalk(d.ctx, r.ID, talk))
			settle()
			if merged(d) != 0 || len(d.events(r.ID, nodes.PullAgain)) != 0 {
				t.Errorf("%+v", d.events(r.ID, "pull."))
			}
		})
	})
	t.Run("the run finishes while talking", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(green)
			release := d.gate("verify")
			r := d.auto("a", nodes.Free)
			defer run(d.world, l)()
			defer release()
			settle()
			_, talk := d.discuss(l, r.ID, "verify")
			release()
			settle()
			// The run goes no further than the talk lets it.
			if d.run(r.ID).Need != nodes.NeedDiscussed || merged(d) != 0 {
				t.Fatal(d.state(r.ID))
			}
			d.must(l.EndTalk(d.ctx, r.ID, talk))
			settle()
			if d.run(r.ID).Status != nodes.RunCompleted || merged(d) != 1 {
				t.Errorf("%s %+v", d.state(r.ID), d.events(r.ID, "pull."))
			}
		})
	})
	t.Run("talked about while the last stage works", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(green)
			release := d.gate("ship")
			r := d.auto("a", nodes.Free)
			defer run(d.world, l)()
			defer release()
			settle()
			_, talk := d.discuss(l, r.ID, "implement")
			release()
			settle()
			if d.run(r.ID).Status != nodes.RunCompleted || merged(d) != 0 {
				t.Fatal(d.state(r.ID))
			}
			d.must(l.EndTalk(d.ctx, r.ID, talk))
			settle()
			if merged(d) != 1 {
				t.Errorf("%+v", d.events(r.ID, "pull."))
			}
		})
	})
}

// interrupted calls next once after a write.
type interrupted struct {
	nodes.Store
	next func()
}

func (a *interrupted) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	err := a.Store.Write(ctx, fn)
	if next := a.next; next != nil {
		a.next = nil
		next()
	}
	return err
}

// A conversation begins only once the end of the one before is written and settled, however long the
// store takes: a merge or a run held for the second never goes on the word of the first.
func TestTheNextTalkWaitsForTheEndOfTheLast(t *testing.T) {
	type begun struct {
		c   executors.Conversation
		err error
	}
	next := func(d *dialogs, l *lead.Leader, run, stage string) chan begun {
		node, got := d.node(run, stage).ID, make(chan begun, 1)
		go func() {
			c, err := l.Discuss(d.ctx, run, node, "dialog-NEXT", false)
			got <- begun{c, err}
		}()
		return got
	}
	for _, failing := range []bool{false, true} {
		t.Run("a merge, the store failing "+fmt.Sprint(failing), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newTalks(t)
				d.reach(reach.Merge)
				d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
				hook := &interrupted{Store: d.store}
				store := &full{Store: hook}
				l.Engine.Store = store
				r := d.auto("a", nodes.Free)
				defer run(d.world, l)()
				time.Sleep(time.Minute)
				synctest.Wait()
				_, first := d.discuss(l, r.ID, "implement")
				d.outbox.set(green)
				var second chan begun
				if failing {
					store.full.Store(true)
					done := make(chan error, 1)
					go func() { done <- l.EndTalk(d.ctx, r.ID, first) }()
					synctest.Wait()
					store.full.Store(false)
					second = next(d, l, r.ID, "implement")
					d.must(<-done)
				} else {
					hook.next = func() { second = next(d, l, r.ID, "implement") }
					d.must(l.EndTalk(d.ctx, r.ID, first))
				}
				got := <-second
				d.must(got.err)
				settle()
				d.must(got.c.Close(d.ctx))
				settle()
				var merged int
				d.outbox.set(func(o *outbox) { merged = len(o.merged) })
				if merged != 0 || d.talkOf(r.ID).End != nodes.TalkBroke {
					t.Errorf("merged %d times: %+v", merged, d.events(r.ID, "pull."))
				}
			})
		})
	}
	for _, starts := range []bool{true, false} {
		t.Run("a run, the next starts "+fmt.Sprint(starts), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, l := newTalks(t)
				d.unasked()
				release := d.gate("analyze")
				store := &full{Store: d.store}
				l.Engine.Store = store
				r := d.manual("a")
				defer run(d.world, l)()
				defer release()
				settle()
				c, _ := d.discuss(l, r.ID, "analyze")
				release()
				settle()
				store.full.Store(true)
				done := make(chan error, 1)
				go func() { done <- c.Close(d.ctx) }()
				synctest.Wait()
				store.full.Store(false)
				if !starts {
					d.talker.talkErr = errors.New("no token is saved")
				}
				got := <-next(d, l, r.ID, "analyze")
				if (got.err == nil) != starts {
					t.Fatal(got.err)
				}
				if starts {
					d.must(got.c.Close(d.ctx))
				}
				d.must(<-done)
				settle()
				if d.run(r.ID).Need != nodes.NeedDiscussed {
					t.Errorf("went on: %s", d.state(r.ID))
				}
			})
		})
	}
}

// failing refuses one write, the nth from when it is armed.
type failing struct {
	nodes.Store
	at     atomic.Int32
	during func()
}

func (f *failing) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if f.at.Load() > 0 && f.at.Add(-1) == 0 {
		if f.during != nil {
			f.during()
		}
		return errors.New("the store does not answer")
	}
	return f.Store.Write(ctx, fn)
}

// A conversation whose start cannot be written hands the merge it took over back before another may
// begin, and one whose hold of the merge cannot be written does not begin.
func TestAStartThatCannotBeWritten(t *testing.T) {
	waiting := func(t *testing.T) (*dialogs, *lead.Leader, *failing, *readAfter, nodes.Run, func()) {
		d, l := newTalks(t)
		d.reach(reach.Merge)
		d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		store := &failing{Store: d.store}
		reads := &readAfter{Store: store}
		l.Engine.Store = reads
		r := d.auto("a", nodes.Free)
		stop := run(d.world, l)
		time.Sleep(time.Minute)
		synctest.Wait()
		return d, l, store, reads, r, stop
	}
	merged := func(d *dialogs) (n int) {
		d.outbox.set(func(o *outbox) { n = len(o.merged) })
		return n
	}
	t.Run("another begins at once", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, store, reads, r, stop := waiting(t)
			defer stop()
			_, first := d.discuss(l, r.ID, "implement")
			d.outbox.set(green)
			d.must(l.EndTalk(d.ctx, r.ID, first))
			node := d.node(r.ID, "implement").ID
			// While the merge is handed back the run is still taken: one that began now would not hold it.
			why := "never asked"
			reads.next = func() { why = l.CanDiscuss(d.ctx, r.ID, node) }
			store.during = func() { reads.armed.Store(true) }
			store.at.Store(1)
			if _, err := l.Discuss(d.ctx, r.ID, node, "dialog-SECOND", false); err == nil {
				t.Fatal("it began")
			}
			if !strings.Contains(why, "is open already") {
				t.Errorf("another could begin: %q", why)
			}
			settle()
			if merged(d) != 1 || l.Talking(r.ID) {
				t.Errorf("the merge is lost: %+v", d.events(r.ID, "pull."))
			}
		})
	})
	t.Run("the hold of the merge", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, store, _, r, stop := waiting(t)
			defer stop()
			// The start is the first write, the hold the second.
			store.at.Store(2)
			c, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "implement").ID, "dialog-ONE", false)
			if err == nil {
				d.must(c.Close(d.ctx))
				t.Fatal("it began with nothing held")
			}
			if l.Talking(r.ID) || d.talkOf(r.ID).End != nodes.TalkFailed {
				t.Errorf("%+v", d.talkOf(r.ID))
			}
			d.outbox.set(green)
			settle()
			if merged(d) != 1 {
				t.Errorf("the merge is lost: %+v", d.events(r.ID, "pull."))
			}
		})
	})
}

// readAfter calls next once, before the first read after it is armed: that of a release.
type readAfter struct {
	nodes.Store
	armed atomic.Bool
	next  func()
}

func (r *readAfter) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	if r.armed.CompareAndSwap(true, false) {
		r.next()
	}
	return r.Store.Read(ctx, fn)
}

func TestALostTalkLocksNothing(t *testing.T) {
	t.Run("an end that cannot be written", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.unasked()
			release := d.gate("analyze")
			store := &full{Store: d.store}
			l.Engine.Store = store
			r := d.manual("a")
			defer run(d.world, l)()
			defer release()
			settle()
			c, _ := d.discuss(l, r.ID, "analyze")
			release()
			settle()
			store.full.Store(true)
			ended := make(chan error, 1)
			go func() { ended <- c.Close(d.ctx) }()
			time.Sleep(time.Minute)
			synctest.Wait()
			if l.Talking(r.ID) {
				t.Error("still talking")
			}
			store.full.Store(false)
			settle()
			if err := <-ended; err != nil {
				t.Error(err)
			}
			if got := d.talkOf(r.ID); got.End != nodes.TalkBroke {
				t.Errorf("%+v", got)
			}
			d.must(l.Engine.LeaveTalk(d.ctx, r.ID))
			settle()
			if d.run(r.ID).Status != nodes.RunCompleted {
				t.Fatal(d.state(r.ID))
			}
		})
	})
	t.Run("a start that fails", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.unasked()
			release := d.gate("analyze")
			r := d.manual("a")
			defer run(d.world, l)()
			defer release()
			settle()
			d.talker.talkErr = errors.New("no token is saved")
			if _, err := l.Discuss(d.ctx, r.ID, d.node(r.ID, "analyze").ID, "dialog-X", false); !errors.Is(err, d.talker.talkErr) {
				t.Fatal(err)
			}
			if l.Talking(r.ID) || d.talkOf(r.ID).End != nodes.TalkFailed || d.talkOf(r.ID).Holds {
				t.Errorf("%+v", d.talkOf(r.ID))
			}
			release()
			settle()
			if d.run(r.ID).Status != nodes.RunCompleted {
				t.Fatal(d.state(r.ID))
			}
		})
	})
	t.Run("ended while it starts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.unasked()
			release := d.gate("analyze")
			r := d.manual("a")
			defer run(d.world, l)()
			defer release()
			settle()
			d.talker.starting = func(ctx context.Context) { <-ctx.Done() }
			node := d.node(r.ID, "analyze").ID
			got := make(chan error, 1)
			go func() {
				_, err := l.Discuss(d.ctx, r.ID, node, "dialog-Y", false)
				got <- err
			}()
			synctest.Wait()
			d.must(l.EndTalk(d.ctx, r.ID, "dialog-Y"))
			if err := <-got; err == nil {
				t.Error("it started")
			}
			if l.Talking(r.ID) || d.talkOf(r.ID).End != nodes.TalkDone {
				t.Errorf("%+v", d.talkOf(r.ID))
			}
		})
	})
}

func TestNoSecretReachesATalk(t *testing.T) {
	const key = "AKIAABCDEFGHIJKLMNOP"
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.unasked()
		d.source.Knows = knows("# the key is " + key + "\n")
		release := d.gate("analyze")
		d.talker.unfinished = []byte("+key = " + key)
		r := d.manual("a")
		defer run(d.world, l)()
		defer release()
		settle()
		d.must(l.Engine.Record(d.ctx, d.attempts(r.ID)[0].ID, executors.Event{Type: "note", Message: "found " + key}))
		d.discuss(l, r.ID, "analyze")
		talk := d.heard()
		if talk.Patch != nil {
			t.Errorf("the patch: %s", talk.Patch)
		}
		for _, f := range talk.Files {
			if strings.Contains(string(f.Content), key) {
				t.Errorf("%s holds the key: %s", f.Name, f.Content)
			}
		}
		if about := file(talk, "about"); !strings.Contains(about, "secret") || !strings.Contains(about, "knowledge") {
			t.Errorf("about: %q", about)
		}
	})
}

func TestATalkAsksWhereTheCheckoutStands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.unasked()
		var at atomic.Value
		at.Store(head)
		l.Head = func(context.Context, string) (string, error) { return at.Load().(string), nil }
		release := d.gate("analyze")
		r := d.manual("a")
		defer run(d.world, l)()
		defer release()
		settle()
		_, talk := d.discuss(l, r.ID, "analyze")
		release()
		settle()
		at.Store(strings.Repeat("9", 40))
		err := l.EndTalk(d.ctx, r.ID, talk)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "9999999") {
			t.Errorf("%v", err)
		}
		settle()
		if got := d.run(r.ID); got.Need != nodes.NeedDiscussed || d.talkOf(r.ID).End != nodes.TalkHeld ||
			!strings.Contains(l.TalkNote(r.ID), "9999999") || !slices.Equal(d.agent.stages(), []string{"analyze"}) {
			t.Fatalf("%s, note %q", d.state(r.ID), l.TalkNote(r.ID))
		}
		// On its own commit again, the person goes on.
		at.Store(head)
		d.must(l.Stands(d.ctx, r.ID))
		d.must(l.Engine.LeaveTalk(d.ctx, r.ID))
		settle()
		if d.run(r.ID).Status != nodes.RunCompleted {
			t.Fatal(d.state(r.ID))
		}
	})
}

func treeOf(run string) workspace.Tree { return workspace.Tree{Run: run, Path: "/work/trees/" + run} }

// A stage at work that has changed nothing yet: the agent and the person are both told when that was
// looked at, so that an unchanged copy is not taken for a lost change.
func TestAStageThatChangedNothingYetIsSaidSo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.unasked()
		release := d.gate("analyze")
		r := d.manual("a")
		defer run(d.world, l)()
		defer release()
		settle()
		c, name := d.discuss(l, r.ID, "analyze")
		said, ok := c.(interface{ Opening() []string })
		if !ok || !strings.Contains(strings.Join(said.Opening(), " "), "had changed no file at") {
			t.Errorf("the page is told %v", c)
		}
		if about := file(d.heard(), "about"); !strings.Contains(about, "had changed no file at") {
			t.Errorf("the agent is told %q", about)
		}
		d.must(l.EndTalk(d.ctx, r.ID, name))
		d.must(c.Close(d.ctx))
	})
}

// keptElsewhere is a copy of the default branch that has every base commit.
type keptElsewhere struct{ *bases }

func (keptElsewhere) Holding(context.Context, string, string) (string, error) {
	return "/kept/app", nil
}

// What the person sees beside the terminal is where their project stands, not the copy the agent
// works in or the repository that copy was made from; a branch that cannot be read stops nothing.
func TestATalkIsToldWhereTheProjectStands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.unasked()
		var unread atomic.Bool
		l.Branch = func(_ context.Context, root string) (string, error) {
			if unread.Load() {
				return "half", errors.New("git does not answer")
			}
			if root != "/work/app" {
				return "of " + root, nil
			}
			return "trunk", nil
		}
		l.Bases = keptElsewhere{&bases{}}
		release := d.gate("analyze")
		r := d.manual("a")
		defer run(d.world, l)()
		defer release()
		settle()

		check := func(about, branch string) {
			t.Helper()
			talk := d.heard()
			if talk.Project != "/work/app" || talk.Branch != branch || talk.Tree == talk.Project {
				t.Errorf("%s is told the project %q, the branch %q and the tree %q", about, talk.Project, talk.Branch, talk.Tree)
			}
		}
		c, name := d.discuss(l, r.ID, "analyze")
		check("a talk about a step", "trunk")
		d.must(l.EndTalk(d.ctx, r.ID, name))
		d.must(c.Close(d.ctx))

		about, err := d.talk(l)
		d.must(err)
		check("a talk about a new task", "trunk")
		d.must(about.Close(d.ctx))

		unread.Store(true)
		about, err = d.talk(l)
		d.must(err)
		check("a talk whose branch cannot be read", "")
		d.must(about.Close(d.ctx))
	})
}

// What a person accepted on the page is told to a conversation about the step, as an agreement is.
func TestAConversationKnowsWhatWasAccepted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.accessed()
		d.agent.do = func(req executors.Request) turn {
			if req.Stage != "verify" {
				return turn{}
			}
			return turn{result: wrote(artifacts.Verification, "---\nresult: unproven\njudged: 2\n---\n\n## Judged\n\n"+
				"- unproven | AC-01 | no browser here\n- unproven | AC-02 | no port here\n")}
		}
		r := d.manual("a")
		defer run(d.world, l)()
		settle()
		d.must(l.Engine.AcceptCriterion(d.ctx, r.ID, "AC-01", "seen myself"))
		c, _ := d.discuss(l, r.ID, "verify")
		if got := file(d.heard(), "agreed"); !strings.Contains(got, "AC-01") || !strings.Contains(got, "seen myself") {
			t.Errorf("told %q: %v", got, d.state(r.ID))
		}
		d.must(c.Close(d.ctx))
	})
}
