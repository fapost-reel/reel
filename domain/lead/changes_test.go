package lead_test

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

var fetchedAt = time.Date(2026, 12, 23, 13, 40, 0, 0, time.UTC)

// copyOfMain is a copy of main that holds two commits the run does not.
func copyOfMain() forge.Since {
	return forge.Since{Copy: true, At: fetchedAt, Related: true, Commits: 2, Files: []string{"export.go", "other.go"}}
}

// pausedRun takes a manual run to a pause after its implementation, under a running daemon that
// keeps the copy b of main.
func pausedRun(t *testing.T, w *world, b *bases, level reach.Level) (*lead.Leader, nodes.Run, func()) {
	t.Helper()
	w.reach(level)
	w.pausing("implement")
	l := w.leader(w.store)
	l.Bases = b
	stop := run(w, l)
	t.Cleanup(stop)
	r := w.manual("a")
	settle()
	if got := w.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedPaused {
		t.Fatal(w.state(r.ID))
	}
	return l, w.run(r.ID), stop
}

func changes(t *testing.T, w *world, l *lead.Leader, run string) lead.Changes {
	t.Helper()
	got, err := l.Changes(w.ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (w *world) kept(run string) int { return len(w.events(run, nodes.RunFiles)) }

// What is not known of main is never told as nothing new, and at the level Commit nothing leaves the
// machine for it.
func TestWhatIsNotKnownOfMainIsSaidSo(t *testing.T) {
	silent := fault{executors.Network}
	for name, c := range map[string]struct {
		level          reach.Level
		since          forge.Since
		fetch, compare error
		want           lead.Main
		documents      bool
		asked          int
	}{
		"fetched": {reach.Merge, copyOfMain(), nil, nil,
			lead.Main{State: lead.MainKnown, Compared: true, Commits: 2, At: fetchedAt}, true, 1},
		"the forge is silent": {reach.Merge, copyOfMain(), silent, nil,
			lead.Main{State: lead.MainSilent, Compared: true, Commits: 2, At: fetchedAt}, true, 1},
		"the account is refused": {reach.Merge, copyOfMain(), fault{executors.Authentication}, nil,
			lead.Main{State: lead.MainUnasked, Compared: true, Commits: 2, At: fetchedAt}, true, 1},
		"silent, and no copy": {reach.Merge, forge.Since{}, silent, nil, lead.Main{State: lead.MainSilent}, false, 1},
		"no origin":           {reach.Merge, forge.Since{NoRepository: true}, silent, nil, lead.Main{State: lead.MainNoOrigin}, false, 1},
		"no history in common": {reach.Merge, forge.Since{Copy: true, At: fetchedAt}, nil, nil,
			lead.Main{State: lead.MainUnknown}, true, 1},
		"the copy cannot be read": {reach.Merge, forge.Since{}, nil, errors.New("broken"), lead.Main{State: lead.MainUnknown}, false, 1},
		"the level Commit":        {reach.Commit, copyOfMain(), nil, nil, lead.Main{State: lead.MainLevel}, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.agent.files = map[string]string{"export.go": "100644 1", "mine.go": "100644 2"}
				b := &bases{since: c.since, sinceErr: c.compare, err: c.fetch}
				l, r, _ := pausedRun(t, w, b, c.level)
				// A stage of the run was given a document.
				w.gave(r.ID, knowledge.Given{Object: "1", Path: "RULES.md", Reason: "global"})
				got := changes(t, w, l, r.ID)
				if got.Main != c.want || got.Stop == 0 {
					t.Errorf("%+v", got.Main)
				}
				if got.Documents.Known != c.documents {
					t.Errorf("the documents: %+v", got.Documents)
				}
				same := lead.Listed{}
				if c.want.Compared {
					same = lead.Listed{Known: true, Names: []string{"export.go"}}
				}
				if !reflect.DeepEqual(got.Same, same) || got.Files != lead.FilesSame {
					t.Errorf("%+v, files %s", got.Same, got.Files)
				}
				if b.asked != c.asked || b.compared != c.asked {
					t.Errorf("fetched %d times and compared %d", b.asked, b.compared)
				}
			})
		})
	}
}

