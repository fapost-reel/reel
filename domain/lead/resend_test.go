package lead_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

const pushedSays = "task/a 3333333333333333333333333333333333333333"

// failingShip is a ship that fails the way given while times lasts, and then completes.
func failingShip(w *world, kind executors.ErrorKind, times int, says ...executors.Event) {
	sent := 0
	w.agent.do = func(req executors.Request) turn {
		if req.Stage != process.Ship {
			return turn{}
		}
		if sent++; sent > times {
			return turn{}
		}
		status := executors.Failed
		if kind == executors.Unknown {
			status = executors.Undetermined
		}
		return turn{says: says, result: &executors.Result{Status: status, Failure: executors.Failure{Kind: kind, Message: "no"}}}
	}
}

func (w *world) sends() (n int) {
	for _, stage := range w.agent.stages() {
		if stage == process.Ship {
			n++
		}
	}
	return n
}

func (w *world) looksAtForge() int {
	w.outbox.mu.Lock()
	defer w.outbox.mu.Unlock()
	return len(w.outbox.sentFor)
}

func outThere(remote forge.Held, pull forge.PullState) forge.Sent {
	return forge.Sent{Branch: "task/a", Local: forge.HeldNone, Remote: remote, Pull: pull}
}

// Reel sends again only where the forge said, wholly, that nothing of the sending stands in the way.
func TestWhatTheLookSaysDecidesTheResend(t *testing.T) {
	held := []forge.Held{"", forge.HeldNone, forge.HeldOurs, forge.HeldOther, forge.HeldThere, forge.HeldUnknown, forge.HeldUnasked, forge.HeldNoForge}
	pulls := []forge.PullState{"", forge.PullNone, forge.PullOpen, forge.PullMerged, forge.PullClosed, forge.PullUnattributed, forge.PullUnknown, forge.PullUnasked, forge.PullNoForge}
	goes := func(remote forge.Held, pull forge.PullState) bool {
		return remote == forge.HeldNone && pull == forge.PullNone ||
			remote == forge.HeldOurs && (pull == forge.PullNone || pull == forge.PullOpen)
	}
	for _, kind := range []executors.ErrorKind{executors.Network, executors.Unknown} {
		for _, remote := range held {
			for _, pull := range pulls {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					failingShip(w, kind, 1)
					w.outbox.sent = outThere(remote, pull)
					r := w.auto("a", nodes.Free)
					defer w.daemon(w.store)()
					settle()
					if want := map[bool]int{false: 1, true: 2}[goes(remote, pull)]; w.sends() != want {
						t.Errorf("%s, branch %q, request %q: sent %d times, want %d: %s", kind, remote, pull, w.sends(), want, w.state(r.ID))
					}
				})
			}
		}
	}
}

// A branch Reel pushed and that is gone was taken away by somebody: it is not pushed again.
func TestWhatWasPushedAndIsGoneWaits(t *testing.T) {
	for name, c := range map[string]struct {
		level reach.Level
		says  executors.Event
		sent  forge.Sent
		sends int
	}{
		"pushed and gone":          {reach.PullRequest, executors.Event{Type: "pushed", Message: pushedSays}, outThere(forge.HeldNone, forge.PullNone), 1},
		"pushed, no pull request":  {reach.PullRequest, executors.Event{Type: "pushed", Message: pushedSays}, outThere(forge.HeldOurs, forge.PullNone), 2},
		"a commit, nothing there":  {reach.Commit, executors.Event{}, forge.Sent{Local: forge.HeldNone}, 2},
		"a commit that stands":     {reach.Commit, executors.Event{}, forge.Sent{Local: forge.HeldOurs}, 2},
		"a commit, another branch": {reach.Commit, executors.Event{}, forge.Sent{Local: forge.HeldOther}, 1},
		"a commit, unknown":        {reach.Commit, executors.Event{}, forge.Sent{Local: forge.HeldUnknown}, 1},
		"a branch taken away":      {reach.Commit, executors.Event{Type: "branched", Message: pushedSays}, forge.Sent{Local: forge.HeldNone}, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.reach(c.level)
			var says []executors.Event
			if c.says.Type != "" {
				says = []executors.Event{c.says}
			}
			failingShip(w, executors.Timeout, 1, says...)
			w.outbox.sent = c.sent
			r := w.auto("a", nodes.Free)
			defer w.daemon(w.store)()
			settle()
			if w.sends() != c.sends {
				t.Errorf("%s: sent %d times, want %d: %s", name, w.sends(), c.sends, w.state(r.ID))
			}
		})
	}
}

