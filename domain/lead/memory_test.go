package lead_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// kept are the files of what was said, each by its path in the data directory.
func kept(t *testing.T, l *lead.Leader) (out []string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(l.Data, "talks"), func(path string, e fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if e.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s is %v", path, info.Mode().Perm())
		}
		if !e.IsDir() {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// talkedAbout is a manual run whose analysis works until it is let, so that it can be talked about again
// and again.
func talkedAbout(t *testing.T) (d *dialogs, l *lead.Leader, r nodes.Run, done func()) {
	d, l = newTalks(t)
	d.unasked()
	release := d.gate("analyze")
	r = d.manual("a")
	stop := run(d.world, l)
	settle()
	return d, l, r, func() {
		release()
		stop()
	}
}

// say has a conversation about the run in which memory is what was said, and returns what the
// conversation was given to go on with.
func (d *dialogs) say(l *lead.Leader, run, memory string) string {
	d.t.Helper()
	d.talker.memory = []byte(memory)
	c, name := d.discuss(l, run, "analyze")
	given := string(d.heard().Memory)
	d.must(l.EndTalk(d.ctx, run, name))
	d.must(c.Close(d.ctx))
	return given
}

func TestAMemoryHoldsNoSecret(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, r, done := talkedAbout(t)
		defer done()
		if got := d.say(l, r.ID, "first"); got != "" {
			t.Errorf("a first conversation was given %q", got)
		}
		if got := d.say(l, r.ID, "the key is AKIAABCDEFGHIJKLMNOP"); got != "first" {
			t.Errorf("given %q", got)
		}
		if note := l.TalkNote(r.ID); !strings.Contains(note, "secret") || strings.Contains(note, "AKIA") {
			t.Errorf("note %q", note)
		}
		// What was kept before stays.
		if got := d.say(l, r.ID, "third"); got != "first" {
			t.Errorf("given %q", got)
		}
		for _, path := range kept(t, l) {
			content, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(content), "AKIA") {
				t.Errorf("%s: %v %s", path, err, content)
			}
		}
		if l.TalkNote(r.ID) != "" {
			t.Errorf("the note of the one before stays: %q", l.TalkNote(r.ID))
		}
	})
}

func TestAMemoryEndsWithItsTask(t *testing.T) {
	t.Run("a cancel", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, r, done := talkedAbout(t)
			defer done()
			d.say(l, r.ID, "first")
			if !l.Continues(d.ctx, d.project, "a") || len(kept(t, l)) == 0 {
				t.Fatal("nothing is kept")
			}
			d.must(l.Engine.Cancel(d.ctx, r.ID, ""))
			settle()
			if l.Continues(d.ctx, d.project, "a") || len(kept(t, l)) != 0 {
				t.Errorf("kept after the cancel: %v, %s", kept(t, l), d.state(r.ID))
			}
		})
	})
	t.Run("the setting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, r, done := talkedAbout(t)
			defer done()
			d.say(l, r.ID, "first")
			d.must(l.Engine.SetConversations(d.ctx, d.project, nodes.NewConversation))
			settle()
			if len(kept(t, l)) != 0 {
				t.Errorf("kept: %v", kept(t, l))
			}
			if got := d.say(l, r.ID, "second"); got != "" || d.heard().Keep || len(kept(t, l)) != 0 {
				t.Errorf("given %q, keep %v, kept %v", got, d.heard().Keep, kept(t, l))
			}
		})
	})
	t.Run("changed while talking", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l, r, done := talkedAbout(t)
			defer done()
			d.talker.memory = []byte("first")
			_, name := d.discuss(l, r.ID, "analyze")
			d.must(l.Engine.SetConversations(d.ctx, d.project, nodes.NewConversation))
			d.must(l.EndTalk(d.ctx, r.ID, name))
			if len(kept(t, l)) != 0 {
				t.Errorf("kept: %v", kept(t, l))
			}
		})
	})
	t.Run("a merge", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			d.reach(reach.Merge)
			d.outbox.set(func(o *outbox) { o.state.Pending = 1 })
			r := d.auto("a", nodes.Free)
			defer run(d.world, l)()
			time.Sleep(time.Minute)
			synctest.Wait()
			d.talker.memory = []byte("first")
			c, _ := d.discuss(l, r.ID, "implement")
			d.must(c.Close(d.ctx))
			// Left open because of the conversation that broke off: the merge is still waited for.
			settle()
			if !l.Continues(d.ctx, d.project, "a") {
				t.Fatalf("gone while the merge is waited for: %+v", d.events(r.ID, "pull."))
			}
			left := d.events(r.ID, lead.PullLeft)
			if len(left) != 1 {
				t.Fatalf("%+v", d.events(r.ID, "pull."))
			}
			d.outbox.set(green)
			d.must(l.Engine.CheckAgain(d.ctx, r.ID, left[0].Seq))
			settle()
			if len(d.events(r.ID, lead.PullMerged)) != 1 || l.Continues(d.ctx, d.project, "a") || len(kept(t, l)) != 0 {
				t.Errorf("kept after the merge: %v, %+v", kept(t, l), d.events(r.ID, "pull."))
			}
		})
	})
}

// dialog has a conversation about a new task in which memory is what was said.
func (d *dialogs) dialog(l *lead.Leader, name, previous, memory string) string {
	d.t.Helper()
	d.talker.memory = []byte(memory)
	c, err := l.Talk(d.ctx, d.project, name, previous, "Title: t\n", false)
	if err != nil {
		d.t.Fatal(err)
	}
	given := string(d.heard().Memory)
	d.talker.last.end([]byte(`{"title":"t","goal":"g"}`))
	d.must(c.Close(d.ctx))
	return given
}

