package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// tracker stands for a team's board and the server in front of it. Like the real one it gives no column it
// was not asked for, and a server that was closed answers nothing.
type tracker struct {
	mu sync.Mutex
	// cards are the columns by issue, calls what was asked in its order.
	cards map[string]string
	calls []string
	// alive counts the servers that run; one that an earlier daemon left is alive too.
	alive int
	// These are how each step fails, and what happens while a card moves.
	sweepErr, openErr, readErr, moveErr, closeErr error
	moving                                        func(issue, column string) (lands bool)
	// reading is what happens before the server answers where a card is.
	reading func()
	// hang keeps the call of that name until whoever waits gives up.
	hang string
}

func (b *tracker) set(change func(*tracker)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(b)
}

func (b *tracker) note(ctx context.Context, call string) error {
	b.mu.Lock()
	b.calls = append(b.calls, call)
	name, _, _ := strings.Cut(call, " ")
	hang := b.hang == name
	b.mu.Unlock()
	if hang {
		<-ctx.Done()
		return errors.New("the board's server did not answer in time")
	}
	return ctx.Err()
}

func (b *tracker) asked(name string) (n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, call := range b.calls {
		if call == name || strings.HasPrefix(call, name+" ") {
			n++
		}
	}
	return n
}

func (b *tracker) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := strings.Join(b.calls, ", ")
	b.calls = nil
	return out
}

func (b *tracker) Sweep(ctx context.Context) error {
	err := b.note(ctx, "sweep")
	b.mu.Lock()
	defer b.mu.Unlock()
	if err = errors.Join(err, b.sweepErr); err == nil {
		b.alive = 0
	}
	return err
}

func (b *tracker) Open(ctx context.Context, _ external.Setup, closed []string) (external.Cards, error) {
	if err := b.note(ctx, "open"); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !slices.Contains(closed, root) {
		return nil, errors.New("the folder of the project is not closed to the server")
	}
	if b.alive > 0 {
		b.calls = append(b.calls, "TWO SERVERS")
	}
	b.alive++
	if b.openErr != nil {
		// What it began is left to a sweep, as the port says.
		return nil, b.openErr
	}
	return &talking{b: b}, nil
}

type talking struct {
	b    *tracker
	over bool
}

func (c *talking) Column(ctx context.Context, issue string) (string, error) {
	if err := c.b.note(ctx, "read "+issue); err != nil {
		return "", err
	}
	c.b.mu.Lock()
	reading := c.b.reading
	c.b.mu.Unlock()
	if reading != nil {
		reading()
	}
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	// What came in is looked into, however late it is then.
	if errors.As(c.b.readErr, new(external.Unclear)) {
		return "", c.b.readErr
	}
	if ctx.Err() != nil {
		return "", errors.New("the board's server did not answer in time")
	}
	if c.over || c.b.readErr != nil {
		return "", cmpErr(c.b.readErr, errors.New("the board's server ended before it answered"))
	}
	return c.b.cards[issue], nil
}

func (c *talking) Move(ctx context.Context, issue, column string) error {
	c.b.mu.Lock()
	lands := c.b.moveErr == nil
	if c.b.moving != nil {
		lands = c.b.moving(issue, column)
	}
	if lands {
		c.b.cards[issue] = column
	}
	err := c.b.moveErr
	c.b.mu.Unlock()
	return cmpErr(c.b.note(ctx, "move "+issue+" to "+column), err)
}

func (c *talking) Close(context.Context) error {
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	c.b.calls = append(c.b.calls, "close")
	c.over = true
	if c.b.closeErr != nil {
		return c.b.closeErr
	}
	c.b.alive--
	return nil
}

func cmpErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// described is what the default branch says of the board, by commit, or of a project at a path of its own. It writes no
// section.
type described struct {
	lead.BoardSource
	mu    sync.Mutex
	at    map[string]external.Setup
	of    map[string]external.Setup
	asked []string
}

func (d *described) Board(_ context.Context, path, commit string) (external.Setup, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, commit)
	if s, found := d.of[path]; found {
		return s, found, nil
	}
	s, found := d.at[commit]
	return s, found, nil
}

func describe(t *testing.T, policy external.Policy) external.Setup {
	t.Helper()
	d := external.DeclaredBoard{
		Server: external.BoardServer{Command: []string{"tracker-mcp"}}, Columns: []string{"Open", "Doing", "Review", "Done"}, Policy: policy,
		Moves: external.BoardMoves{Started: "Doing", Opened: "Review", Merged: "Done"},
	}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get", map[string]any{"id": "{issue}"}, "state"
	d.Move.Tool, d.Move.Arguments = "set", map[string]any{"id": "{issue}", "state": "{column}"}
	s, err := external.BuildBoard(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// boarded is a world whose person allowed the board of the default branch.
type boarded struct {
	*world
	board *tracker
	text  *described
	bases *bases
	// over is the tracker that is asked over HTTP, in front of board, and mcp then the adapter for the others.
	over *overHTTP
	mcp  *tracker
}

func newBoarded(t *testing.T) boarded {
	b := boarded{world: newWorld(t), board: &tracker{cards: map[string]string{"FP-1": "Open", "FP-2": "Open"}}, bases: &bases{commit: base}}
	b.tasks.Pattern = `^(FP-[0-9]+)`
	setup := describe(t, external.Forward)
	b.text = &described{at: map[string]external.Setup{base: setup}}
	b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, setup))
	return b
}

