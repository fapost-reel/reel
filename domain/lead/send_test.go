package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

var other = strings.Repeat("b", 64)

func (w *world) send(run, digest string) {
	w.t.Helper()
	w.must(w.engine(w.store).Send(w.ctx, run, digest, false))
}

func (w *world) waitsToSend(run string) {
	w.t.Helper()
	if got := w.run(run); got.Status != nodes.RunWaiting || got.Need != nodes.NeedSend {
		w.t.Fatalf("not waiting to be seen: %s", w.state(run))
	}
}

// The stop before ship is for a person in every mode, costs nothing and is no failure.
func TestTheStopBeforeShip(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		t.Run(string(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Ask)
				var r nodes.Run
				if mode == nodes.Off {
					r = w.manual("a")
				} else {
					r = w.auto("a", mode)
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.waitsToSend(r.ID)
				e := w.engine(w.store)
				if mode == nodes.Stops {
					w.must(e.SetRunMode(w.ctx, r.ID, nodes.AutopilotFree))
					settle()
					w.waitsToSend(r.ID)
				}
				var p nodes.Project
				w.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(w.project); return err })
				if p.Failures != 0 || len(w.shipped()) != 0 || len(w.attempts(r.ID)) != 4 {
					t.Fatalf("%d failures, %s", p.Failures, w.state(r.ID))
				}
				for _, bad := range []string{"", "a", strings.ToUpper(digest), strings.Repeat("g", 64)} {
					if err := e.Send(w.ctx, r.ID, bad, false); !errors.Is(err, nodes.ErrRefused) {
						t.Errorf("%q was taken: %v", bad, err)
					}
				}
				if err := e.Repeat(w.ctx, r.ID); !errors.Is(err, nodes.ErrRefused) {
					t.Errorf("repeated: %v", err)
				}
				w.send(r.ID, digest)
				if err := e.Send(w.ctx, r.ID, digest, false); !errors.Is(err, nodes.ErrRefused) {
					t.Errorf("a second yes: %v", err)
				}
				settle()
				if got := w.run(r.ID); got.Status != nodes.RunCompleted || len(w.shipped()) != 1 {
					t.Fatalf("after the yes: %s", w.state(r.ID))
				}
			})
		})
	}
}

func TestCancelClosesAStopBeforeShip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.must(w.engine(w.store).Cancel(w.ctx, r.ID, "no"))
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunCancelled || len(w.shipped()) != 0 {
			t.Fatal(w.state(r.ID))
		}
		if err := w.engine(w.store).Send(w.ctx, r.ID, digest, false); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a yes to a closed run: %v", err)
		}
	})
}

// A yes is for what was shown. When that is no longer what would be sent, it is asked again, and no
// attempt is spent on finding that out.
func TestAYesIsForWhatWasShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		r := w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.outbox.set(func(o *outbox) { o.digest = other })
		w.send(r.ID, digest)
		settle()
		w.waitsToSend(r.ID)
		if len(w.shipped()) != 0 || len(w.attempts(r.ID)) != 4 {
			t.Fatal(w.state(r.ID))
		}
		w.send(r.ID, other)
		settle()
		if sent := w.shipped(); len(sent) != 1 || sent[0].Run.Shown != other {
			t.Fatal(w.state(r.ID))
		}
	})
}

// Ship fails and is repeated. The yes stands while what would be sent is what was shown; when the
// ship refused because it is not, the person is asked anew and gets through.
func TestARepeatedShipAndTheYes(t *testing.T) {
	failing := func(w *world, kind executors.ErrorKind) {
		w.agent.do = func(req executors.Request) turn {
			if req.Stage == process.Ship && len(w.shipped()) == 1 {
				return turn{result: &executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: kind, Message: "no"}}}
			}
			return turn{}
		}
	}
	for name, c := range map[string]struct {
		change func(*outbox)
		asked  bool
	}{
		"the same as shown":          {change: func(*outbox) {}},
		"the preview cannot be made": {change: func(o *outbox) { o.noPreview = errors.New("no network"); o.digest = other }},
		"not what was shown":         {change: func(o *outbox) { o.digest = other }, asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Ask)
				failing(w, executors.Network)
				r := w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				w.send(r.ID, digest)
				settle()
				if got := w.run(r.ID); got.Need != nodes.NeedAttempts {
					t.Fatal(w.state(r.ID))
				}
				w.outbox.set(c.change)
				w.must(w.engine(w.store).Repeat(w.ctx, r.ID))
				settle()
				yes := digest
				if c.asked {
					w.waitsToSend(r.ID)
					yes = other
					w.send(r.ID, yes)
					settle()
				}
				sent := w.shipped()
				if len(sent) != 2 || sent[1].Run.Shown != yes || w.run(r.ID).Status != nodes.RunCompleted {
					t.Fatal(w.state(r.ID))
				}
			})
		})
	}
}

