package nodes_test

import (
	"context"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
)

func (h *harness) all() (events []journal.Event, projects []nodes.Project) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		if events, err = tx.Events(0, 0); err != nil {
			return err
		}
		projects, err = tx.Projects()
		return err
	}))
	return events, projects
}

func said(events []journal.Event, kind string) (out []journal.Event) {
	return slices.DeleteFunc(slices.Clone(events), func(e journal.Event) bool { return e.Type != kind })
}

func TestAPersonAllowsTheTrackerOnce(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.AllowTracker(h.ctx, h.project, "one"))
	h.must(h.engine.AllowTracker(h.ctx, h.project, "one"))
	h.must(h.engine.AllowTracker(h.ctx, h.project, "two"))
	events, projects := h.all()
	got := said(events, "project.tracker_allowed")
	if projects[0].TrackerConsent != "two" || len(got) != 2 || got[0].Reason != "one" || got[0].Actor != journal.Person || got[0].Project != h.project {
		t.Errorf("%q %+v", projects[0].TrackerConsent, got)
	}
	if h.engine.AllowTracker(h.ctx, "nobody", "one") == nil {
		t.Error("a project that is not there")
	}
}

// What a reading spent is kept whatever its end, after the request that asked for it is gone too.
func TestAReadingLeavesItsTrace(t *testing.T) {
	h := newHarness(t, nodes.Off)
	zero := 0.0
	for _, outcome := range []tracker.Outcome{tracker.Found, tracker.Stopped, tracker.Refused} {
		id, err := h.engine.ReadingStarted(h.ctx, h.project, "SRD-12")
		h.must(err)
		events, _ := h.all()
		started := said(events, "issue.reading")
		if s := started[len(started)-1]; id == "" || s.Attempt != id || s.Project != h.project || s.Reason != "SRD-12" || s.Task != "" || s.Run != "" {
			t.Fatalf("%q %+v", id, s)
		}
		ctx, cancel := context.WithCancel(h.ctx)
		cancel()
		h.must(h.engine.ReadingEnded(ctx, h.project, id, outcome, []journal.Measurement{
			{Metric: "tokens.output", Unit: "token", Source: "result", MethodVersion: "1", Availability: journal.Unavailable},
			// One that cannot be read is kept as no value.
			{Metric: "tokens.input", Unit: "token", Source: "result", MethodVersion: "1", Availability: journal.Unavailable, Value: &zero},
		}))
		events, _ = h.all()
		ended := said(events, "issue.read")
		if e := ended[len(ended)-1]; e.Attempt != id || e.Project != h.project || e.Reason != string(outcome) {
			t.Errorf("%+v", e)
		}
		if invalid := said(events, "observation.invalid"); len(invalid) == 0 || invalid[len(invalid)-1].Attempt != id {
			t.Errorf("%+v", invalid)
		}
	}
	var kept []journal.Observation
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		kept, err = tx.Observations("")
		return err
	}))
	if len(kept) != 6 {
		t.Fatalf("%+v", kept)
	}
	for _, o := range kept {
		if o.Value != nil || o.Availability != journal.Unavailable || o.Project != h.project || o.Attempt == "" {
			t.Errorf("%+v", o)
		}
	}
}

func TestARunIsSentWithTheIssueItsIDBeginsWith(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	for id, issue := range map[string][2]string{
		"SRD-1-fix":  {"SRD-1", "SRD-1"},
		"SRD-12-fix": {"SRD-1", ""}, // Written by hand: the id names another.
		"other":      {"SRD-1", ""},
		"plain":      {"", ""},
	} {
		h.task(id)
		f := h.files[id]
		f.Issue = issue[0]
		h.files[id] = f
		run, err := h.engine.StartManual(h.ctx, h.project, id, "abc")
		h.must(err)
		if run.Issue != issue[1] || h.run(run.ID).Issue != issue[1] {
			t.Errorf("%s with %q in state: %q, want %q", id, issue[0], run.Issue, issue[1])
		}
		h.must(h.engine.Cancel(h.ctx, run.ID, "next"))
	}
}