func (b boarded) boarding() *lead.Leader {
	l := b.leader(b.store)
	l.Board, l.BoardSource, l.Bases = b.board, b.text, b.bases
	if b.over != nil {
		l.Board, l.Tracker, l.Keys, l.Keeper = b.mcp, b.over, b.over.keys, b.over.keys
	}
	return l
}

func (b boarded) serve() (stop func()) { return run(b.world, b.boarding()) }

func (b boarded) served(d time.Duration) {
	b.t.Helper()
	stop := b.serve()
	time.Sleep(d)
	synctest.Wait()
	stop()
}

func (b boarded) at(issue, column string) {
	b.t.Helper()
	b.board.mu.Lock()
	defer b.board.mu.Unlock()
	if got := b.board.cards[issue]; got != column {
		b.t.Errorf("%s is in %q, not %q: %v", issue, got, column, b.board.calls)
	}
}

func (b boarded) card(r nodes.Run) (c external.Card) {
	b.t.Helper()
	b.read(func(tx nodes.Tx) error {
		p, err := tx.Project(b.project)
		if err == nil {
			c, _, err = nodes.CardOfRun(tx, p, r)
		}
		return err
	})
	return c
}

func (b boarded) answer(r nodes.Run, leave bool) {
	b.t.Helper()
	b.must(b.engine(b.store).AnswerCard(b.ctx, r.ID, b.card(r).Ask.Seq, leave))
}

// Every move stands between two readings, and what was left by an earlier Reel is stopped before the first.
func TestEachMoveStandsBetweenTwoReadings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.served(time.Minute)
		if got := b.board.take(); got != "sweep, open, read FP-1, move FP-1 to Review, read FP-1, close" {
			t.Fatal(got)
		}
		if c := b.card(r); !c.ByReel || c.Column != "Review" {
			t.Errorf("%+v", c)
		}
		b.outbox.set(byHand)
		b.served(20 * time.Minute)
		b.at("FP-1", "Done")
	})
}

// The move landed, a person took the card back, and Reel starts again: it does not drag the card on.
func TestAMoveThatWasCutOffIsNotMadeAgain(t *testing.T) {
	for name, column := range map[string]string{"taken back": "Open", "taken back a part of the way": "Doing", "still there": "Review"} {
		back := column != "Review"
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				r := b.opened("FP-1-a")
				b.board.set(func(b *tracker) { b.hang = "move" })
				b.served(time.Minute)
				b.at("FP-1", "Review")
				if b.card(r).Moving == nil {
					t.Fatalf("%+v", b.card(r))
				}
				b.board.set(func(b *tracker) {
					b.hang, b.calls = "", nil
					b.cards["FP-1"] = column
				})
				b.served(25 * time.Hour)
				ask := b.card(r).Ask
				if b.board.asked("move") != 0 || back != (ask != nil && ask.Why == external.AskLost) || back == b.card(r).ByReel {
					t.Errorf("%v, %+v", b.board.calls, b.card(r))
				}
			})
		})
	}
}

// A move that did nothing is asked about and made again by nobody but the person. Their word waits for the
// board, through a restart too.
func TestOnlyAPersonRepeatsAMove(t *testing.T) {
	for name, fail := range map[string]func(*tracker){
		"refused": func(b *tracker) { b.moveErr = errors.New("the board's server answered with an error") },
		"no effect": func(b *tracker) {
			b.moving = func(string, string) bool { return false }
		},
		"no answer": func(b *tracker) { b.moveErr = errors.New("the board's server did not answer in time") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				r := b.opened("FP-1-a")
				b.board.set(fail)
				b.served(25 * time.Hour)
				if ask := b.card(r).Ask; b.board.asked("move") != 1 || ask == nil || ask.Why != external.AskFailed {
					t.Fatalf("%d moves, %+v", b.board.asked("move"), b.card(r))
				}
				b.board.set(func(b *tracker) {
					b.moveErr, b.moving, b.openErr = nil, nil, errors.New("the server's program is not found")
				})
				b.answer(r, false)
				b.served(time.Hour)
				if b.card(r).Order == nil {
					t.Fatalf("the word is lost: %+v", b.card(r))
				}
				b.board.set(func(b *tracker) { b.openErr = nil })
				b.served(time.Minute)
				b.at("FP-1", "Review")
				if b.board.asked("move") != 2 {
					t.Errorf("%d moves", b.board.asked("move"))
				}
			})
		})
	}
}

// A server says "error" of a move that landed too, as when the tracker's answer came too late for it. When
// the reading after fails as well, the end is unknown, and no later event moves the card.
func TestAnErrorOfTheServerDoesNotSayThatNothingWasDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.board.set(func(b *tracker) {
			b.moving = func(string, string) bool {
				b.moveErr = errors.New("the board's server answered with an error")
				b.readErr = b.moveErr
				return true
			}
		})
		b.served(time.Minute)
		b.at("FP-1", "Review")
		b.board.set(func(b *tracker) {
			b.moving, b.moveErr, b.readErr, b.calls, b.cards["FP-1"] = nil, nil, nil, nil, "Open"
		})
		b.must(b.engine(b.store).Landed(b.ctx, r.ID, time.Time{}))
		b.served(time.Hour)
		b.at("FP-1", "Open")
		if ask := b.card(r).Ask; b.board.asked("move") != 0 || ask == nil || ask.Why != external.AskLost {
			t.Errorf("%+v, %s", ask, b.board.take())
		}
	})
}

func TestNothingIsReadBesideAServerThatWasLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.board.set(func(b *tracker) { b.alive, b.sweepErr = 1, errors.New("a process may still run") })
		b.served(time.Hour)
		if b.board.asked("open") != 0 || b.board.asked("sweep") < 2 {
			t.Fatal(b.board.take())
		}
		b.board.set(func(b *tracker) { b.sweepErr = nil })
		b.served(time.Minute)
		b.at("FP-1", "Review")
		if b.board.asked("TWO SERVERS") != 0 {
			t.Error("two servers at once")
		}
	})
}

// That the board is not read is said also where the reason is a server Reel cannot stop.
func TestAServerThatCannotBeStoppedIsSaidAfterADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.board.set(func(b *tracker) { b.alive, b.sweepErr = 1, errors.New("a process may still run") })
		b.served(48 * time.Hour)
		if n := len(b.events(r.ID, external.CardUnread)); n != 1 || b.board.asked("open") != 0 {
			t.Errorf("%d, %s", n, b.board.take())
		}
	})
}

// A server that did not end is swept away before the next one starts.
func TestNoServerStartsBesideOneThatDidNotEnd(t *testing.T) {
	for name, set := range map[string]func(*tracker, error){
		"it did not start": func(b *tracker, err error) { b.openErr = err },
		"it did not stop":  func(b *tracker, err error) { b.closeErr = err },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				b.opened("FP-1-a")
				b.board.set(func(b *tracker) { set(b, errors.New("it still runs")) })
				b.served(3 * time.Hour)
				if b.board.asked("open") < 2 || b.board.asked("TWO SERVERS") != 0 {
					t.Error(b.board.take())
				}
			})
		})
	}
}

// A task that begins during a look holds the card of its issue as any other does.
func TestATaskThatBeginsDuringALookHoldsTheCard(t *testing.T) {
	for name, set := range map[string]func(boarded, func()){
		"the branch is fetched": func(b boarded, begin func()) { b.bases.during = begin },
		"the card is read":      func(b boarded, begin func()) { b.board.set(func(b *tracker) { b.reading = begin }) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				r := b.opened("FP-1-a")
				b.served(time.Minute)
				b.at("FP-1", "Review")
				b.must(b.engine(b.store).Landed(b.ctx, r.ID, time.Time{}))
				b.tasks.SetStatus("FP-1-a", "consolidated")
				begun := false
				set(b, func() {
					if !begun {
						begun = true
						b.manual("FP-1-b")
					}
				})
				b.served(time.Hour)
				if b.at("FP-1", "Review"); !begun {
					t.Error("no other task began")
				}
			})
		})
	}
}

// The policy is the default branch's as the forge has it, and one nobody allowed starts no server.
func TestTheBoardIsThatOfTheDefaultBranch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		// Another text on the branch of the checkout.
		b.text.at[head] = describe(t, external.Free)
		b.served(time.Minute)
		b.at("FP-1", "Review")
		if slices.ContainsFunc(b.text.asked, func(commit string) bool { return commit != base }) {
			t.Errorf("read at %v", b.text.asked)
		}
		changed := describe(t, external.Ask)
		b.text.at[base] = changed
		b.outbox.set(byHand)
		b.board.take()
		b.served(2 * time.Hour)
		if b.board.asked("open") != 0 {
			t.Fatalf("a changed text: %s", b.board.take())
		}
		if err := b.boarding().AllowBoard(b.ctx, b.project, strings.Repeat("0", 64)); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a yes to another text: %v", err)
		}
		b.must(b.boarding().AllowBoard(b.ctx, b.project, changed.Digest))
		b.served(time.Minute)
		b.at("FP-1", "Done")
		delete(b.text.at, base)
		if err := b.boarding().AllowBoard(b.ctx, b.project, changed.Digest); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a yes to no text: %v", err)
		}
	})
}

// The yes can be taken back while the server runs.
func TestNothingMovesAfterTheYesIsTakenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.opened("FP-2-a")
		b.board.set(func(k *tracker) {
			k.moving = func(string, string) bool {
				b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
				return true
			}
		})
		b.served(time.Hour)
		if b.board.asked("move") != 1 || b.board.asked("open") != 1 {
			t.Error(b.board.take())
		}
	})
}

// A board that hangs holds itself alone.
func TestABoardThatHangsHoldsNothingElse(t *testing.T) {
	for _, call := range []string{"open", "read", "move", "sweep"} {
		t.Run(call, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				b.opened("FP-1-a")
				b.board.set(func(b *tracker) { b.hang = call })
				b.reach(reach.Merge)
				r := b.auto("b", nodes.Free)
				stop := b.serve()
				b.outbox.set(green)
				time.Sleep(3 * time.Minute)
				synctest.Wait()
				if len(b.events(r.ID, lead.PullMerged)) != 1 {
					t.Errorf("the merge waits: %s", b.state(r.ID))
				}
				began := time.Now()
				stop()
				if took := time.Since(began); took > 5*time.Second {
					t.Errorf("the stop took %s", took)
				}
			})
		})
	}
}