// A preview names what goes as far as the run may go now, and only a run that waits has one.
func TestPreviewOfAWaitingRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		r := w.manual("a")
		l := w.leader(w.store)
		if _, err := l.Preview(w.ctx, r.ID); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("of a running run: %v", err)
		}
		stop := run(w, l)
		defer stop()
		settle()
		w.reach(reach.Branch)
		got, err := l.Preview(w.ctx, r.ID)
		w.must(err)
		last := w.outbox.previews[len(w.outbox.previews)-1]
		if got.Digest != digest || last.Run.Reach != reach.Branch || last.Run.Shown != "" || last.Stage != process.Ship || len(last.Inputs) != 5 {
			t.Errorf("%+v from %+v", got, last.Run)
		}
	})
}

// A start asks whether the work can be taken as far as the run would take it.
func TestAStartAsksForTheLevel(t *testing.T) {
	for level, want := range map[reach.Level]reach.Level{
		reach.Ask: reach.PullRequest, reach.Commit: reach.Commit, reach.Merge: reach.Merge,
	} {
		w := newWorld(t)
		w.reach(level)
		w.task("a")
		r, err := w.leader(w.store).StartManual(w.ctx, w.project, "a")
		w.must(err)
		if len(w.outbox.levels) != 1 || w.outbox.levels[0] != want || r.Reach != level {
			t.Errorf("%s: asked for %v, the run has %q", level, w.outbox.levels, r.Reach)
		}
	}
}

func TestWhyAPullRequestIsNotMerged(t *testing.T) {
	refused := errors.Join(forge.ErrRefused)
	for name, c := range map[string]struct {
		change func(*outbox)
		after  time.Duration
		// want is what the reason says; "" means merged.
		want   string
		merges int
	}{
		"closed": {change: func(o *outbox) { o.state.Closed = true }, want: "closed"},
		"draft":  {change: func(o *outbox) { o.state.Draft = true }, want: "draft"},
		"other":  {change: func(o *outbox) { o.state.Head = strings.Repeat("9", 40) }, want: "another commit"},
		// A route with no reader has no run resolve it.
		"conflict":  {change: func(o *outbox) { o.state.Conflict, o.conflict = true, true }, want: "conflicts"},
		"failed":    {change: func(o *outbox) { o.state.Failed, o.state.Passed = 1, 1 }, want: "a check failed"},
		"no checks": {change: func(o *outbox) {}, after: 2 * time.Minute, want: "no check ran"},
		"pending":   {change: func(o *outbox) { o.state.Pending, o.state.Passed = 1, 1 }, after: 30 * time.Minute, want: "within 30 minutes"},
		"blocked":   {change: func(o *outbox) { o.state.Passed, o.state.Blocked = 1, true }, want: "review or another rule"},
		"refused": {change: func(o *outbox) {
			o.state.Passed = 1
			o.mergeErrs = []error{refused}
		}, want: "GitHub refused to merge", merges: 1},
		"the base moved": {change: func(o *outbox) {
			o.state.Passed = 1
			o.mergeErrs = []error{fault{executors.Network}}
		}, after: 30 * time.Second, merges: 2},
		"never answers": {change: func(o *outbox) { o.stateErr = errors.New("no network") }, after: 30 * time.Minute, want: "GitHub could not be asked"},
		"answers later": {change: func(o *outbox) {
			o.state.Passed = 1
			o.stateErrs = []error{errors.New("no network"), forge.ErrUnknown}
		}, after: time.Minute, merges: 1},
		"a lost merge": {change: func(o *outbox) {
			o.state.Passed = 1
			o.mergeErrs = []error{forge.ErrUnknown}
		}, after: 30 * time.Second, merges: 2},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Merge)
				w.outbox.set(c.change)
				r := w.auto("a", nodes.Free)
				started := time.Now()
				stop := w.daemon(w.store)
				defer stop()
				time.Sleep(c.after + time.Minute)
				synctest.Wait()
				events := w.events(r.ID, "pull.")
				// The watch gives up what was closed.
				if name == "closed" {
					if len(w.events(r.ID, nodes.PullUnwatched)) != 1 {
						t.Errorf("still watched: %+v", events)
					}
					events = slices.DeleteFunc(events, func(e journal.Event) bool { return e.Type == nodes.PullUnwatched })
				}
				// Without stops Reel says with some ends that it is to look again.
				events = slices.DeleteFunc(events, func(e journal.Event) bool { return e.Type == "pull.looks" })
				if len(events) != 1 || len(w.outbox.merged) != c.merges {
					t.Fatalf("events %+v, asked to merge %d times, %s", events, len(w.outbox.merged), w.state(r.ID))
				}
				if e := events[0]; c.want == "" && e.Type != lead.PullMerged || c.want != "" && (e.Type != lead.PullLeft || !strings.Contains(e.Reason, c.want)) {
					t.Errorf("%s %q", e.Type, e.Reason)
				}
				// Nothing is given up on before its time.
				if at := events[0].RecordedAt.Sub(started); at < c.after {
					t.Errorf("after %s", at)
				}
			})
		})
	}
}

func TestALoweredLevelStopsAMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Pending = 1 })
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		time.Sleep(time.Minute)
		w.reach(reach.PullRequest)
		w.outbox.set(func(o *outbox) { o.state.Pending, o.state.Passed = 0, 1 })
		settle()
		left := w.events(r.ID, lead.PullLeft)
		if len(left) != 1 || !strings.Contains(left[0].Reason, "no longer Merge") || len(w.outbox.merged) != 0 {
			t.Errorf("%+v, %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
		// Raised again, what was left stays left.
		w.reach(reach.Merge)
		settle()
		if len(w.events(r.ID, "pull.")) != 1 || len(w.outbox.merged) != 0 {
			t.Errorf("%+v, %v", w.events(r.ID, "pull."), w.outbox.merged)
		}
	})
}

// The checkout's note says where the work went, which the level decides.
func TestTheNoteSaysWhereTheWorkIs(t *testing.T) {
	for want, pull := range map[string]artifacts.PullRequestContent{
		"in the pull request":           {URL: "https://example.invalid/pull/1", Number: 1, Branch: "b"},
		"in the branch b on GitHub":     {Branch: "b"},
		"in the local branch reel/a-12": {Branch: "reel/a-12", Local: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			pull.Commit = strings.Repeat("0", 40)
			content, err := artifacts.EncodePullRequest(pull)
			w.must(err)
			w.agent.do = func(req executors.Request) turn {
				if req.Stage != process.Ship {
					return turn{}
				}
				return turn{result: &executors.Result{Status: executors.Completed, Kind: req.Output, Artifact: content}}
			}
			w.trees.changes = []string{"a.go"}
			r := w.manual("a")
			stop := w.daemon(w.store)
			defer stop()
			settle()
			w.send(r.ID, digest)
			settle()
			said := w.events(r.ID, "checkout.")
			if len(said) != 1 || !strings.Contains(said[0].Reason, want) {
				t.Errorf("%q: %+v, %s", want, said, w.state(r.ID))
			}
		})
	}
}

// The stop could not be written: the run is looked at again and stops all the same.
func TestAStopThatCouldNotBeWrittenIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		r := w.manual("a")
		e := w.engine(w.store)
		for range 4 {
			list := w.nodesOf(r.ID)
			last := list[len(list)-1]
			a, err := e.Claim(w.ctx, last.ID)
			w.must(err)
			stage, _ := r.Route.Stage(last.Stage)
			w.must(e.Finish(w.ctx, a.ID, executors.Result{Status: executors.Completed, Kind: stage.Output, Artifact: content(stage.Output), Usage: usage}))
		}
		// The first write is the recovery's own, the second the stop.
		store := &full{Store: w.store}
		store.writes.Store(2)
		stop := w.daemon(store)
		defer stop()
		settle()
		w.waitsToSend(r.ID)
		if len(w.shipped()) != 0 || store.writes.Load() > 0 {
			t.Fatal(w.state(r.ID))
		}
	})
}

