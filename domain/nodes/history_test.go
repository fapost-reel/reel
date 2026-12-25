package nodes_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) history(run string) (list []nodes.Intervention) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		list, err = nodes.History(tx, r)
		return err
	}))
	return list
}

func told(list []nodes.Intervention) (out []string) {
	for _, i := range list {
		out = append(out, strings.TrimRight(fmt.Sprintf("%s %s %s %s|%s|%s", i.By, i.Kind, i.Choice, i.Stage, i.Reason, i.For), "|"))
	}
	return out
}

// write adds records as a run would have them, without taking it through the route that makes them.
func (h *harness) write(change func(nodes.Tx) error) {
	h.Helper()
	h.must(h.store.Write(h.ctx, change))
}

func (h *harness) recorded(run nodes.Run, by journal.Actor, d nodes.Decision) {
	h.Helper()
	n := h.node(run.ID)
	h.write(func(tx nodes.Tx) error {
		d.By, d.Scope = by, journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID, Node: n.ID}
		if err := tx.AppendDecision(d); err != nil {
			return err
		}
		return tx.AppendEvent(journal.Event{Scope: d.Scope, Type: "decision." + d.Kind, Actor: by, Reason: d.Choice})
	})
}

func (h *harness) happened(run nodes.Run, by journal.Actor, kind, reason string) {
	h.Helper()
	h.write(func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: run.Project, Task: run.Task, Run: run.ID}, Type: kind, Actor: by, Reason: reason})
	})
}

