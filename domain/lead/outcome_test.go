package lead_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// lostAt has every attempt of the stage end with an outcome nobody knows.
func lostAt(stage string, says ...executors.Event) func(executors.Request) turn {
	return func(req executors.Request) turn {
		if req.Stage != stage {
			return turn{}
		}
		return turn{says: says, result: &executors.Result{Status: executors.Undetermined, Failure: executors.Failure{Kind: executors.Unknown}}}
	}
}

// waitsUnknown takes a manual run to an attempt of the stage that was lost, under a running daemon.
func waitsUnknown(t *testing.T, w *world, stage string, says ...executors.Event) (*lead.Leader, nodes.Run, string) {
	t.Helper()
	w.unasked()
	w.agent.do = lostAt(stage, says...)
	r := w.manual("a")
	l := w.leader(w.store)
	t.Cleanup(run(w, l))
	settle()
	if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
		t.Fatal(w.state(r.ID))
	}
	list := w.attempts(r.ID)
	return l, w.run(r.ID), list[len(list)-1].ID
}

func (w *world) lastSeq() (last int64) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { last, err = tx.LastEvent(); return err })
	return last
}

func look(t *testing.T, w *world, l *lead.Leader, run string) lead.Outcome {
	t.Helper()
	out, err := l.Outcome(w.ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// What is said of the process and the files is what was seen, and looking stops and writes nothing.
func TestTheLookSaysWhatIsKnown(t *testing.T) {
	for name, c := range map[string]struct {
		damage  func(w *world, attempt string)
		process lead.Process
		files   lead.Files
	}{
		"ended, and the files as they were": {func(*world, string) {}, lead.ProcessEnded, lead.FilesSame},
		"ended, and other files":            {func(w *world, _ string) { w.agent.tree = "changed" }, lead.ProcessEnded, lead.FilesDifferent},
		"it runs":                           {func(w *world, a string) { w.box.alive = map[string]bool{a: true} }, lead.ProcessMayRun, lead.FilesBusy},
		"the sandbox does not work":         {func(w *world, _ string) { w.box.check = errors.New("no sandbox") }, lead.ProcessMayRun, lead.FilesBusy},
		"nobody can tell whether it runs":   {func(w *world, _ string) { w.box.aliveErr = errors.New("no list") }, lead.ProcessMayRun, lead.FilesBusy},
		"the tree cannot be named":          {func(w *world, _ string) { w.agent.hashErr = errors.New("git broke") }, lead.ProcessEnded, lead.FilesUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				l, r, attempt := waitsUnknown(t, w, "implement")
				c.damage(w, attempt)
				before := w.lastSeq()
				got := look(t, w, l, r.ID)
				if got.Process != c.process || got.Files != c.files || got.Sent != nil || got.Stop == 0 {
					t.Errorf("%+v", got)
				}
				if c.files == lead.FilesBusy && w.agent.hashed != 0 {
					t.Error("the files were read beside a process that may write them")
				}
				if len(w.box.stopped) != 0 || w.lastSeq() != before || len(w.agent.discarded) != 0 {
					t.Errorf("looking stopped %v and wrote %d events", w.box.stopped, w.lastSeq()-before)
				}
			})
		})
	}

	t.Run("the attempt never named its tree", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.tree = ""
			l, r, _ := waitsUnknown(t, w, "implement")
			w.agent.tree = "anything"
			if got := look(t, w, l, r.ID); got.Files != lead.FilesUnknown || got.Process != lead.ProcessEnded {
				t.Errorf("%+v", got)
			}
		})
	})

	t.Run("a run that does not wait for an outcome is not looked at", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			w.agent.do = holding("implement")
			r := w.manual("a")
			l := w.leader(w.store)
			defer run(w, l)()
			settle()
			if _, err := l.Outcome(w.ctx, r.ID); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%v", err)
			}
		})
	})
}

// A process of a run that was closed counts too: the files are one.
func TestTheLookAsksAboutAClosedRunsProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		l, first, attempt := waitsUnknown(t, w, "implement")
		w.box.set(func() { w.box.stop, w.box.alive = errors.New("it does not end"), map[string]bool{attempt: true} })
		w.must(w.engine(w.store).Cancel(w.ctx, first.ID, ""))
		settle()
		second := w.manual("b")
		settle()
		if got := w.run(second.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
			t.Fatal(w.state(second.ID))
		}
		got := look(t, w, l, second.ID)
		if got.Process != lead.ProcessMayRun || got.Files != lead.FilesBusy || w.agent.hashed != 0 {
			t.Errorf("%+v, hashed %d", got, w.agent.hashed)
		}
	})
}

// gatedHash has the naming of a tree last until it is let go or cut off, and tells what happened.
func gatedHash(w *world) (release chan struct{}, ended *bool) {
	release, ended = make(chan struct{}), new(bool)
	w.agent.hashing = func(ctx context.Context) {
		select {
		case <-release:
		case <-ctx.Done():
		}
		*ended = true
	}
	return release, ended
}

type looked struct {
	out lead.Outcome
	err error
}

func looking(w *world, l *lead.Leader, run string) chan looked {
	c := make(chan looked, 1)
	go func() {
		out, err := l.Outcome(w.ctx, run)
		c <- looked{out, err}
	}()
	synctest.Wait()
	return c
}