// What the route left out reaches ship, in the preview and in what is sent.
func TestShipIsToldWhatTheRouteLeftOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.reach(reach.Ask)
		// The world's route and settings: a project whose checks Reel runs.
		route := w.source.Proc.Routes[process.T1]
		route.Depth = process.Hotfix
		w.source.Proc.Depths = map[process.Depth]process.Routes{process.Hotfix: {process.T1: route}}
		w.task("a")
		w.tasks.MarkHotfix("a")
		r, err := w.engine(w.store).StartManual(w.ctx, w.project, "a", head)
		w.must(err)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if _, err := w.leader(w.store).Preview(w.ctx, r.ID); err != nil {
			t.Fatal(err)
		}
		w.send(r.ID, digest)
		settle()
		last, sent := w.outbox.previews[len(w.outbox.previews)-1], w.shipped()
		if len(sent) != 1 || len(sent[0].Run.Notes) != 1 || !slices.Equal(last.Run.Notes, sent[0].Run.Notes) {
			t.Errorf("%q, %+v", last.Run.Notes, sent)
		}
	})
}

// A green CI does not say that it ran what was left to it: the autopilot asks a person before the
// merge of such a run, and before no other.
func TestARunWithALeftCheckIsNotMergedUnasked(t *testing.T) {
	for name, c := range map[string]struct {
		left bool
		mode nodes.Switch
	}{"a check left": {true, nodes.Stops}, "a check left, without stops": {true, nodes.Free},
		"none left": {false, nodes.Free}, "none left, with stops": {false, nodes.Stops}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.accessed()
				w.source.Settings = settings.Team{Profiles: []string{"go"}}
				if c.left {
					w.leaves()
				}
				w.reach(reach.Merge)
				w.outbox.set(func(o *outbox) { o.state.Passed = 1 })
				r := w.auto("a", c.mode)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				// Without stops a check left to CI asks nobody.
				if !c.left || c.mode == nodes.Free {
					if len(w.outbox.merged) != 1 {
						t.Fatalf("not merged: %s", w.state(r.ID))
					}
					return
				}
				w.asks(r.ID)
				w.allow(r.ID)
				settle()
				time.Sleep(2 * time.Minute)
				synctest.Wait()
				if len(w.outbox.merged) != 1 {
					t.Fatalf("not merged after the yes: %s", w.state(r.ID))
				}
			})
		})
	}
}

// The last verification of a run says what is left: one that left nothing after one that did asks
// nobody before the merge.
func TestALaterVerificationThatLeftNothingAsksNobody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		// The route with repairs, ending in the stage that sends.
		w.source.Proc = processtest.Classes()
		route := w.source.Proc.Routes[process.T1]
		ship := processtest.Shipping(process.T1).Stages
		route.Stages = append(route.Stages, ship[len(ship)-1])
		w.source.Proc.Routes[process.T1] = route
		w.source.Settings = settings.Team{Profiles: []string{"go"}}
		turns := 0
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != "verify" {
				return turn{}
			}
			if turns++; turns == 1 {
				first := leaving()
				first.result.Artifact = []byte(strings.NewReplacer("result: passed", "result: failed",
					"- proven | the brief | go test", "- broken | AC-01 | the second file is missed").Replace(string(first.result.Artifact)))
				return first
			}
			return turn{}
		}
		w.reach(reach.Merge)
		w.outbox.set(func(o *outbox) { o.state.Passed = 1 })
		r := w.auto("a", nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		said := w.events(r.ID, "checks.left")
		if turns != 2 || len(said) != 2 || said[1].Reason != "" || len(w.leftBy(r.ID)) != 0 || len(w.outbox.merged) != 1 {
			t.Fatalf("%d turns, said %+v, merged %d: %s", turns, said, len(w.outbox.merged), w.state(r.ID))
		}
	})
}
