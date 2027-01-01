package nodes_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

func (h *harness) defects(run nodes.Run) (merged bool, list []nodes.Defect) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		merged, list, err = nodes.DefectsOf(tx, h.runIn(tx, run.ID))
		return err
	}))
	return merged, list
}

func (h *harness) runIn(tx nodes.Tx, id string) nodes.Run {
	h.Helper()
	r, err := tx.Run(id)
	h.must(err)
	return r
}

// mergedRun is a run of a new task whose pull request is merged.
func mergedRun(h *harness, task string) nodes.Run {
	h.Helper()
	r := h.manual(task)
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now()))
	return r
}

// standing are the texts of the marks that stand.
func standing(list []nodes.Defect) (out []string) {
	for _, d := range list {
		if d.TakenBack == nil {
			out = append(out, d.Text)
		}
	}
	return out
}

// Only a run whose pull request is merged takes a mark, and no other run's merge makes it one.
func TestOnlyAMergedRunIsMarked(t *testing.T) {
	h := newHarness(t, nodes.Off)
	mergedRun(h, "a")
	r := h.manual("b")
	if err := h.engine.MarkDefect(h.ctx, r.ID, "the list is empty"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a run that is not merged: %v", err)
	}
	merged, list := h.defects(r)
	if merged || len(list) != 0 {
		t.Errorf("%v %+v", merged, list)
	}
	h.must(h.engine.Pull(h.ctx, r.ID, false, "left open"))
	if err := h.engine.MarkDefect(h.ctx, r.ID, "the list is empty"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a pull request left open: %v", err)
	}
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now()))
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "  500 on\n the login page "))
	merged, list = h.defects(r)
	if !merged || len(list) != 1 || list[0].Text != "500 on the login page" || list[0].By != journal.Person || list[0].Mark == 0 || !list[0].At.Equal(h.engine.Now()) {
		t.Errorf("%v %+v", merged, list)
	}
}

// A mark is a person's word: an agent marks nothing, takes nothing back and names no task.
func TestAnAgentDoesNotMarkADefect(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := mergedRun(h, "a")
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "one"))
	_, list := h.defects(r)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	agent := nodes.As(context.Background(), journal.Who{Actor: journal.Agent, Conversation: "c", Client: "claude-code"})
	_, _, may := h.engine.MayMendDefect(agent, h.project, r.ID, list[0].Mark)
	for name, err := range map[string]error{
		"mark":      h.engine.MarkDefect(agent, r.ID, "two"),
		"take back": h.engine.TakeDefectBack(agent, r.ID, list[0].Mark),
		"may":       may,
		"name":      h.engine.NameDefectTask(agent, r.ID, list[0].Mark, "", "mend"),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, after := h.defects(r); len(after) != 1 || after[0].TakenBack != nil || after[0].Task != nil {
		t.Errorf("%+v", after)
	}
}

func TestWhatAMarkIsRefusedFor(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := mergedRun(h, "a")
	key := "ghp_" + strings.Repeat("a1B2", 9)
	for name, text := range map[string]string{"empty": " \n ", "a key": "login fails with " + key} {
		if err := h.engine.MarkDefect(h.ctx, r.ID, text); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), key) {
			t.Errorf("the key is said back: %v", err)
		}
	}
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "the list is empty"))
	err := h.engine.MarkDefect(h.ctx, r.ID, "the  list is empty ")
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "marked already") {
		t.Errorf("the same again: %v", err)
	}
	if _, list := h.defects(r); len(list) != 1 {
		t.Errorf("%+v", list)
	}
}

