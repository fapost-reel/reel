package sqlite

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// within fails the test when what it waits for is stuck behind a lock.
func within(t *testing.T, what string, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	case <-time.After(2 * time.Second):
		t.Errorf("%s is waiting for a lock", what)
	}
}

func TestAReadDoesNotWaitForAWrite(t *testing.T) {
	f := newFixture(t)
	other, _ := engineOn(t, f.dir)
	held, release, written := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		written <- f.store.Write(f.ctx, func(nodes.Tx) error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	read := make(chan error, 1)
	go func() {
		read <- other.Read(context.Background(), func(tx nodes.Tx) error {
			_, err := tx.Project(f.project.ID)
			return err
		})
	}()
	within(t, "a read beside an open write", read)
	// The daemon has one Store, so the pool itself must not queue them either.
	go func() {
		read <- f.store.Read(context.Background(), func(tx nodes.Tx) error {
			_, err := tx.Project(f.project.ID)
			return err
		})
	}()
	within(t, "a read on the writer's own store", read)
	close(release)
	within(t, "the write", written)
}

func TestAReadSeesOneState(t *testing.T) {
	f := newFixture(t)
	_, engine := engineOn(t, f.dir)
	f.read(func(tx nodes.Tx) error {
		before, err := tx.Project(f.project.ID)
		if err != nil {
			return err
		}
		written := make(chan error, 1)
		go func() { written <- engine.SetAutopilot(f.ctx, f.project.ID, nodes.Stops) }()
		within(t, "a write beside an open read", written)
		after, err := tx.Project(f.project.ID)
		if before.Autopilot != nodes.Free || after.Autopilot != nodes.Free {
			t.Errorf("one read saw %s and then %s", before.Autopilot, after.Autopilot)
		}
		return err
	})
	f.read(func(tx nodes.Tx) error {
		p, err := tx.Project(f.project.ID)
		if p.Autopilot != nodes.Stops {
			t.Errorf("the next read sees %s", p.Autopilot)
		}
		return err
	})
}

// put writes journal records past the domain, so that the test says exactly what is there.
func (f *fixture) put(fn func(nodes.Tx) error) {
	f.Helper()
	f.must(f.store.Write(f.ctx, fn))
}

func TestRunEventsAreLimited(t *testing.T) {
	f := newFixture(t)
	// Numbers are the store's, so the test reads them back by the reason each event carries.
	var first int64
	f.read(func(tx nodes.Tx) (err error) { first, err = tx.LastEvent(); return err })
	f.put(func(tx nodes.Tx) error {
		for _, e := range []struct{ run, kind, reason string }{
			{"a", "run.started", "1"}, {"a", "attempt.running", "2"}, {"b", "run.started", "other"},
			{"a", "executor.text", "3"}, {"a", "run.route_missing", "4"}, {"a", "runner", "5"},
			{"a", "attempt.completed", "6"}, {"", "run.nobodys", "7"},
		} {
			ev := journal.Event{Scope: journal.Scope{Project: f.project.ID, Run: e.run}, Type: e.kind, Reason: e.reason, Actor: journal.Reel, Version: "v"}
			if err := tx.AppendEvent(ev); err != nil {
				return err
			}
		}
		return nil
	})
	at := func(n int64) int64 { return first + n }
	for name, c := range map[string]struct {
		filter nodes.EventFilter
		want   string
	}{
		"all of the run":              {nodes.EventFilter{Run: "a"}, "1 2 3 4 5 6"},
		"the newest, oldest first":    {nodes.EventFilter{Run: "a", Limit: 2}, "5 6"},
		"older than what is shown":    {nodes.EventFilter{Run: "a", Before: at(7), Limit: 2}, "4 5"},
		"after a cursor":              {nodes.EventFilter{Run: "a", After: at(4)}, "4 5 6"},
		"between, both ends excluded": {nodes.EventFilter{Run: "a", After: at(1), Before: at(5)}, "2 3"},
		"by type and by prefix":       {nodes.EventFilter{Run: "a", Types: []string{"run.", "attempt.running"}}, "1 2 4"},
		"a type is not a prefix":      {nodes.EventFilter{Run: "a", Types: []string{"run"}}, ""},
		"the newest of a type":        {nodes.EventFilter{Run: "a", Types: []string{"attempt."}, Limit: 1}, "6"},
		"of every run, but of none":   {nodes.EventFilter{Every: true, After: first, Types: []string{"run."}}, "1 other 4"},
	} {
		f.read(func(tx nodes.Tx) error {
			list, err := tx.RunEvents(c.filter)
			var got []string
			for _, e := range list {
				got = append(got, e.Reason)
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("%s: got %q, want %q", name, strings.Join(got, " "), c.want)
			}
			return err
		})
	}
	f.read(func(tx nodes.Tx) error {
		last, err := tx.LastEvent()
		if last != at(8) {
			t.Errorf("LastEvent = %d, want %d", last, at(8))
		}
		return err
	})
}

func TestDecidedWithoutYou(t *testing.T) {
	f := newFixture(t)
	other, err := f.engine.AddProject(f.ctx, "/work/other")
	f.must(err)
	f.put(func(tx nodes.Tx) error {
		for _, d := range []struct {
			project, choice string
			by              journal.Actor
		}{
			{f.project.ID, "first", journal.Autopilot},
			{f.project.ID, "a person's", journal.Person},
			{other.ID, "another project's", journal.Autopilot},
			{f.project.ID, "second", journal.Autopilot},
			{f.project.ID, "third", journal.Autopilot},
		} {
			if err := tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: d.project}, Kind: "answer", Choice: d.choice, By: d.by}); err != nil {
				return err
			}
		}
		return nil
	})
	for limit, want := range map[int]string{0: "third,second,first", 2: "third,second"} {
		f.read(func(tx nodes.Tx) error {
			list, err := tx.AutopilotDecisions(f.project.ID, limit)
			var got []string
			for _, d := range list {
				got = append(got, d.Choice)
			}
			if strings.Join(got, ",") != want {
				t.Errorf("limit %d: got %q, want %q", limit, strings.Join(got, ","), want)
			}
			return err
		})
	}
	f.read(func(tx nodes.Tx) error {
		list, err := tx.Projects()
		var got []string
		for _, p := range list {
			got = append(got, p.Path)
		}
		if strings.Join(got, ",") != "/work/app,/work/other" {
			t.Errorf("Projects = %q, want both in the order they were added", got)
		}
		return err
	})
}
