package nodes_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

func decision(id, shown string) knowledge.Decision {
	return knowledge.Decision{Verdict: knowledge.Accepted, ID: id, Path: ".ai/knowledge/" + id + ".md", Shown: shown}
}

func (h *harness) set(id string, anew nodes.Anew, decisions ...knowledge.Decision) error {
	h.Helper()
	return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: id, Project: h.project, Kind: nodes.KnowledgeDecisions,
		Decisions: decisions, State: nodes.ChangeSending}, anew)
}

func (h *harness) endSet(id string, state nodes.ChangeState) {
	h.Helper()
	var c nodes.FileChange
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { c, err = tx.FileChange(id); return err }))
	c.State = state
	h.must(h.engine.MoveFileChange(h.ctx, c))
}

func heldOf(err error) []string {
	var held *nodes.HeldError
	if errors.As(err, &held) {
		return held.IDs
	}
	return nil
}

// A second press opens no second pull request: not while the first set is under way, not after it
// ended however it ended, and not after it was merged.
func TestASecondPressMakesNoSecondSet(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
	again := decision("a", "1")
	again.Again = "one"
	if err := h.set("two", nodes.Anew{}, again); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("while the first is under way: %v", err)
	}
	// A change of the team's file is another kind and is not held.
	h.must(h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: "team", Project: h.project, Kind: nodes.TeamSettings, State: nodes.ChangeSending}, nodes.Anew{}))
	h.endSet("one", nodes.ChangeFailed)
	if err := h.set("two", nodes.Anew{}, decision("a", "1")); !slices.Equal(heldOf(err), []string{"a"}) {
		t.Errorf("after it ended: %v", err)
	}
}

// After it ended a set holds what it decided, however it ended, until it is found released or the
// document is another text.
func TestAnEndedSetHoldsWhatItDecided(t *testing.T) {
	for _, state := range []nodes.ChangeState{nodes.ChangeOpened, nodes.ChangePushed, nodes.ChangeKept, nodes.ChangeFailed} {
		h := newHarness(t, nodes.Off)
		h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
		h.endSet("one", state)
		if err := h.set("two", nodes.Anew{}, decision("a", "1")); !errors.Is(err, nodes.ErrRefused) || !slices.Equal(heldOf(err), []string{"a"}) {
			t.Errorf("after %s: %v", state, err)
		}
		if err := h.set("released", nodes.Anew{Released: []string{"one"}}, decision("a", "1")); err != nil {
			t.Errorf("released after %s: %v", state, err)
		}
		h.endSet("released", state)
		if err := h.set("moved", nodes.Anew{}, decision("a", "2")); err != nil {
			t.Errorf("another text after %s: %v", state, err)
		}
	}
}

// A merged set holds nothing, but none is recorded that was prepared before it was merged: it was
// worked out from a default branch without it.
func TestAMergeSinceTheSetBeganRefusesIt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1")))
	now := h.engine.Now()
	h.endSet("one", nodes.ChangeMerged)
	if err := h.set("two", nodes.Anew{Since: now.Add(-time.Second)}, decision("a", "1")); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("prepared before the merge: %v", err)
	}
	if err := h.set("three", nodes.Anew{Since: now.Add(time.Second)}, decision("a", "1")); err != nil {
		t.Errorf("prepared after it: %v", err)
	}
}

// "Decide again" frees the document it is asked for and no other.
func TestDecideAgainFreesThatDocumentAlone(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.set("one", nodes.Anew{}, decision("a", "1"), decision("b", "1")))
	h.endSet("one", nodes.ChangeOpened)
	a := decision("a", "1")
	a.Again = "one"
	if err := h.set("two", nodes.Anew{}, a, decision("b", "1")); !slices.Equal(heldOf(err), []string{"b"}) {
		t.Errorf("%v", err)
	}
	h.must(h.set("three", nodes.Anew{}, a))
}

// What is passed over is the set the person saw and those before it. One made since holds the document, so that a
// page that is behind opens no second pull request.
func TestDecideAgainPassesOverWhatWasSeen(t *testing.T) {
	h := newHarness(t, nodes.Off)
	a := decision("a", "1")
	for i, id := range []string{"one", "two"} {
		h.must(h.set(id, nodes.Anew{}, a))
		h.endSet(id, nodes.ChangeOpened)
		if i == 0 {
			a.Again = "one"
		}
	}
	for _, seen := range []string{"one", "", "unknown"} {
		a.Again = seen
		if err := h.set("three", nodes.Anew{}, a); !slices.Equal(heldOf(err), []string{"a"}) {
			t.Errorf("seen %q: %v", seen, err)
		}
	}
	a.Again = "two"
	h.must(h.set("three", nodes.Anew{}, a))
}