// An event that leads a card on is not kept waiting for the hour the card was to be read at.
func TestAnEventIsFollowedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		stop := b.serve()
		defer stop()
		time.Sleep(50 * time.Hour)
		b.must(b.engine(b.store).Landed(b.ctx, r.ID, time.Time{}))
		time.Sleep(time.Minute)
		synctest.Wait()
		b.at("FP-1", "Done")
	})
}

// A card at rest is read now and then, and one with nothing left to come never again. One server serves all.
func TestAnIssueThatIsOverIsNotReadAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.opened("FP-2-a")
		b.served(time.Minute)
		if b.board.asked("open") != 1 || b.board.asked("read FP-1") != 2 || b.board.asked("read FP-2") != 2 {
			t.Fatal(b.board.take())
		}
		b.board.take()
		b.served(4 * time.Hour)
		// At once after the start, then every five minutes at the most.
		if n := b.board.asked("read FP-1"); n < 5 || n > 49 {
			t.Errorf("%d readings of a card at rest in 4 hours", n)
		}
		b.outbox.set(byHand)
		b.served(24 * time.Hour)
		b.at("FP-1", "Done")
		b.board.take()
		b.served(72 * time.Hour)
		if got := b.board.take(); got != "sweep" {
			t.Errorf("after the end: %s", got)
		}
	})
}

func TestWithoutAYesNoServerStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
		b.opened("FP-1-a")
		b.served(time.Hour)
		b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, b.text.at[base]))
		b.opened("no-issue")
		b.served(time.Hour)
		if b.board.asked("open") != 0 {
			t.Error(b.board.take())
		}
		b.at("FP-1", "Open")
	})
}

// A project whose files a check changed is left alone, and a Reel that is to be replaced begins nothing.
func TestAHeldProjectAndAShutGateBeginNoReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		tampered := func(files string) {
			b.must(b.store.Write(b.ctx, func(tx nodes.Tx) error {
				p, err := tx.Project(b.project)
				p.Tampered = files
				return errors.Join(err, tx.UpdateProject(p))
			}))
		}
		tampered("a.go")
		b.served(time.Hour)
		tampered("")
		l := b.boarding()
		l.Engine.Drain("an update waits")
		stop := run(b.world, l)
		settle()
		if b.board.asked("open") != 0 {
			t.Error(b.board.take())
		}
		l.Engine.Reopen()
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		b.at("FP-1", "Review")
	})
}

// A board that is not read is said so after a day, once, and never for a shorter failure.
func TestABoardThatIsNotReadIsSaidAfterADay(t *testing.T) {
	for name, fail := range map[string]func(boarded){
		"the server":  func(b boarded) { b.board.openErr = errors.New("the server's program is not found") },
		"the answer":  func(b boarded) { b.board.readErr = errors.New("the answer has nothing at state") },
		"the network": func(b boarded) { b.bases.set(fault{executors.Network}) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				r := b.opened("FP-1-a")
				b.served(time.Minute)
				stop := b.serve()
				defer stop()
				time.Sleep(time.Minute)
				synctest.Wait()
				fail(b)
				time.Sleep(20 * time.Hour)
				synctest.Wait()
				if n := len(b.events(r.ID, external.CardUnread)); n != 0 {
					t.Fatalf("%d after 20 hours", n)
				}
				time.Sleep(30 * time.Hour)
				synctest.Wait()
				if n := len(b.events(r.ID, external.CardUnread)); n != 1 || b.card(r).Unread == "" {
					t.Fatalf("%d after two days", n)
				}
				b.board.set(func(b *tracker) { b.openErr, b.readErr = nil, nil })
				b.bases.set(nil)
				time.Sleep(3 * time.Hour)
				synctest.Wait()
				if c := b.card(r); c.Unread != "" || !c.ByReel {
					t.Errorf("read again: %+v", c)
				}
				// The day begins anew after a reading.
				fail(b)
				time.Sleep(12 * time.Hour)
				synctest.Wait()
				if n := len(b.events(r.ID, external.CardUnread)); n != 1 {
					t.Errorf("%d after half a day more", n)
				}
			})
		})
	}
}

// The day is counted over restarts, and from the first look on: a Mac that sleeps at night has none of a
// day in one piece.
func TestASilentBoardIsSaidThoughReelIsStartedEveryDay(t *testing.T) {
	for name, fail := range map[string]func(boarded){
		"the server":                 func(b boarded) { b.board.openErr = errors.New("the server's program is not found") },
		"the branch, from the start": func(b boarded) { b.bases.set(fault{executors.Network}) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := newBoarded(t)
				r, over := b.opened("FP-1-a"), b.opened("FP-2-a")
				b.tasks.SetStatus("FP-2-a", "abandoned")
				fail(b)
				b.served(10 * time.Hour)
				if n := len(b.events(r.ID, external.CardUnread)); n != 0 {
					t.Fatalf("%d on the first day", n)
				}
				for range 3 {
					time.Sleep(14 * time.Hour)
					b.served(10 * time.Hour)
				}
				if n := len(b.events(r.ID, external.CardUnread)); n != 1 || b.card(r).Unread == "" {
					t.Errorf("%d after four days, %+v", n, b.card(r))
				}
				if n := len(b.events(over.ID, external.CardUnread)); n != 0 {
					t.Errorf("%d of a card nobody works on", n)
				}
			})
		})
	}
}