func TestOneLookAtATime(t *testing.T) {
	t.Run("a second tab shares it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "implement")
			release, _ := gatedHash(w)
			one, two := looking(w, l, r.ID), looking(w, l, r.ID)
			close(release)
			a, b := <-one, <-two
			if a.err != nil || b.err != nil || a.out != b.out || a.out.Files != lead.FilesSame || w.agent.hashed != 1 {
				t.Errorf("%+v %+v, hashed %d", a, b, w.agent.hashed)
			}
		})
	})

	t.Run("a minute is all it has", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "implement")
			gatedHash(w)
			w.agent.tree = "changed"
			start := time.Now()
			got := look(t, w, l, r.ID)
			if got.Files != lead.FilesUnknown || time.Since(start) != time.Minute {
				t.Errorf("%+v after %s", got, time.Since(start))
			}
		})
	})

	t.Run("a sandbox that takes all of it says nothing of the process", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "implement")
			w.box.set(func() { w.box.checking = func(ctx context.Context) { <-ctx.Done() } })
			got := look(t, w, l, r.ID)
			if got.Process != lead.ProcessUnknown || got.Files != lead.FilesUnknown || w.agent.hashed != 0 {
				t.Errorf("%+v", got)
			}
		})
	})

	for name, act := range map[string]func(*world, nodes.Run) error{
		"Repeat cuts it off before anything starts": func(w *world, r nodes.Run) error { return w.engine(w.store).Repeat(w.ctx, r.ID) },
		"Close cuts it off before the tree is tidied": func(w *world, r nodes.Run) error {
			return w.engine(w.store).Cancel(w.ctx, r.ID, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				l, r, _ := waitsUnknown(t, w, "implement")
				_, ended := gatedHash(w)
				early := false
				w.box.set(func() { w.box.stopping = func(string) { early = early || !*ended } })
				w.agent.do = nil
				w.agent.started = func(executors.Request) { early = early || !*ended }
				before := len(w.agent.requests())
				one := looking(w, l, r.ID)
				w.must(act(w, r))
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if !*ended || early {
					t.Fatalf("the look ended: %t, an attempt began beside it: %t", *ended, early)
				}
				if got := <-one; !errors.Is(got.err, nodes.ErrRefused) {
					t.Errorf("a run that moved on was answered: %+v", got)
				}
				settle()
				if w.run(r.ID).Status == nodes.RunCompleted && len(w.agent.requests()) == before {
					t.Error("nothing was repeated")
				}
			})
		})
	}
}

// Of a sending that was lost the forge is asked, by the commit the run made, and its silence stays
// unknown.
func TestTheLookAtASending(t *testing.T) {
	pushed := executors.Event{Type: "pushed", Message: "task/a 3333333333333333333333333333333333333333"}
	silent := forge.Sent{Branch: "task/a", Local: forge.HeldNone, Remote: forge.HeldUnknown, Pull: forge.PullUnknown}

	t.Run("the commit that was pushed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "ship", pushed)
			w.outbox.sent = silent
			before := w.lastSeq()
			got := look(t, w, l, r.ID)
			if got.Sent == nil || *got.Sent != silent || got.Process != "" || got.Files != "" {
				t.Errorf("%+v %+v", got, got.Sent)
			}
			if !slices.Equal(w.outbox.sentFor, []string{"3333333333333333333333333333333333333333"}) || w.lastSeq() != before || w.agent.hashed != 0 {
				t.Errorf("asked for %q", w.outbox.sentFor)
			}
		})
	})

	for name, c := range map[string]struct {
		fails error
		asked string
	}{
		"the commit that would be sent":    {nil, "0000000000000000000000000000000000000000"},
		"no commit where none can be made": {errors.New("the forge is down"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				l, r, _ := waitsUnknown(t, w, "ship")
				w.outbox.sent, w.outbox.noPreview = silent, c.fails
				look(t, w, l, r.ID)
				if !slices.Equal(w.outbox.sentFor, []string{c.asked}) {
					t.Errorf("asked for %q", w.outbox.sentFor)
				}
			})
		})
	}

	// The text of the commit is another one when the work stays on the machine, so one made for the wrong
	// level would show the run's own branch as somebody else's.
	t.Run("no commit where the level it was sent at is not sure", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.reach(reach.PullRequest)
			w.agent.do = lostAt("ship")
			r := w.manual("a")
			// Lowered while the run is under way.
			w.reach(reach.Commit)
			l := w.leader(w.store)
			t.Cleanup(run(w, l))
			settle()
			w.outbox.sent = silent
			look(t, w, l, r.ID)
			if !slices.Equal(w.outbox.sentFor, []string{""}) {
				t.Errorf("asked for %q", w.outbox.sentFor)
			}
		})
	})

	// The change was sent back since, so what that one sent is not what this one would.
	t.Run("not the commit an earlier node of ship pushed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "ship")
			w.must(w.store.Write(w.ctx, func(tx nodes.Tx) error {
				return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID, Node: "an-earlier-one"},
					Type: "executor.pushed", Actor: journal.Reel, Reason: pushed.Message})
			}))
			w.outbox.sent = silent
			look(t, w, l, r.ID)
			if !slices.Equal(w.outbox.sentFor, []string{"0000000000000000000000000000000000000000"}) {
				t.Errorf("asked for %q", w.outbox.sentFor)
			}
		})
	})

	t.Run("an answer that comes too late says nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			l, r, _ := waitsUnknown(t, w, "ship", pushed)
			w.outbox.sent = forge.Sent{Branch: "task/a", Local: forge.HeldNone, Remote: forge.HeldNone, Pull: forge.PullNone}
			w.outbox.looking = func(ctx context.Context) { <-ctx.Done() }
			got := look(t, w, l, r.ID)
			if got.Sent == nil || got.Sent.Remote != forge.HeldUnknown || got.Sent.Local != forge.HeldUnknown || got.Sent.Pull != forge.PullUnknown {
				t.Errorf("%+v", got.Sent)
			}
		})
	})
}