// A commit of roadmap edits holds the roadmap of one specification that is there, and nothing else.
func TestARoadmapCommitHoldsOneRoadmap(t *testing.T) {
	file := func(path string, had bool) nodes.FileEdit { return nodes.FileEdit{Path: path, Had: had} }
	map1 := file(".ai/specs/reel/roadmap.md", true)
	if err := (nodes.Commit{Files: []nodes.FileEdit{map1}}).Allowed(); err != nil {
		t.Error(err)
	}
	for name, files := range map[string][]nodes.FileEdit{
		"a new roadmap":       {file(".ai/specs/reel/roadmap.md", false)},
		"two roadmaps":        {map1, file(".ai/specs/other/roadmap.md", true)},
		"the same one twice":  {map1, map1},
		"beside a document":   {map1, file(".ai/knowledge/RULES.md", true)},
		"beside the team":     {map1, file(".ai/config.yaml", true)},
		"a way out":           {file(".ai/specs/../roadmap.md", true)},
		"an unclean path":     {file(".ai/specs/reel//roadmap.md", true)},
		"a folder below":      {file(".ai/specs/reel/x/roadmap.md", true)},
		"no specification id": {file(".ai/specs/.hidden/roadmap.md", true)},
		"elsewhere":           {file("docs/roadmap.md", true)},
	} {
		if err := (nodes.Commit{Files: files}).Allowed(); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func roadmapEdit(spec, handle string) nodes.RoadmapEdit {
	return nodes.RoadmapEdit{Spec: spec, Handle: handle, Action: nodes.EditCheck, Task: "t"}
}

func (h *harness) edits(id string, anew nodes.Anew, edits ...nodes.RoadmapEdit) error {
	h.Helper()
	return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: id, Project: h.project, Kind: nodes.RoadmapEdits,
		Edits: edits, State: nodes.ChangeSending}, anew)
}

func heldHandles(err error) []string {
	var held *nodes.ItemsHeldError
	if errors.As(err, &held) {
		return held.Handles
	}
	return nil
}

// A set of roadmap edits holds its items however it ended, but for a merge, until it is released;
// one of another kind is not held, and one set is under way at a time.
func TestASetOfRoadmapEditsHoldsItsItems(t *testing.T) {
	for _, state := range []nodes.ChangeState{nodes.ChangeOpened, nodes.ChangePushed, nodes.ChangeKept, nodes.ChangeFailed} {
		h := newHarness(t, nodes.Off)
		h.must(h.edits("one", nodes.Anew{}, roadmapEdit("reel", "i-1")))
		if err := h.edits("two", nodes.Anew{}, roadmapEdit("reel", "i-2")); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("while the first is under way: %v", err)
		}
		h.must(h.set("knowledge", nodes.Anew{}, decision("a", "1")))
		h.endSet("one", state)
		if err := h.edits("two", nodes.Anew{}, roadmapEdit("reel", "i-2"), roadmapEdit("reel", "i-1")); !errors.Is(err, nodes.ErrRefused) || !slices.Equal(heldHandles(err), []string{"i-1"}) {
			t.Errorf("after %s: %v", state, err)
		}
		h.must(h.edits("other", nodes.Anew{}, roadmapEdit("other", "i-1")))
		h.endSet("other", state)
		if err := h.edits("released", nodes.Anew{Released: []string{"one"}}, roadmapEdit("reel", "i-1")); err != nil {
			t.Errorf("released after %s: %v", state, err)
		}
	}
}

// A merged set holds nothing, but none is recorded that was prepared before it was merged.
func TestAMergeOfRoadmapEditsSinceTheSetBeganRefusesIt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.edits("one", nodes.Anew{}, roadmapEdit("reel", "i-1")))
	now := h.engine.Now()
	h.endSet("one", nodes.ChangeMerged)
	if err := h.edits("two", nodes.Anew{Since: now.Add(-time.Second)}, roadmapEdit("reel", "i-1")); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("prepared before the merge: %v", err)
	}
	if err := h.edits("three", nodes.Anew{Since: now.Add(time.Second)}, roadmapEdit("reel", "i-1")); err != nil {
		t.Errorf("prepared after it: %v", err)
	}
}