// What a person said since, and any other mode, stand in the way: nothing is looked at and nothing sent.
func TestNothingIsResentAgainstAPersonsWord(t *testing.T) {
	for name, c := range map[string]struct {
		mode nodes.Switch
		word func(w *world, run string)
	}{
		"paused":            {nodes.Free, func(w *world, r string) { w.must(w.engine(w.store).Pause(w.ctx, r, "")) }},
		"cancelled":         {nodes.Free, func(w *world, r string) { w.must(w.engine(w.store).Cancel(w.ctx, r, "")) }},
		"trust taken back":  {nodes.Free, func(w *world, _ string) { w.trust(false) }},
		"a nearer level":    {nodes.Free, func(w *world, _ string) { w.reach(reach.Commit) }},
		"autopilot off":     {nodes.Free, func(w *world, _ string) { w.autopilot(nodes.Off) }},
		"autopilot stops":   {nodes.Free, func(w *world, _ string) { w.autopilot(nodes.Stops) }},
		"a run with stops":  {nodes.Stops, nil},
		"stops, paused off": {nodes.Stops, func(w *world, _ string) { w.autopilot(nodes.Free) }},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			failingShip(w, executors.Network, 100)
			w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
			r := w.auto("a", c.mode)
			first := w.leader(w.store)
			stop := run(w, first)
			// Before the first look is due.
			time.Sleep(30 * time.Second)
			synctest.Wait()
			if w.sends() != 1 {
				t.Fatalf("%s: sent %d times: %s", name, w.sends(), w.state(r.ID))
			}
			if c.word != nil {
				c.word(w, r.ID)
			}
			time.Sleep(48 * time.Hour)
			synctest.Wait()
			stop()
			if w.sends() != 1 || w.looksAtForge() != 0 {
				t.Errorf("%s: sent %d times, looked %d times: %s", name, w.sends(), w.looksAtForge(), w.state(r.ID))
			}
		})
	}
}

// The looks at one stop end, and so do the sendings of one run. The queue goes on meanwhile.
func TestTheLooksAndTheSendingsEnd(t *testing.T) {
	for name, c := range map[string]struct {
		sent         forge.Sent
		sends, looks int
	}{
		"a forge that stays silent": {outThere(forge.HeldUnknown, forge.PullUnknown), 1, 10},
		"a network that stays down": {outThere(forge.HeldNone, forge.PullNone), 4, 3},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			failingShip(w, executors.Network, 100)
			w.outbox.sent = c.sent
			r := w.auto("a", nodes.Free)
			defer w.daemon(w.store)()
			time.Sleep(72 * time.Hour)
			synctest.Wait()
			if w.sends() != c.sends || w.looksAtForge() != c.looks {
				t.Errorf("%s: sent %d times, looked %d times: %s", name, w.sends(), w.looksAtForge(), w.state(r.ID))
			}
			if got := w.run(r.ID); got.Status != nodes.RunWaiting {
				t.Errorf("%s: %s", name, w.state(r.ID))
			}
		})
	}
}

// Of a sending Reel's own death cut, a git push may still be alive: it stays the person's.
func TestASendingLostWithReelIsNotResent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.agent.do = func(req executors.Request) turn { return turn{hold: req.Stage == process.Ship} }
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		first := &mortal{Store: w.store}
		stop := w.daemon(first)
		settle()
		first.kill()
		stop()
		w.agent.do = nil
		defer w.daemon(w.store)()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if w.sends() != 1 || w.looksAtForge() != 0 {
			t.Errorf("sent %d times, looked %d times: %s", w.sends(), w.looksAtForge(), w.state(r.ID))
		}
	})
}

// A refusal that is no fault of the way would only meet the same again.
func TestARefusalThatWouldStayIsNotLookedAt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Validation, 100)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if w.sends() != 1 || w.looksAtForge() != 0 {
			t.Errorf("sent %d times, looked %d times: %s", w.sends(), w.looksAtForge(), w.state(r.ID))
		}
	})
}

// The look is of the forge, which may be slow: whoever stops Reel does not wait for it.
func TestAResendWaitsForTheLookThatIsCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Network, 100)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		w.outbox.looking = func(ctx context.Context) { <-ctx.Done() }
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		time.Sleep(90 * time.Second)
		synctest.Wait()
		stop()
		if w.sends() != 1 {
			t.Errorf("sent %d times: %s", w.sends(), w.state(r.ID))
		}
	})
}

// A start that failed with nobody knowing what began is not a sending that came back.
func TestASendingThatNeverAnsweredIsNotResent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != process.Ship {
				return turn{}
			}
			return turn{startErr: fault{executors.Unknown}}
		}
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if got := w.run(r.ID); got.Need != nodes.NeedUnknown || w.sends() != 1 || w.looksAtForge() != 0 {
			t.Errorf("sent %d times, looked %d times: %s", w.sends(), w.looksAtForge(), w.state(r.ID))
		}
	})
}