// A card that nothing leads is not read, so no failure to read the board is told of it. Reel starts each day
// before the network is there.
func TestACardNothingLeadsHasNoDayOfSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		// The yes comes when the task is in review already.
		b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
		b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, b.text.at[base]))
		for range 4 {
			b.bases.set(fault{executors.Network})
			stop := b.serve()
			time.Sleep(10 * time.Second)
			synctest.Wait()
			b.bases.set(nil)
			time.Sleep(9 * time.Hour)
			synctest.Wait()
			stop()
			time.Sleep(15 * time.Hour)
		}
		if n := len(b.events(r.ID, external.CardUnread)); n != 0 || b.board.asked("read") != 0 {
			t.Errorf("%d, %s", n, b.board.take())
		}
	})
}

// A merged issue whose card did not go on yet is not over, and that its board is silent is said.
func TestASilentBoardIsSaidOfAMergedIssueToo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.served(time.Minute)
		b.at("FP-1", "Review")
		b.must(b.engine(b.store).Landed(b.ctx, r.ID, time.Time{}))
		b.tasks.SetStatus("FP-1-a", "consolidated")
		b.bases.set(fault{executors.Network})
		b.served(96 * time.Hour)
		if n := len(b.events(r.ID, external.CardUnread)); n != 1 {
			t.Errorf("%d after four days", n)
		}
		// Whoever gives the task up meanwhile does not leave the words standing.
		b.bases.set(nil)
		b.served(time.Hour)
		b.at("FP-1", "Done")
		if c := b.card(r); c.Unread != "" {
			t.Errorf("%+v", c)
		}
	})
}

// That the board was not read for a day is taken back by a reading, also when nothing leads the card by then.
func TestTheWordsOfSilenceEndThoughTheTaskIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.bases.set(fault{executors.Network})
		b.served(48 * time.Hour)
		if b.card(r).Unread == "" {
			t.Fatal("nothing is said")
		}
		b.tasks.SetStatus("FP-1-a", "abandoned")
		b.bases.set(nil)
		b.served(48 * time.Hour)
		if c := b.card(r); c.Unread != "" || b.board.asked("read") != 1 || b.board.asked("move") != 0 {
			t.Errorf("%+v, %s", c, b.board.take())
		}
	})
}

// A Mac falls asleep in the middle of a look, and wakes before its network is there: no day of silence.
func TestALookBeforeAndAfterTheNightIsNoDayOfSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		for range 2 {
			b.bases.set(fault{executors.Network})
			b.served(time.Minute)
			time.Sleep(60 * time.Hour)
		}
		b.bases.set(nil)
		b.served(time.Hour)
		b.at("FP-1", "Review")
		if n := len(b.events(r.ID, external.CardUnread)); n != 0 {
			t.Errorf("%d", n)
		}
	})
}

// A yes that is taken back while the default branch is fetched starts no server.
func TestNoServerStartsAfterTheYesIsTakenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.bases.during = func() { b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project)) }
		b.served(time.Hour)
		if b.board.asked("open") != 0 {
			t.Error(b.board.take())
		}
	})
}

// A move with no known end whose task was given up is asked about, and the issue read no more.
func TestAMoveThatWasCutOffIsSettledWhenItsTaskIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.board.set(func(b *tracker) { b.hang = "move" })
		b.served(time.Minute)
		b.board.set(func(b *tracker) { b.hang, b.calls, b.cards["FP-1"] = "", nil, "Open" })
		b.tasks.SetStatus("FP-1-a", "abandoned")
		b.served(48 * time.Hour)
		if ask := b.card(r).Ask; ask == nil || ask.Why != external.AskLost || b.board.asked("read") != 1 || b.board.asked("move") != 0 {
			t.Errorf("%+v, %s", b.card(r), b.board.take())
		}
	})
}

// A task whose folder cannot be read is not taken for one that is closed.
func TestAFolderThatCannotBeReadHoldsTheCard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.manual("FP-1-b")
		b.served(time.Minute)
		b.at("FP-1", "Doing")
		b.tasks.FailRead("FP-1-b", errors.New("state cannot be read"))
		b.served(6 * time.Hour)
		b.at("FP-1", "Doing")
		b.tasks.FailRead("FP-1-b", nil)
		b.tasks.SetStatus("FP-1-b", "abandoned")
		b.served(6 * time.Hour)
		b.at("FP-1", "Review")
	})
}

// A reading ends the count of failures, though the move after it is never confirmed.
func TestADayOfSilenceBeginsAnewWithAReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.bases.set(fault{executors.Network})
		b.served(48 * time.Hour)
		if b.card(r).Unread == "" {
			t.Fatal("nothing is said")
		}
		b.bases.set(nil)
		b.board.set(func(b *tracker) {
			b.moving = func(string, string) bool {
				b.readErr = errors.New("the answer has nothing at state")
				return true
			}
		})
		b.served(time.Minute)
		b.at("FP-1", "Review")
		if n := len(b.events(r.ID, external.CardUnread)); n != 1 || b.card(r).Unread != "" {
			t.Errorf("said %d times, %q", n, b.card(r).Unread)
		}
	})
}