// A commit of edits of a specification holds its spec.md, its roadmap.md or both, and nothing else.
func TestASpecCommitHoldsOneSpecification(t *testing.T) {
	file := func(path string, had bool) nodes.FileEdit { return nodes.FileEdit{Path: path, Had: had} }
	spec, roadmap := file(".ai/specs/reel/spec.md", true), file(".ai/specs/reel/roadmap.md", true)
	for name, files := range map[string][]nodes.FileEdit{"the text": {spec}, "both": {spec, roadmap}, "the roadmap": {roadmap}} {
		if err := (nodes.Commit{Files: files}).Allowed(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, files := range map[string][]nodes.FileEdit{
		"a new text":          {file(".ai/specs/reel/spec.md", false)},
		"a new one beside":    {roadmap, file(".ai/specs/reel/spec.md", false)},
		"another file of it":  {file(".ai/specs/reel/notes.md", true)},
		"two specifications":  {spec, file(".ai/specs/other/roadmap.md", true)},
		"the same one twice":  {spec, spec},
		"beside a document":   {spec, file(".ai/knowledge/RULES.md", true)},
		"beside the team":     {spec, file(".ai/config.yaml", true)},
		"a way out":           {file(".ai/specs/../spec.md", true)},
		"an unclean path":     {file(".ai/specs/reel//spec.md", true)},
		"a folder below":      {file(".ai/specs/reel/x/spec.md", true)},
		"no specification id": {file(".ai/specs/.hidden/spec.md", true)},
		"three files":         {spec, roadmap, roadmap},
	} {
		if err := (nodes.Commit{Files: files}).Allowed(); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Another edit of the same specification merged meanwhile holds this one back; one of another does not.
func TestOnlyASpecSetOfTheSameSpecificationHoldsBack(t *testing.T) {
	h := newHarness(t, nodes.Off)
	record := func(id, spec string, since time.Time) error {
		return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: id, Project: h.project, Kind: nodes.SpecEdits, State: nodes.ChangeSending,
			Files: []nodes.WrittenFile{{Path: ".ai/specs/" + spec + "/spec.md"}}}, nodes.Anew{Since: since})
	}
	before := h.engine.Now().Add(-time.Hour)
	h.must(record("one", "reel", before))
	if err := record("two", "other", before); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "edit of a specification") {
		t.Errorf("under way: %v", err)
	}
	var one nodes.FileChange
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { one, err = tx.FileChange("one"); return err }))
	one.State = nodes.ChangeMerged
	h.must(h.engine.MoveFileChange(h.ctx, one))
	if err := record("two", "reel", before); !errors.Is(err, nodes.ErrFileChanged) || !strings.Contains(err.Error(), "of this specification") {
		t.Errorf("the same: %v", err)
	}
	h.must(record("three", "other", before))
}

// A commit of the board's section holds the process file and nothing beside it.
func TestACommitOfTheBoardHoldsTheProcessFileAlone(t *testing.T) {
	file := func(path string, had bool) nodes.FileEdit { return nodes.FileEdit{Path: path, Had: had} }
	for _, had := range []bool{true, false} {
		if err := (nodes.Commit{Files: []nodes.FileEdit{file(".reel/process.yaml", had)}}).Allowed(); err != nil {
			t.Errorf("there already %v: %v", had, err)
		}
	}
	for name, files := range map[string][]nodes.FileEdit{
		"beside the team's file": {file(".reel/process.yaml", true), file(".ai/config.yaml", true)},
		"twice":                  {file(".reel/process.yaml", true), file(".reel/process.yaml", true)},
		"the tracker's file":     {file(".reel/tracker.md", true)},
		"a script":               {file(".reel/process.yaml.sh", true)},
		"a way out":              {file(".reel/../process.yaml", true)},
	} {
		if err := (nodes.Commit{Files: files}).Allowed(); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A second section waits for the first, and one that was merged long ago holds nothing back.
func TestASecondBoardWaitsForTheFirst(t *testing.T) {
	h := newHarness(t, nodes.Off)
	record := func(id string, since time.Time) error {
		return h.engine.RecordFileChange(h.ctx, nodes.FileChange{ID: id, Project: h.project, Kind: nodes.BoardText, State: nodes.ChangeSending, Text: "schema: 1\n"}, nodes.Anew{Since: since})
	}
	before := h.engine.Now().Add(-time.Hour)
	h.must(record("one", before))
	if err := record("two", before); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "the board") {
		t.Errorf("under way: %v", err)
	}
	h.endSet("one", nodes.ChangeMerged)
	if err := record("two", before); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("merged since it began: %v", err)
	}
	h.must(record("three", h.engine.Now().Add(time.Second)))
	said := false
	for _, e := range h.events() {
		// "board." are the events of the yes: one of a change there would be taken for it.
		said = said || e.Type == "boardtext.sending"
		if strings.HasPrefix(e.Type, "board.") {
			t.Errorf("an event %s", e.Type)
		}
	}
	if !said {
		t.Error("the change has no event of its own")
	}
}