// A push whose end nobody knew writes nothing. A branch that a look saw and that is gone later was taken
// away all the same.
func TestABranchThatALookSawAndThatIsGoneWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Unknown, 1)
		w.outbox.sent = outThere(forge.HeldOurs, forge.PullUnknown)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(90 * time.Second)
		synctest.Wait()
		w.outbox.set(func(o *outbox) { o.sent = outThere(forge.HeldNone, forge.PullNone) })
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		// The answer is whole and a person's to settle, so no later look is taken.
		if w.sends() != 1 || w.looksAtForge() != 2 {
			t.Errorf("sent %d times, looked %d times: %s", w.sends(), w.looksAtForge(), w.state(r.ID))
		}
	})
}

// The repeat that finds the branch writes no push either: a branch deleted after it is still one that
// was there.
func TestABranchSeenBeforeAResendAndThenGoneWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		sent := 0
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != process.Ship {
				return turn{}
			}
			status, kind := executors.Failed, executors.Network
			if sent++; sent == 1 {
				status, kind = executors.Undetermined, executors.Unknown
			}
			return turn{result: &executors.Result{Status: status, Failure: executors.Failure{Kind: kind, Message: "no"}}}
		}
		w.outbox.sent = outThere(forge.HeldOurs, forge.PullNone)
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		time.Sleep(90 * time.Second)
		synctest.Wait()
		if w.sends() != 2 {
			t.Fatalf("sent %d times: %s", w.sends(), w.state(r.ID))
		}
		// What was seen outlives the daemon that saw it.
		stop()
		w.outbox.set(func(o *outbox) { o.sent = outThere(forge.HeldNone, forge.PullNone) })
		defer w.daemon(w.store)()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if w.sends() != 2 {
			t.Errorf("sent %d times: %s", w.sends(), w.state(r.ID))
		}
	})
}

// messagesOf is how many messages of a stop the run has on the Mac.
func (w *world) messagesOf(run string) int { return w.noticesOf(run, "stop") }

// noticesOf is how many messages of a kind the run has on the Mac.
func (w *world) noticesOf(run, kind string) (n int) {
	w.t.Helper()
	for more := true; more; {
		var err error
		more, _, err = w.engine(w.store).SelectNotices(w.ctx)
		w.must(err)
	}
	w.read(func(tx nodes.Tx) error {
		list, err := tx.Notices(nodes.NoticeFilter{Channel: nodes.ChannelMac})
		for _, notice := range list {
			if notice.Run == run && notice.Kind == kind {
				n++
			}
		}
		return err
	})
	return n
}

// Nobody is told while Reel still tries, and once when the sending is the person's.
func TestThePersonIsToldOnceTheSendingIsTheirs(t *testing.T) {
	for name, c := range map[string]struct {
		mode           nodes.Switch
		kind           executors.ErrorKind
		sent           forge.Sent
		early, settled int
	}{
		"gets through":      {nodes.Free, executors.Unknown, outThere(forge.HeldOurs, forge.PullNone), 0, 0},
		"a silent forge":    {nodes.Free, executors.Unknown, outThere(forge.HeldUnknown, forge.PullUnknown), 0, 1},
		"somebody's branch": {nodes.Free, executors.Network, outThere(forge.HeldOther, forge.PullNone), 0, 1},
		"a closed request":  {nodes.Free, executors.Network, outThere(forge.HeldOurs, forge.PullClosed), 0, 1},
		"with stops":        {nodes.Stops, executors.Network, outThere(forge.HeldOurs, forge.PullNone), 1, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			failingShip(w, c.kind, 1)
			w.outbox.sent = c.sent
			r := w.auto("a", c.mode)
			defer w.daemon(w.store)()
			time.Sleep(30 * time.Second)
			synctest.Wait()
			if got := w.messagesOf(r.ID); got != c.early {
				t.Errorf("%s: told %d times while Reel tries, want %d: %s", name, got, c.early, w.state(r.ID))
			}
			time.Sleep(20 * time.Hour)
			synctest.Wait()
			if got := w.messagesOf(r.ID); got != c.settled {
				t.Errorf("%s: told %d times, want %d: %s", name, got, c.settled, w.state(r.ID))
			}
		})
	}
}

// A network that stays down uses the sendings up, and then the last stop is told.
func TestTheLastOfTheSendingsIsToldOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Network, 100)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		told := 0
		for range 40 {
			time.Sleep(30 * time.Minute)
			synctest.Wait()
			told = w.messagesOf(r.ID)
		}
		if w.sends() != 4 || told != 1 {
			t.Errorf("sent %d times, told %d times: %s", w.sends(), told, w.state(r.ID))
		}
	})
}