// gave records that the first completed attempt of a run was given the documents.
func (w *world) gave(run string, documents ...knowledge.Given) {
	w.t.Helper()
	for _, a := range w.attempts(run) {
		if a.Status == nodes.AttemptCompleted {
			w.must(w.engine(w.store).Gave(w.ctx, a.ID, nodes.Told{Given: documents}))
			return
		}
	}
	w.t.Fatal("no attempt completed")
}

// The documents a run was given are asked about by their hashes, and those that differ are named.
func TestTheDocumentsThatDifferOnMain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		since := copyOfMain()
		b := &bases{since: since}
		l, r, _ := pausedRun(t, w, b, reach.Merge)
		if got := changes(t, w, l, r.ID); !got.Documents.Known || got.Documents.Names != nil {
			t.Errorf("with nothing given: %+v", got.Documents)
		}
		w.gave(r.ID, knowledge.Given{Object: "1", Path: "RULES.md", Reason: "global"},
			knowledge.Given{Object: "2", Path: "features/export.md", Reason: "paths: **"})
		since.Documents = []string{"features/export.md"}
		b.mu.Lock()
		b.since = since
		b.mu.Unlock()
		got := changes(t, w, l, r.ID)
		if !slices.Equal(got.Documents.Names, since.Documents) || !reflect.DeepEqual(b.documents, map[string]string{"RULES.md": "1", "features/export.md": "2"}) {
			t.Errorf("%+v, asked %v", got.Documents, b.documents)
		}
	})
}

// A fetch that does not end holds the answer for a quarter of a minute and takes nothing from the
// other parts of it. It goes on by itself, one for a project, and ends with the daemon.
func TestASlowFetchIsNotWaitedOut(t *testing.T) {
	for name, c := range map[string]struct {
		since forge.Since
		state lead.MainState
	}{
		"with a copy": {copyOfMain(), lead.MainSilent},
		"with none":   {forge.Since{}, lead.MainFetching},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				b := &bases{since: c.since, slow: root}
				l, r, _ := pausedRun(t, w, b, reach.Merge)
				start := time.Now()
				got := changes(t, w, l, r.ID)
				if waited := time.Since(start); waited != 15*time.Second {
					t.Errorf("waited %s", waited)
				}
				if got.Main.State != c.state || got.Main.Compared != c.since.Copy || got.Files != lead.FilesSame {
					t.Errorf("%+v, files %s", got.Main, got.Files)
				}
				changes(t, w, l, r.ID)
				if b.asked != 1 {
					t.Errorf("fetched %d times at once", b.asked)
				}
			})
		})
	}
}

// Resume and Cancel wait for nothing, and nothing begins in the tree before what reads it has ended,
// whether it is the note a pause takes of the files or a look the page asked for.
func TestNoLookAtAPauseIsBesideTheNextAttempt(t *testing.T) {
	for name, act := range map[string]func(w *world, run nodes.Run) error{
		"a resume": func(w *world, r nodes.Run) error { return w.engine(w.store).Resume(w.ctx, r.ID, "") },
		"a cancel": func(w *world, r nodes.Run) error { return w.engine(w.store).Cancel(w.ctx, r.ID, "") },
	} {
		for _, noting := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " while the files are noted", false: " during a look"}[noting], func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					w := newWorld(t)
					var ended *bool
					if noting {
						_, ended = gatedHash(w)
					}
					w.reach(reach.Merge)
					w.pausing("implement")
					l := w.leader(w.store)
					l.Bases = &bases{since: copyOfMain()}
					t.Cleanup(run(w, l))
					r := w.manual("a")
					// Not as long as a look may take: the note is still being taken.
					time.Sleep(2 * time.Second)
					synctest.Wait()
					if got := w.run(r.ID); got.Need != nodes.NeedPaused {
						t.Fatal(w.state(r.ID))
					}
					said := make(chan error, 1)
					if noting {
						if w.agent.listed != 1 || w.kept(r.ID) != 0 {
							t.Fatalf("the files are not being noted: listed %d times, kept %d", w.agent.listed, w.kept(r.ID))
						}
					} else {
						_, ended = gatedHash(w)
						go func() {
							_, err := l.Changes(w.ctx, r.ID)
							said <- err
						}()
						synctest.Wait()
					}
					early := false
					w.agent.started = func(executors.Request) { early = early || !*ended }
					before, kept, start := len(w.agent.requests()), w.kept(r.ID), time.Now()
					w.must(act(w, r))
					if time.Since(start) != 0 {
						t.Error("the press waited")
					}
					time.Sleep(2 * time.Second)
					synctest.Wait()
					if !*ended || early {
						t.Fatalf("the look ended: %t, an attempt began beside it: %t", *ended, early)
					}
					if w.kept(r.ID) != kept {
						t.Error("the files of a pause that is over were noted")
					}
					if !noting {
						if err := <-said; !errors.Is(err, nodes.ErrRefused) {
							t.Errorf("a run that moved on was answered: %v", err)
						}
					}
					settle()
					if w.run(r.ID).Status == nodes.RunCompleted && len(w.agent.requests()) == before {
						t.Error("nothing went on")
					}
				})
			})
		}
	}
}

