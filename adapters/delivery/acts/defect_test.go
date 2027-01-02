package acts_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
)

// A tool is told of a merged run that it is not marked, which is no word that it broke nothing. A mark
// taken back is no defect.
func TestARunIsToldAsMarkedOrNot(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	shown := func() string {
		t.Helper()
		v, err := json.Marshal(f.view(run.ID))
		f.must(err)
		return string(v)
	}
	if v := f.view(run.ID); v.Defects != nil || !strings.Contains(shown(), `"defects":null`) {
		t.Fatalf("not merged: %+v", v.Defects)
	}
	f.must(f.engine.Landed(f.ctx, run.ID, f.engine.Now()))
	want := `"defects":{"state":"not marked","marks":[],"takenBack":[]}`
	if got := shown(); !strings.Contains(got, want) {
		t.Fatalf("merged, unmarked: %s", got)
	}
	f.must(f.engine.MarkDefect(f.ctx, run.ID, "the list is empty"))
	d := f.view(run.ID).Defects
	if d == nil || d.State != acts.Marked || len(d.Marks) != 1 || d.Marks[0].Text != "the list is empty" || d.Marks[0].By != "person" || d.Marks[0].Task != nil || len(d.TakenBack) != 0 {
		t.Fatalf("marked: %+v", d)
	}
	mark := d.Marks[0].Mark
	f.must(f.engine.NameDefectTask(f.ctx, run.ID, mark, "", "mend"))
	if d := f.view(run.ID).Defects; d.Marks[0].Task == nil || *d.Marks[0].Task != (acts.DefectTask{Task: "mend"}) {
		t.Fatalf("named: %+v", d.Marks[0].Task)
	}
	f.must(f.engine.TakeDefectBack(f.ctx, run.ID, mark))
	d = f.view(run.ID).Defects
	if d.State != acts.NotMarked || len(d.Marks) != 0 || len(d.TakenBack) != 1 || d.TakenBack[0].Mark != mark || d.TakenBack[0].TakenBackAt == nil {
		t.Fatalf("taken back: %+v", d)
	}
}