// A sending that the person stopped is theirs, also when its end is not known.
func TestASendingThePersonStoppedIsNotResent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Unknown, 1)
		ends := w.agent.do
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == process.Ship {
				w.must(w.engine(w.store).Stop(w.ctx, req.Run.ID, req.Attempt, ""))
			}
			return ends(req)
		}
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if got := w.run(r.ID); got.Need != nodes.NeedUnknown || w.sends() != 1 || w.looksAtForge() != 0 {
			t.Errorf("sent %d times, looked %d times: %s", w.sends(), w.looksAtForge(), w.state(r.ID))
		}
	})
}

// Whatever a branch of the name held once, one that is gone later was taken away by somebody.
func TestABranchOfOthersThatIsGoneIsNotMadeAnew(t *testing.T) {
	for name, c := range map[string]struct {
		kind  executors.ErrorKind
		first forge.Sent
	}{
		"other work, access refused": {executors.Configuration, outThere(forge.HeldOther, forge.PullNone)},
		"other work":                 {executors.Network, outThere(forge.HeldOther, forge.PullNone)},
		"a commit nobody can tell":   {executors.Unknown, outThere(forge.HeldThere, forge.PullNone)},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.queue("a", 0)
			failingShip(w, c.kind, 1)
			w.outbox.sent = c.first
			w.autopilot(nodes.Free)
			defer w.daemon(w.store)()
			for w.looksAtForge() == 0 {
				time.Sleep(10 * time.Second)
				synctest.Wait()
			}
			w.outbox.set(func(o *outbox) { o.sent = outThere(forge.HeldNone, forge.PullNone) })
			time.Sleep(48 * time.Hour)
			synctest.Wait()
			if run := w.runs()[0].ID; w.sends() != 1 || w.messagesOf(run) != 1 {
				t.Errorf("%s: sent %d times, told %d times: %s", name, w.sends(), w.messagesOf(run), w.state(run))
			}
		})
	}
}

// A script of the project that outlived the sending is no sending that is over.
func TestNothingIsResentBesideALostProcess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Unknown, 1)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		w.box.mu.Lock()
		w.box.stop = workspace.ErrAlive
		w.box.mu.Unlock()
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if w.sends() != 1 || w.looksAtForge() != 0 || w.messagesOf(r.ID) != 1 {
			t.Errorf("sent %d times, looked %d times, told %d times: %s", w.sends(), w.looksAtForge(), w.messagesOf(r.ID), w.state(r.ID))
		}
	})
}

// A sending that is Reel's no more because the person took the autopilot back waits for them all the same.
func TestThePersonIsToldWhenTheyTakeTheSendingBack(t *testing.T) {
	for name, back := range map[string]func(*world, nodes.Run){
		"of the project": func(w *world, _ nodes.Run) { w.autopilot(nodes.Stops) },
		"of the run":     func(w *world, r nodes.Run) { w.must(w.engine(w.store).SetRunMode(w.ctx, r.ID, nodes.AutopilotStop)) },
	} {
		for _, after := range []time.Duration{10 * time.Second, 45 * time.Second} {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				failingShip(w, executors.Network, 1)
				w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
				r := w.auto("a", nodes.Free)
				defer w.daemon(w.store)()
				time.Sleep(after)
				synctest.Wait()
				early := w.messagesOf(r.ID)
				back(w, r)
				time.Sleep(48 * time.Hour)
				synctest.Wait()
				if w.sends() != 1 || early != 0 || w.messagesOf(r.ID) != 1 {
					t.Errorf("%s after %s: sent %d times, told %d and then %d times: %s", name, after, w.sends(), early, w.messagesOf(r.ID), w.state(r.ID))
				}
			})
		}
	}
}

// What only holds a run for a while does not take its sending from Reel.
func TestASendingGoesOnAfterAPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		failingShip(w, executors.Network, 1)
		w.outbox.sent = outThere(forge.HeldNone, forge.PullNone)
		r := w.auto("a", nodes.Free)
		defer w.daemon(w.store)()
		time.Sleep(35 * time.Second)
		w.must(w.engine(w.store).Pause(w.ctx, r.ID, ""))
		time.Sleep(time.Hour)
		synctest.Wait()
		held := w.sends()
		w.must(w.engine(w.store).Resume(w.ctx, r.ID, ""))
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if held != 1 || w.sends() != 2 || w.run(r.ID).Status != nodes.RunCompleted {
			t.Errorf("sent %d and then %d times: %s", held, w.sends(), w.state(r.ID))
		}
	})
}