// A few failures before the card was left alone are no part of a day of silence that begins once a task leads it again.
func TestATimeInWhichNothingLedACardIsNoSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		r := b.opened("FP-1-a")
		b.bases.set(fault{executors.Network})
		b.served(time.Hour)
		b.tasks.SetStatus("FP-1-a", "abandoned")
		stop := b.serve()
		defer stop()
		time.Sleep(5 * 24 * time.Hour)
		synctest.Wait()
		again := b.opened("FP-1-b")
		time.Sleep(time.Hour)
		synctest.Wait()
		for _, run := range []nodes.Run{r, again} {
			if n := len(b.events(run.ID, external.CardUnread)); n != 0 {
				t.Errorf("%s: said %d times", run.Task, n)
			}
		}
	})
}

// A board with an address is that of the adapter that speaks HTTP, and a server nobody can stop holds it not up.
func TestAServerThatIsStuckHoldsNoBoardOverHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		b.over.keys.put(tracked, tokenOlena)
		b.opened("FP-1-a")
		b.mcp.set(func(m *tracker) { m.alive, m.sweepErr = 1, errors.New("a process may still run") })
		b.served(time.Minute)
		b.at("FP-1", "Review")
		if b.mcp.asked("sweep") == 0 || b.mcp.asked("open") != 0 {
			t.Error(b.mcp.take())
		}
	})
	// The server of the project before it is left in the same look.
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		b.over.keys.put(tracked, tokenOlena)
		setup := describe(t, external.Forward)
		b.text.of = map[string]external.Setup{root: setup}
		b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, setup))
		b.opened("FP-1-a")
		second := b.second(nodes.Free)
		b.project = second.ID
		b.must(b.engine(b.store).AllowBoard(b.ctx, second.ID, b.text.at[base]))
		b.opened("FP-2-a")
		b.mcp.set(func(m *tracker) {
			m.cards = map[string]string{"FP-1": "Open"}
			m.moving = func(string, string) bool {
				m.closeErr, m.sweepErr = errors.New("a process may still run"), errors.New("a process may still run")
				return true
			}
		})
		// For one look alone: in the next one nothing of the first is due.
		b.served(20 * time.Second)
		if b.at("FP-2", "Review"); b.mcp.asked("move") != 1 {
			t.Error(b.mcp.take())
		}
	})
}

// No request goes out for another card once the yes is taken back, though the card before it could not be read.
func TestTheYesIsReadAgainBeforeEachCard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		b.opened("FP-1-a")
		b.opened("FP-2-a")
		b.board.set(func(k *tracker) {
			k.readErr = errors.New("the answer has nothing at state")
			k.reading = func() { b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project)) }
		})
		b.served(time.Hour)
		if b.board.asked("read") != 1 {
			t.Error(b.board.take())
		}
	})
}

// A look has its time, and the cards it did not come to are the first of the next one: none is said to be unread, and
// none was begun to be moved.
func TestCardsALookDidNotComeToAreReadInTheNextOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBoarded(t)
		var runs []nodes.Run
		for _, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
			b.board.cards["FP-"+n] = "Open"
			runs = append(runs, b.opened("FP-"+n+"-a"))
		}
		b.board.set(func(k *tracker) { k.reading = func() { time.Sleep(50 * time.Second) } })
		b.served(40 * time.Hour)
		// Each has its turn before any has a second one.
		var turns []string
		for _, call := range strings.Split(b.board.take(), ", ") {
			if issue, read := strings.CutPrefix(call, "read "); read && len(turns) < len(runs) && (len(turns) == 0 || turns[len(turns)-1] != issue) {
				if slices.Contains(turns, issue) {
					t.Errorf("%s is read again before the others were: %q", issue, turns)
				}
				turns = append(turns, issue)
			}
		}
		for _, r := range runs {
			c := b.card(r)
			if n := len(b.events(r.ID, external.CardUnread)); n != 0 || c.Column != "Review" || c.Moving != nil || c.Ask != nil {
				t.Errorf("%s: %d, %+v", r.Issue, n, c)
			}
		}
	})
}

// One tracker that is silent takes the whole time of a look, and the cards after the first are told the same of it.
func TestASilentTrackerIsTheReasonForEveryCard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		b.over.keys.put(tracked, tokenOlena)
		runs := []nodes.Run{b.opened("FP-1-a"), b.opened("FP-2-a"), b.opened("FP-3-a")}
		b.board.set(func(k *tracker) { k.hang = "read" })
		// Each start finds all of them due at once.
		for range 4 {
			b.served(4 * time.Minute)
			time.Sleep(12 * time.Hour)
		}
		for _, r := range runs {
			if c := b.card(r); c.Unread != "the board's server did not answer in time" || len(b.events(r.ID, external.CardUnread)) != 1 {
				t.Errorf("%s: %q, said %d times", r.Issue, c.Unread, len(b.events(r.ID, external.CardUnread)))
			}
		}
	})
}