func TestATaskTakesItsOwnTalk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		defer run(d.world, l)()
		settle()
		d.dialog(l, "dialog-ONE", "", "of the first")
		if !d.heard().Keep {
			t.Error("a dialog keeps nothing")
		}
		d.dialog(l, "dialog-TWO", "", "of the second")
		// The second goes on from the first.
		if got := d.dialog(l, "dialog-THREE", "dialog-ONE", "of the third"); got != "of the first" {
			t.Errorf("given %q", got)
		}
		d.task("b")
		l.Adopt(d.ctx, d.project, "b", "dialog-TWO")
		l.Adopt(d.ctx, d.project, "c", "dialog-TWO")
		l.Adopt(d.ctx, "another", "d", "dialog-THREE")
		l.Adopt(d.ctx, d.project, "e", "../task/b")
		for task, want := range map[string]bool{"b": true, "c": false, "d": false, "e": false} {
			if got := l.Continues(d.ctx, d.project, task); got != want {
				t.Errorf("%s continues: %v", task, got)
			}
		}
		// A task takes over a dialog that is still open, as it ends.
		d.talker.memory = []byte("of the fourth")
		c, err := l.Talk(d.ctx, d.project, "dialog-FOUR", "", "Title: t\n", false)
		if err != nil {
			t.Fatal(err)
		}
		d.task("f")
		l.Adopt(d.ctx, d.project, "f", "dialog-FOUR")
		d.must(c.Close(d.ctx))
		if !l.Continues(d.ctx, d.project, "f") {
			t.Error("f lost its dialog")
		}
		// One that no task takes is gone after a day.
		before := len(kept(t, l))
		time.Sleep(25 * time.Hour)
		synctest.Wait()
		if got := len(kept(t, l)); got != before-1 || !l.Continues(d.ctx, d.project, "b") {
			t.Errorf("%d kept, then %d: %v", before, got, kept(t, l))
		}
		if got := d.dialog(l, "dialog-FIVE", "dialog-THREE", "x"); got != "" {
			t.Errorf("given %q after a day", got)
		}
	})
}

// The page of a dialog is gone when it turns out that nothing was kept, so the first conversation
// about the task says it.
func TestATaskIsToldThatItsDialogWasNotKept(t *testing.T) {
	for _, open := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			d, l := newTalks(t)
			defer run(d.world, l)()
			settle()
			d.talker.memoryErr = errors.New("the session is too large")
			c, err := l.Talk(d.ctx, d.project, "dialog-ONE", "", "Title: t\n", false)
			if err != nil {
				t.Fatal(err)
			}
			if open {
				l.Adopt(d.ctx, d.project, "a", "dialog-ONE")
			}
			d.must(c.Close(d.ctx))
			if !open {
				l.Adopt(d.ctx, d.project, "a", "dialog-ONE")
			}
			d.talker.memoryErr = nil
			r := d.manual("a")
			settle()
			_, talk := d.discuss(l, r.ID, "analyze")
			if note := l.TalkNote(r.ID); !strings.Contains(note, "too large") {
				t.Errorf("adopted while open %v: told %q", open, note)
			}
			d.must(l.EndTalk(d.ctx, r.ID, talk))
		})
	}
}

// One that went on from an earlier dialog leaves what was said before, and it is said that the rest is
// missing.
func TestATaskIsToldThatTheEndOfItsDialogIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		defer run(d.world, l)()
		settle()
		d.dialog(l, "dialog-ONE", "", "of the first")
		d.talker.memoryErr = errors.New("the session is too large")
		d.dialog(l, "dialog-TWO", "dialog-ONE", "")
		l.Adopt(d.ctx, d.project, "a", "dialog-TWO")
		d.talker.memoryErr = nil
		r := d.manual("a")
		settle()
		d.discuss(l, r.ID, "analyze")
		if note := l.TalkNote(r.ID); !strings.Contains(note, "too large") || string(d.heard().Memory) != "of the first" {
			t.Errorf("told %q, given %q", note, d.heard().Memory)
		}
	})
}

func TestABrokenMemoryStartsAnew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l, r, done := talkedAbout(t)
		defer done()
		d.say(l, r.ID, "first")
		files := kept(t, l)
		if len(files) != 1 {
			t.Fatal(files)
		}
		d.must(os.Chmod(files[0], 0o000))
		d.talker.memory = []byte("second")
		c, name := d.discuss(l, r.ID, "analyze")
		if got := d.heard().Memory; got != nil {
			t.Errorf("given %q", got)
		}
		if note := l.TalkNote(r.ID); note == "" || strings.Contains(note, l.Data) {
			t.Errorf("note %q", note)
		}
		d.must(l.EndTalk(d.ctx, r.ID, name))
		d.must(c.Close(d.ctx))
		if got := d.say(l, r.ID, "third"); got != "second" {
			t.Errorf("given %q", got)
		}
	})
}

// What was said in a disconnected project waits for it, as its records do.
func TestAMemoryOutlivesADisconnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		stop := run(d.world, l)
		settle()
		d.dialog(l, "dialog-ONE", "", "of the first")
		files := kept(t, l)
		if len(files) != 1 {
			t.Fatal(files)
		}
		stop()
		d.must(d.engine(d.store).DisconnectProject(d.ctx, d.project))
		stop = run(d.world, l)
		settle()
		stop()
		if left := kept(t, l); len(left) != 1 {
			t.Errorf("%q", left)
		}
	})
}