// A look that the page asks for while the files are being noted waits for the note: it neither ends
// it nor answers without it, whether it comes before the daemon saw the pause or after.
func TestALookWaitsForTheNoteOfTheFiles(t *testing.T) {
	for name, early := range map[string]bool{"before the daemon saw the pause": true, "after": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				release, _ := gatedHash(w)
				w.reach(reach.Merge)
				l := w.leader(w.store)
				l.Bases = &bases{since: copyOfMain()}
				t.Cleanup(run(w, l))
				settle()
				r := w.manual("a")
				w.must(w.engine(w.store).Pause(w.ctx, r.ID, ""))
				if !early {
					time.Sleep(time.Second)
					synctest.Wait()
				}
				answer := make(chan lead.Changes, 1)
				go func() {
					out, _ := l.Changes(w.ctx, r.ID)
					answer <- out
				}()
				time.Sleep(time.Second)
				synctest.Wait()
				select {
				case got := <-answer:
					t.Fatalf("answered beside the note: %+v", got)
				default:
				}
				close(release)
				if got := <-answer; got.Files != lead.FilesSame || w.kept(r.ID) != 1 {
					t.Errorf("%+v, kept %d", got, w.kept(r.ID))
				}
			})
		})
	}
}

// What the files were when the pause began is the measure: a half written file of a failed attempt
// or of a script is not somebody's edit, and what was never noted is not known.
func TestTheFilesAreHeldToThePause(t *testing.T) {
	t.Run("only what changed during it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.tree, w.agent.files = "half-written", map[string]string{"a.go": "100644 1", "b.go": "100644 2"}
			l, r, _ := pausedRun(t, w, &bases{since: copyOfMain()}, reach.Merge)
			if got := changes(t, w, l, r.ID); got.Files != lead.FilesSame || got.Changed != nil || w.kept(r.ID) != 1 {
				t.Errorf("%+v, kept %d", got, w.kept(r.ID))
			}
			w.agent.tree, w.agent.files = "edited", map[string]string{"a.go": "100644 9", "c.go": "100755 3"}
			before := w.lastSeq()
			got := changes(t, w, l, r.ID)
			if got.Files != lead.FilesDifferent || !slices.Equal(got.Changed, []string{"a.go", "b.go", "c.go"}) {
				t.Errorf("%+v", got)
			}
			if w.lastSeq() != before || len(w.box.stopped) != 0 {
				t.Error("looking wrote or stopped something")
			}
			// The next pause has its own.
			w.pausing("verify")
			w.must(w.engine(w.store).Resume(w.ctx, r.ID, ""))
			settle()
			if got := changes(t, w, l, r.ID); got.Files != lead.FilesSame || w.kept(r.ID) != 2 {
				t.Errorf("%+v, kept %d", got, w.kept(r.ID))
			}
		})
	})

	t.Run("too many to name", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.files = map[string]string{}
			for i := range 2001 {
				w.agent.files[strconv.Itoa(i)] = "100644 1"
			}
			l, r, _ := pausedRun(t, w, &bases{since: copyOfMain()}, reach.Merge)
			if got := changes(t, w, l, r.ID); got.Files != lead.FilesSame || got.Same.Known || got.Untouched {
				t.Errorf("%+v", got)
			}
			w.agent.tree = "edited"
			if got := changes(t, w, l, r.ID); got.Files != lead.FilesDifferent || got.Changed != nil {
				t.Errorf("%+v", got)
			}
		})
	})

	for name, c := range map[string]struct {
		before, after func(w *world)
		want          lead.Files
	}{
		"a tree that could not be listed when the pause began": {func(w *world) { w.agent.hashErr = errors.New("git broke") }, func(w *world) { w.agent.hashErr = nil }, lead.FilesUnkept},
		"a tree that cannot be listed now":                     {func(*world) {}, func(w *world) { w.agent.hashErr = errors.New("git broke") }, lead.FilesUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				c.before(w)
				l, r, _ := pausedRun(t, w, &bases{since: copyOfMain()}, reach.Merge)
				c.after(w)
				if got := changes(t, w, l, r.ID); got.Files != c.want || got.Changed != nil {
					t.Errorf("%+v", got)
				}
			})
		})
	}

	t.Run("a pause that an earlier daemon did not note", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.files = map[string]string{"a.go": "100644 1"}
			r := w.manual("a")
			w.must(w.engine(w.store).Pause(w.ctx, r.ID, ""))
			l := w.leader(w.store)
			l.Bases = &bases{since: copyOfMain()}
			t.Cleanup(run(w, l))
			settle()
			if got := changes(t, w, l, r.ID); got.Files != lead.FilesUnkept || got.Same.Known || got.Untouched || w.kept(r.ID) != 0 {
				t.Errorf("%+v, kept %d", got, w.kept(r.ID))
			}
		})
	})

	t.Run("a run that is not paused is not looked at", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.agent.do = holding("implement")
			r := w.manual("a")
			l := w.leader(w.store)
			defer run(w, l)()
			settle()
			if _, err := l.Changes(w.ctx, r.ID); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%v", err)
			}
		})
	})
}