// A Reel without the adapter leaves the board to the one that has it: it says nothing of silence, and takes no yes.
func TestAReelWithoutTokensLeavesABoardOverHTTPAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		b.over.keys.put(tracked, tokenOlena)
		r := b.opened("FP-1-a")
		l := b.boarding()
		l.Tracker, l.Keeper = nil, nil
		stop := run(b.world, l)
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		stop()
		if n := len(b.events(r.ID, external.CardUnread)); n != 0 || b.mcp.asked("open") != 0 || b.board.take() != "" {
			t.Errorf("%d, %s", n, b.mcp.take())
		}
		b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
		if err := l.AllowBoard(b.ctx, b.project, b.text.at[base].Digest); !errors.Is(err, nodes.ErrRefused) {
			t.Error(err)
		}
	})
}

// Without a token no card is read, and what was saved is used at once.
func TestASavedTokenIsUsedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		r := b.opened("FP-1-a")
		l := b.boarding()
		stop := run(b.world, l)
		defer stop()
		time.Sleep(50 * time.Hour)
		synctest.Wait()
		if c := b.card(r); b.board.asked("read") != 0 || !strings.Contains(c.Unread, "no token") {
			t.Fatalf("%s, %+v", b.board.take(), c)
		}
		b.must(l.SaveTracker(b.ctx, b.project, b.text.at[base].Digest, []byte(tokenOlena)))
		time.Sleep(time.Minute)
		synctest.Wait()
		if b.at("FP-1", "Review"); b.card(r).Unread != "" {
			t.Errorf("%+v", b.card(r))
		}
	})
}

// AC-11, AC-13: what a person has to put right on the board is said at once, of the one card it is about. A board that does
// not answer is still given its day.
func TestACardWhosePlaceIsUnclearIsSaidAtOnce(t *testing.T) {
	const twice = "the card stands in several columns of the board at once: leave it one of them"
	unclear := fmt.Errorf("%s: %w", tracked, external.Unclear{Why: twice})
	told := func(b boarded, r nodes.Run) int { return len(b.events(r.ID, external.CardUnread)) }
	t.Run("before a move", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			b := newBoarded(t)
			first := b.opened("FP-1-a")
			b.board.set(func(k *tracker) { k.readErr = errors.New("the board's server did not answer in time") })
			b.served(20 * time.Hour)
			if told(b, first) != 0 {
				t.Errorf("a silent board is told after 20 hours: %q", b.card(first).Unread)
			}
			b.board.set(func(k *tracker) { k.readErr = unclear })
			b.served(time.Hour)
			if c := b.card(first); !strings.Contains(c.Unread, twice) || !c.Unclear || told(b, first) != 1 || b.board.asked("move") != 0 {
				t.Errorf("%+v, said %d times, %v", c, told(b, first), b.board.calls)
			}
			// It answered, so the day of a silence begins anew.
			b.board.set(func(k *tracker) { k.readErr = errors.New("the board's server did not answer in time") })
			b.served(20 * time.Hour)
			if told(b, first) != 1 {
				t.Errorf("the silence before the answer was counted on: %q", b.card(first).Unread)
			}
			b.served(20 * time.Hour)
			if c := b.card(first); told(b, first) != 2 || c.Unclear || !strings.Contains(c.Unread, "in time") {
				t.Errorf("a day of silence after it: %+v, said %d times", c, told(b, first))
			}
			// What is so for every card of the board is written as that.
			b.board.set(func(k *tracker) { k.readErr = external.Unclear{Why: "the board has no column", Board: true} })
			b.served(time.Hour)
			said := b.events(first.ID, external.CardUnread)
			if r, err := external.ReadCard(said[len(said)-1]); err != nil || len(said) != 3 || !r.Unclear || !r.Board || r.Same {
				t.Errorf("%+v %v, said %d times", r, err, len(said))
			}
			b.board.set(func(k *tracker) { k.readErr = nil })
			b.served(time.Hour)
			if b.at("FP-1", "Review"); b.card(first).Unread != "" {
				t.Errorf("%+v", b.card(first))
			}
		})
	})
	t.Run("after a move", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			b := newBoarded(t)
			r := b.opened("FP-1-a")
			b.board.set(func(k *tracker) {
				k.moving = func(string, string) bool { k.readErr = unclear; return true }
			})
			b.served(3 * time.Minute)
			if c := b.card(r); !strings.Contains(c.Unread, twice) || told(b, r) != 1 || b.board.asked("move") != 1 {
				t.Errorf("%q, said %d times, %v", c.Unread, told(b, r), b.board.calls)
			}
			b.board.set(func(k *tracker) { k.readErr = nil })
			b.served(time.Hour)
			if c := b.card(r); c.Unread != "" || c.Ask != nil || !c.ByReel || b.board.asked("move") != 1 {
				t.Errorf("once a person put it right: %+v, %v", c, b.board.calls)
			}
		})
	})
	t.Run("the time runs out behind it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			b := newBoarded(t)
			first, second := b.opened("FP-1-a"), b.opened("FP-2-a")
			n := 0
			b.board.set(func(k *tracker) {
				k.readErr = unclear
				k.reading = func() {
					switch n++; n {
					case 1:
						// Longer than a look may take.
						time.Sleep(4 * time.Minute)
					case 2:
						k.set(func(k *tracker) { k.readErr = nil })
					}
				}
			})
			b.served(10 * time.Minute)
			if one, two := told(b, first), told(b, second); one+two != 1 {
				t.Errorf("a card that was not read is told of another: %d %d", one, two)
			}
		})
	})
}