// Each mark stands and is taken back by itself, and one taken back is no defect but stays in the history.
func TestAMarkIsTakenBackByItsNumber(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r, other := mergedRun(h, "a"), mergedRun(h, "b")
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "500 on the login page"))
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "the list is empty"))
	_, list := h.defects(r)
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	first := list[0].Mark
	for name, err := range map[string]error{
		"unknown":        h.engine.TakeDefectBack(h.ctx, r.ID, first+100),
		"of another run": h.engine.TakeDefectBack(h.ctx, other.ID, first),
	} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.must(h.engine.TakeDefectBack(h.ctx, r.ID, first))
	// A second press from a page left open changes nothing else.
	if err := h.engine.TakeDefectBack(h.ctx, r.ID, first); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("twice: %v", err)
	}
	_, list = h.defects(r)
	if len(list) != 2 || list[0].TakenBack == nil || !slices.Equal(standing(list), []string{"the list is empty"}) {
		t.Fatalf("%+v", list)
	}
	if _, _, err := h.engine.MayMendDefect(h.ctx, h.project, r.ID, first); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a task of a mark taken back: %v", err)
	}
	if err := h.engine.NameDefectTask(h.ctx, r.ID, first, "", "mend"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a task named for it: %v", err)
	}
	got := told(h.history(r.ID))
	want := []string{"person defect marked |500 on the login page", "person defect marked |the list is empty", "person defect taken_back |500 on the login page"}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("the history lacks %q: %q", line, got)
		}
	}
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "500 on the login page"))
	if _, list = h.defects(r); len(list) != 3 || list[2].Mark == first || list[2].TakenBack != nil {
		t.Errorf("%+v", list)
	}
}

// The task filed to mend a mark is told with how it stands, the newest one holding.
func TestTheTaskOfADefectIsToldAsItStands(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := mergedRun(h, "a")
	h.must(h.engine.MarkDefect(h.ctx, r.ID, "500 on the login page"))
	_, list := h.defects(r)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	mark := list[0].Mark
	found, d, err := h.engine.MayMendDefect(h.ctx, h.project, r.ID, mark)
	if err != nil || found.ID != r.ID || d.Text != "500 on the login page" {
		t.Fatalf("%+v %+v %v", found, d, err)
	}
	if _, _, err := h.engine.MayMendDefect(h.ctx, "another", r.ID, mark); !errors.Is(err, nodes.ErrNotFound) {
		t.Errorf("another project: %v", err)
	}
	h.must(h.engine.NameDefectTask(h.ctx, r.ID, mark, "", "mend"))
	if _, list = h.defects(r); list[0].Task == nil || *list[0].Task != (nodes.DefectTask{Task: "mend"}) {
		t.Fatalf("queued: %+v", list[0].Task)
	}
	mending := h.manual("again")
	// A task filed for the mark meanwhile is not replaced by one that did not know of it.
	if err := h.engine.NameDefectTask(h.ctx, r.ID, mark, "", "again"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("beside a task the form did not know of: %v", err)
	}
	h.must(h.engine.NameDefectTask(h.ctx, r.ID, mark, "mend", "again"))
	if _, list = h.defects(r); *list[0].Task != (nodes.DefectTask{Task: "again", Run: mending.ID, Open: true}) {
		t.Fatalf("under way: %+v", list[0].Task)
	}
	refused := func(state string) {
		t.Helper()
		_, _, may := h.engine.MayMendDefect(h.ctx, h.project, r.ID, mark)
		for _, err := range []error{may, h.engine.NameDefectTask(h.ctx, r.ID, mark, "again", "third")} {
			if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "again") || !strings.Contains(err.Error(), state) {
				t.Errorf("a second task beside one that is %s: %v", state, err)
			}
		}
	}
	refused("under way")
	h.must(h.engine.Landed(h.ctx, mending.ID, h.engine.Now()))
	if _, list = h.defects(r); !list[0].Task.Merged {
		t.Errorf("merged: %+v", list[0].Task)
	}
	refused("merged")
	want := "person defect_task again |500 on the login page"
	if got := told(h.history(r.ID)); !slices.Contains(got, want) {
		t.Errorf("the history lacks %q: %q", want, got)
	}
}
