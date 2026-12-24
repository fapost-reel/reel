package lead_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// profiled is a world whose autopilot takes the task "a" of a project whose profiles name folders.
func profiled(t *testing.T) *world {
	w := newWorld(t)
	w.source.Untracked = settings.Derived{
		Carry: []settings.DerivedPath{{Path: "node_modules"}, {Path: "web/vendor/pkg"}, {Path: "web/node_modules"}},
		Locks: []string{"package-lock.json"},
	}
	w.queue("a", 0)
	w.autopilot(nodes.Free)
	return w
}

// notes are what the pull request of the run of "a" would say.
func (w *world) notes() []string {
	w.t.Helper()
	runs := w.runs()
	if len(runs) == 0 {
		w.t.Fatal("no run")
	}
	notes, err := w.engine(w.store).Notes(w.ctx, runs[0].ID)
	w.must(err)
	return notes
}

func TestATreeIsGivenWhatTheProfilesName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		// What the team names itself Create has taken already, what lies below it too.
		w.source.Settings.Carry = []string{"node_modules/", "web/vendor"}
		w.trees.left = []workspace.Left{{What: ".env is not taken", Err: errors.New("a detail")}, {What: "vendor may be old"}}
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken("a")
		want := settings.Derived{Carry: []settings.DerivedPath{{Path: "web/node_modules"}}, Locks: []string{"package-lock.json"}}
		if len(w.trees.filled) != 1 || !reflect.DeepEqual(w.trees.filled[0], want) || w.trees.filledFrom[0] != root {
			t.Errorf("filled %+v from %q", w.trees.filled, w.trees.filledFrom)
		}
		if got := w.notes(); !slices.Contains(got, ".env is not taken") || !slices.Contains(got, "vendor may be old") {
			t.Errorf("notes %q", got)
		}
		if len(w.source.Untracked.Carry) != 3 || w.source.Untracked.Carry[0].Path != "node_modules" {
			t.Errorf("what was read was changed: %+v", w.source.Untracked)
		}
	})
}

// A project whose profiles name nothing is as before.
func TestATreeWithNothingToFillSaysNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.hold()
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		w.expectTaken("a")
		if w.said("run.left_out") != 0 || len(w.trees.gone()) != 0 {
			t.Errorf("said %d times, removed %q", w.said("run.left_out"), w.trees.gone())
		}
	})
}

func TestProfilesThatCannotBeReadStartNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		w.source.UntrackedErr = errors.New("git: an object cannot be read")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if len(w.trees.made()) != 0 || len(w.runs()) != 0 || w.projectNow().Suspended != "" {
			t.Errorf("trees %q, %d runs, suspended %q", w.trees.made(), len(w.runs()), w.projectNow().Suspended)
		}
	})
}

// Reel's own copy may be damaged, as for the team's file.
func TestADamagedCopyIsMadeAnewForTheProfiles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		w.source.UntrackedErr = errors.New("git: an object cannot be read")
		b := &bases{commit: freshTip}
		b.mend = func() bool { w.source.UntrackedErr = nil; return true }
		stop := w.withBases(b)
		defer stop()
		settle()
		w.expectTaken("a")
		if b.mended != 1 {
			t.Errorf("mended %d times", b.mended)
		}
	})
}

func TestATreeThatCannotBeFilledIsRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		w.trees.fillErr = errors.New("apfs: not a tree of Reel's")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if len(w.runs()) != 0 || !slices.Equal(w.trees.gone(), w.trees.made()) || !strings.Contains(w.projectNow().Suspended, "A tree for a") {
			t.Errorf("%d runs, removed %q of %q, suspended %q", len(w.runs()), w.trees.gone(), w.trees.made(), w.projectNow().Suspended)
		}
	})
}

func TestAStoppedDaemonWhileATreeIsFilledStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		asked := make(chan struct{}, 1)
		w.trees.filling = func(ctx context.Context) {
			asked <- struct{}{}
			<-ctx.Done()
		}
		stop := w.daemon(w.store)
		settle()
		stop()
		select {
		case <-asked:
		default:
			t.Fatal("control: nothing was filled")
		}
		if len(w.runs()) != 0 || len(w.trees.made()) != 1 || !slices.Equal(w.trees.gone(), w.trees.made()) || w.projectNow().Suspended != "" {
			t.Errorf("%d runs, removed %q of %q, suspended %q", len(w.runs()), w.trees.gone(), w.trees.made(), w.projectNow().Suspended)
		}
	})
}

// unsaid is a store whose journal refuses the words about a tree.
type unsaid struct {
	nodes.Store
	refused *atomic.Int32
}

func (s unsaid) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Write(ctx, func(tx nodes.Tx) error { return fn(unsaidTx{tx, s.refused}) })
}

type unsaidTx struct {
	nodes.Tx
	refused *atomic.Int32
}

func (tx unsaidTx) AppendEvent(e journal.Event) error {
	if e.Type == "run.left_out" {
		tx.refused.Add(1)
		return errors.New("the disk is full")
	}
	return tx.Tx.AppendEvent(e)
}

func TestARunKeepsItsTreeWhenTheWordsAreNotWritten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := profiled(t)
		w.hold()
		w.trees.left = []workspace.Left{{What: ".env is not taken"}}
		refused := new(atomic.Int32)
		stop := w.daemon(unsaid{w.store, refused})
		defer stop()
		settle()
		w.expectTaken("a")
		if refused.Load() != 1 || len(w.trees.gone()) != 0 || w.said("run.left_out") != 0 {
			t.Errorf("refused %d times, removed %q, said %d times", refused.Load(), w.trees.gone(), w.said("run.left_out"))
		}
	})
}