// A run with no attempt, one that replaced another for its class and one that waits before the stage
// Reel carries itself have their files noted all the same.
func TestEveryPauseNotesTheFiles(t *testing.T) {
	noted := func(t *testing.T, w *world, l *lead.Leader, run string) {
		t.Helper()
		if got := changes(t, w, l, run); got.Files != lead.FilesSame || w.kept(run) != 1 {
			t.Errorf("%+v, kept %d", got, w.kept(run))
		}
	}

	t.Run("no attempt yet", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.unasked()
			l := w.leader(w.store)
			t.Cleanup(run(w, l))
			settle()
			r := w.manual("a")
			w.must(w.engine(w.store).Pause(w.ctx, r.ID, ""))
			settle()
			if len(w.attempts(r.ID)) != 0 {
				t.Fatal(w.state(r.ID))
			}
			noted(t, w, l, r.ID)
			if got := changes(t, w, l, r.ID); !got.Untouched {
				t.Errorf("%+v", got)
			}
		})
	})

	t.Run("before the sending, whose runtime keeps no trees", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.pausing("consolidate")
			l := w.leader(w.store)
			l.Runtimes[executors.Reel] = struct{ executors.Runtime }{w.agent}
			t.Cleanup(run(w, l))
			settle()
			r := w.manual("a")
			settle()
			if got := w.run(r.ID); got.Need != nodes.NeedPaused {
				t.Fatal(w.state(r.ID))
			}
			noted(t, w, l, r.ID)
		})
	})

	t.Run("the run that replaced one for another class", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.source.Proc = processtest.Classes()
			w.agent.do = func(req executors.Request) turn {
				if req.Stage != "analyze" {
					return turn{}
				}
				return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# Spec\n")}}
			}
			w.pausing("analyze")
			l := w.leader(w.store)
			t.Cleanup(run(w, l))
			settle()
			first := w.auto("a", nodes.Free)
			settle()
			next := w.following(first.ID)
			if got := w.run(next); got.Need != nodes.NeedPaused {
				t.Fatal(w.state(next))
			}
			noted(t, w, l, next)
		})
	})
}

// following is the run that replaced a run.
func (w *world) following(run string) (next string) {
	w.t.Helper()
	old := w.run(run)
	w.read(func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: old.Project})
		for _, r := range runs {
			if r.Previous == run {
				next = r.ID
			}
		}
		return err
	})
	if next == "" {
		w.t.Fatal(w.state(run))
	}
	return next
}