// Each is told as whoever did it, at the stage it was at, and in the order it happened.
func TestWhoDecidedWhatAndWhy(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	stage := h.node(r.ID).Stage
	h.recorded(r, journal.Autopilot, nodes.Decision{Kind: "answer", Question: "Which format?", Choice: "CSV", Reason: "recommended"})
	h.recorded(r, journal.Reel, nodes.Decision{Kind: "repair", Choice: "repair", Reason: "F1 is open"})
	h.must(h.engine.Pause(h.ctx, r.ID, "waiting for the API"))
	h.happened(r, journal.Person, "pull.hold", "not yet")
	h.happened(r, journal.Reel, "pull.left", "it was closed on GitHub")
	h.happened(r, journal.Reel, "class.kept", "T3 was asked for")
	h.happened(r, journal.Reel, "plan.unchecked", "no attempt is left")
	h.happened(r, journal.Reel, "pull.unwatched", "it was closed on GitHub")
	h.happened(r, journal.Person, nodes.ScriptAsked, `{"schema":1,"script":".reel/hooks/deploy.sh"}`)
	h.happened(r, journal.Person, nodes.ScriptStop, `{"schema":1,"script":".reel/hooks/deploy.sh"}`)
	h.happened(r, journal.Person, nodes.ScriptLeft, `{"schema":99}`)
	h.happened(r, journal.Reel, nodes.ScriptStarted, `{"schema":1,"script":".reel/hooks/deploy.sh"}`)
	h.happened(r, journal.Reel, "run.cancelled", "its base is gone")

	want := []string{
		"autopilot answer CSV " + stage + "|recommended",
		"reel repair repair " + stage + "|F1 is open",
		"person pause pause " + stage + "|waiting for the API",
		"person pull.hold  |not yet",
		"reel pull.left  |it was closed on GitHub",
		"reel class.kept  |T3 was asked for",
		"reel plan.unchecked  |no attempt is left",
		"reel pull.unwatched  |it was closed on GitHub",
		"person script.asked .reel/hooks/deploy.sh ",
		"person script.stop .reel/hooks/deploy.sh ",
		"person script.left  ",
		"reel run.cancelled  |its base is gone",
	}
	if got := told(h.history(r.ID)); !slices.Equal(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// What the runs before decided is not lost, and a record of an older Reel is read as it is.
func TestTheRunsBeforeAndTheirRecords(t *testing.T) {
	h := newHarness(t, nodes.Off)
	first := h.manual("a")
	h.recorded(first, journal.Person, nodes.Decision{Kind: "class", Question: "Another class?", Choice: "T2"})
	digest := strings.Repeat("a", 64)
	h.recorded(first, journal.Person, nodes.Decision{Kind: "gate", Choice: "answered", Reason: digest + " keep the old table"})
	h.recorded(first, journal.Autopilot, nodes.Decision{Kind: "gate", Choice: "approved", Reason: digest})
	h.recorded(first, journal.Person, nodes.Decision{Kind: "something-new", Question: "A new question?", Choice: "yes"})

	// A run that replaced it, as a raised class makes one.
	second := first
	second.ID, second.Previous = "run-2", first.ID
	n := h.node(first.ID)
	n.ID, n.Run = "node-2", second.ID
	h.write(func(tx nodes.Tx) error {
		first.Status = nodes.RunSuperseded
		if err := tx.UpdateRun(first); err != nil {
			return err
		}
		if err := tx.InsertRun(second); err != nil {
			return err
		}
		return tx.InsertNode(n)
	})
	h.recorded(second, journal.Person, nodes.Decision{Kind: "send", Choice: "send", Reason: digest})
	h.recorded(second, journal.Person, nodes.Decision{Kind: "merge", Choice: "leave", Reason: strings.Repeat("3", 40)})
	// What the answer itself brings about is not a second intervention.
	h.happened(second, journal.Person, "pull.left", "it was left open, as you chose")
	h.recorded(second, journal.Person, nodes.Decision{Kind: "cancel", Choice: "cancel", Reason: "cancelled on the page"})
	h.recorded(second, journal.Person, nodes.Decision{Kind: "cancel", Choice: "cancel"})
	h.happened(second, journal.Reel, "run.cancelled", "")

	got := told(h.history(second.ID))
	stage := n.Stage
	want := []string{
		"person class T2 " + stage,
		"person gate answered |keep the old table",
		"autopilot gate approved ",
		"person something-new yes " + stage,
		"person send send " + stage + "||" + digest,
		"person merge leave " + stage + "||" + strings.Repeat("3", 40),
		"person cancel cancel " + stage,
		"person close cancel " + stage,
	}
	if !slices.Equal(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// A decision is shown also where the journal has no event of it.
func TestADecisionWithoutItsEvent(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.write(func(tx nodes.Tx) error {
		return tx.AppendDecision(nodes.Decision{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Kind: "mode", Choice: "free", By: journal.Person})
	})
	if got := told(h.history(r.ID)); !slices.Equal(got, []string{"person mode free "}) {
		t.Errorf("%q", got)
	}
}

func TestARunNobodyDecidedAbout(t *testing.T) {
	h := newHarness(t, nodes.Off)
	if got := h.history(h.manual("a").ID); len(got) != 0 {
		t.Errorf("%q", told(got))
	}
}

// The person's word that a stage outside is over is told at that stage.
func TestTheEndOfAStageOutsideIsTold(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.happened(r, journal.Reel, external.Waiting, "team-review")
	h.happened(r, journal.Person, external.Ended, "team-review")
	h.happened(r, journal.Person, external.Waiting, "qa")
	if got := told(h.history(r.ID)); !slices.Equal(got, []string{"person external.ended  team-review"}) {
		t.Errorf("%q", got)
	}
}

// What an agent did is told as the agent's, with the conversation it was in, and not as a person's.
func TestAnAgentIsToldApartFromAPerson(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.claim(r.ID)
	h.must(h.engine.Pause(h.agentCtx(), r.ID, "the API is down"))
	list := h.history(r.ID)
	if len(list) != 1 || list[0].By != journal.Agent || list[0].Client != "claude-code" {
		t.Fatalf("history = %+v", list)
	}
	for _, e := range h.events() {
		if e.Type == "decision.pause" && (e.Actor != journal.Agent || e.Conversation != "c-1") {
			t.Errorf("event = %+v", e)
		}
		if e.Actor != journal.Agent && (e.Conversation != "" || e.Client != "") {
			t.Errorf("a record of %s carries a conversation: %+v", e.Actor, e)
		}
	}
}