// What stands in the way now is what the card says, not what did before the token was saved.
func TestACardSaysWhyItIsNotReadNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		r := b.opened("FP-1-a")
		b.board.set(func(k *tracker) { k.readErr = errors.New(tracked + " has nothing there") })
		l := b.boarding()
		stop := run(b.world, l)
		defer stop()
		time.Sleep(50 * time.Hour)
		synctest.Wait()
		since := b.card(r).UnreadAt
		b.must(l.SaveTracker(b.ctx, b.project, b.text.at[base].Digest, []byte(tokenOlena)))
		time.Sleep(48 * time.Hour)
		synctest.Wait()
		if c := b.card(r); !strings.Contains(c.Unread, "has nothing there") || !c.UnreadAt.Equal(since) || len(b.events(r.ID, external.CardUnread)) != 2 {
			t.Errorf("%q since %s, said %d times", c.Unread, c.UnreadAt, len(b.events(r.ID, external.CardUnread)))
		}
	})
}

// AC-02: a section that asks for the token of a program with requests of its own is not allowed, a yes that was given to
// it moves nothing, and a person is told after a day why.
func TestASectionThatMayNotHaveItsTokenIsNotFollowed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newOverHTTP(t)
		b.over.lent = map[string]string{"octocat": "gho_olena"}
		theirs := describeHTTP(t, external.Forward).DeclaredBoard
		theirs.HTTP.Auth.From = "gh"
		setup, err := external.BuildBoard(theirs, nil)
		b.must(err)
		b.text.at[base] = setup
		l := b.boarding()
		now, err := l.ReadBoard(b.ctx, b.project)
		b.must(err)
		if !now.Found || !strings.Contains(now.Problem, "the token of gh goes only with") || now.Setup.HTTP == nil {
			t.Errorf("%+v", now)
		}
		if err := l.AllowBoard(b.ctx, b.project, setup.Digest); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("allowed: %v", err)
		}
		// As if an earlier Reel had taken it.
		b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, setup))
		if _, err := l.AskTracker(b.ctx, b.project); !errors.Is(err, nodes.ErrRefused) || b.board.asked("who") != 0 {
			t.Errorf("asked for whose the token is: %v", err)
		}
		r := b.opened("FP-1-a")
		stop := run(b.world, l)
		time.Sleep(20 * time.Hour)
		synctest.Wait()
		if n := len(b.events(r.ID, external.CardUnread)); n != 0 {
			t.Errorf("%d after 20 hours", n)
		}
		time.Sleep(30 * time.Hour)
		synctest.Wait()
		if c := b.card(r); !strings.Contains(c.Unread, "the token of gh goes only with") || len(b.events(r.ID, external.CardUnread)) != 1 {
			t.Errorf("after two days: %+v", c)
		}
		stop()
		if b.board.asked("open")+b.board.asked("read")+b.board.asked("move") != 0 || len(b.over.lends) != 0 {
			t.Errorf("%q, lent %q", b.board.calls, b.over.lends)
		}
	})
}

// AC-02, AC-03: the cards of a board with the token of a program move as the account of the project, and a right that
// was added to it is used once a person looks again.
func TestABoardWithTheTokenOfAProgramMovesAsTheAccountOfTheProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSettingUp(t)
		s.reach(reach.PullRequest)
		s.must(s.engine(s.store).SetAccount(s.ctx, s.project, "taras-gh"))
		sent, err := s.sendOn(s.onHub(), onHub())
		s.must(err)
		s.board.cards = map[string]string{"BOOK-1": "Todo"}
		r := s.opened("BOOK-1-a")
		s.lands(sent.Text)
		s.board.set(func(k *tracker) { k.readErr = errors.New("gh holds no right to projects") })
		l := s.setting()
		stop := run(s.world, l)
		defer stop()
		time.Sleep(50 * time.Hour)
		synctest.Wait()
		if c := s.card(r); !strings.Contains(c.Unread, "no right to projects") {
			t.Fatalf("%+v", c)
		}
		if slices.ContainsFunc(s.over.lends, func(l string) bool { return l != "gh taras-gh" }) || len(s.over.lends) == 0 {
			t.Errorf("lent %q", s.over.lends)
		}
		s.board.set(func(k *tracker) { k.readErr = nil })
		// The module of that tracker says what the token lacks.
		s.gh.set(func(y *youtrack) { delete(y.owners, "gho_taras") })
		if _, err := l.AskTracker(s.ctx, s.project); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "does not take the token") {
			t.Errorf("%v", err)
		}
		s.gh.set(func(y *youtrack) { y.owners["gho_taras"] = external.Asker{ID: "taras-gh", Login: "taras-gh"} })
		if as, err := l.AskTracker(s.ctx, s.project); err != nil || as != "taras-gh" {
			t.Errorf("%q %v", as, err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if s.at("BOOK-1", "Doing"); s.card(r).Unread != "" {
			t.Errorf("%+v", s.card(r))
		}
	})
}
