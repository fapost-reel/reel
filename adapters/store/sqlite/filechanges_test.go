package sqlite

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// A change is kept whole, so that a daemon that starts again builds the same commit; each of its
// states is an event, and a project has one under way.
func TestATeamChangeIsKept(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	want := nodes.FileChange{
		ID: "one", Kind: nodes.TeamSettings, Project: f.project.ID, Branch: "task/team-settings-1", Base: "base", BaseBranch: "main",
		Level: reach.Merge, Keys: []string{"git.base_branch", "worktree.carry"}, Created: true, Text: "worktree.carry: [a]\n",
		Commit: "sha", At: at, State: nodes.ChangeSending, UpdatedAt: at,
	}
	f.must(f.engine.RecordFileChange(f.ctx, want, nodes.Anew{}))
	second := want
	second.ID = "two"
	if err := f.engine.RecordFileChange(f.ctx, second, nodes.Anew{}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second under way: %v", err)
	}
	want.State, want.PullURL, want.PullNumber, want.OpenedAt = nodes.ChangeWaiting, "https://example.invalid/1", 1, at.Add(time.Minute)
	f.must(f.engine.MoveFileChange(f.ctx, want))
	want.State, want.Reason, want.Landed = nodes.ChangeMerged, "", "tip"
	f.must(f.engine.MoveFileChange(f.ctx, want))
	f.must(f.engine.RecordFileChange(f.ctx, second, nodes.Anew{}))

	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		all, err := tx.FileChanges(f.project.ID, nodes.TeamSettings)
		if err != nil || len(all) != 2 || all[1].ID != "two" {
			t.Fatalf("%+v, %v", all, err)
		}
		got, err := tx.FileChange("one")
		if err != nil {
			return err
		}
		got.UpdatedAt = want.UpdatedAt
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%+v", got)
		}
		events, err := tx.Events(0, 0)
		var said []string
		for _, e := range events {
			if e.Project == f.project.ID && (e.Type == "team.sending" || e.Type == "team.waiting" || e.Type == "team.merged") {
				said = append(said, e.Type+" "+string(e.Actor))
			}
		}
		if want := []string{"team.sending person", "team.waiting reel", "team.merged reel", "team.sending person"}; !reflect.DeepEqual(said, want) {
			t.Errorf("%q", said)
		}
		return err
	}))
}

// A set of decisions and a change of the team's file are of two kinds: one of each is under way, and
// each is read alone. A document need not be UTF-8, and its bytes come back as they were.
func TestASetAndASettingsChangeStandBesideEachOther(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	team := nodes.FileChange{ID: "team", Kind: nodes.TeamSettings, Project: f.project.ID, Level: reach.Merge, State: nodes.ChangeSending, At: at}
	set := nodes.FileChange{
		ID: "set", Kind: nodes.KnowledgeDecisions, Project: f.project.ID, Branch: "task/knowledge-1", Base: "base", BaseBranch: "main",
		Level: reach.Merge, Commit: "sha", At: at, State: nodes.ChangeSending,
		Files: []nodes.WrittenFile{{Path: ".ai/knowledge/a.md", Before: []byte("a\xffb\r\n"), After: []byte("c\xffd\x00")}},
		Decisions: []knowledge.Decision{{Verdict: knowledge.Rejected, ID: "a", Path: ".ai/knowledge/a.md", Shown: "f00"},
			{Verdict: knowledge.Looked, ID: "b", Path: ".ai/knowledge/b.md", Shown: "ba5"}},
	}
	f.must(f.engine.RecordFileChange(f.ctx, team, nodes.Anew{}))
	f.must(f.engine.RecordFileChange(f.ctx, set, nodes.Anew{}))
	for _, c := range []nodes.FileChange{team, set} {
		second := c
		second.ID, second.Decisions = c.ID+"2", nil
		if err := f.engine.RecordFileChange(f.ctx, second, nodes.Anew{}); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("a second %s under way: %v", c.Kind, err)
		}
	}
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		teams, err := tx.FileChanges(f.project.ID, nodes.TeamSettings)
		if err != nil || len(teams) != 1 || teams[0].ID != "team" {
			t.Fatalf("the team's: %+v, %v", teams, err)
		}
		sets, err := tx.FileChanges("", nodes.KnowledgeDecisions)
		if err != nil || len(sets) != 1 {
			t.Fatalf("the sets: %+v, %v", sets, err)
		}
		got := sets[0]
		if !reflect.DeepEqual(got.Files, set.Files) || !reflect.DeepEqual(got.Decisions, set.Decisions) || got.Kind != set.Kind {
			t.Errorf("%+v", got)
		}
		events, err := tx.Events(0, 0)
		var said []string
		for _, e := range events {
			if e.Type == "team.sending" || e.Type == "decisions.sending" {
				said = append(said, e.Type)
			}
		}
		if want := []string{"team.sending", "decisions.sending"}; !reflect.DeepEqual(said, want) {
			t.Errorf("%q", said)
		}
		return err
	}))
}

// A set recorded while "again" was kept with its decisions is read as any other.
func TestASetThatKeptAgainIsRead(t *testing.T) {
	got, err := decodeDecisions(`{"schema":1,"decisions":[{"verdict":"` + string(knowledge.Rejected) + `","id":"a","path":".ai/knowledge/a.md","shown":"f00","again":true}]}`)
	if want := []knowledge.Decision{{Verdict: knowledge.Rejected, ID: "a", Path: ".ai/knowledge/a.md", Shown: "f00"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
}

// The new text of an edit is kept once, in the file it made.
func TestTheTextOfAnEditIsKeptOnce(t *testing.T) {
	f := newFixture(t)
	path := ".ai/knowledge/RULES.md"
	edit := nodes.FileChange{ID: "edit", Kind: nodes.KnowledgeDecisions, Project: f.project.ID, Level: reach.Merge, State: nodes.ChangeSending,
		At:        time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC),
		Files:     []nodes.WrittenFile{{Path: path, Before: []byte("old\n"), After: []byte("new\n")}},
		Decisions: []knowledge.Decision{{Verdict: knowledge.Edited, Path: path, Shown: "f00", Text: "new\n"}}}
	f.must(f.engine.RecordFileChange(f.ctx, edit, nodes.Anew{}))
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		got, err := tx.FileChange("edit")
		want := edit.Decisions[0]
		want.Text = ""
		if err == nil && (!reflect.DeepEqual(got.Files, edit.Files) || !reflect.DeepEqual(got.Decisions, []knowledge.Decision{want})) {
			t.Errorf("%+v", got)
		}
		return err
	}))
}

// A build that knows no edit would build another commit for the same set.
func TestABuildFromBeforeTheEditOfKnowledgeRefusesTheRecords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	known := slices.DeleteFunc(migrations(), func(m db.Migration) bool { return m.Name == "0046_knowledge_edit" })
	if _, err := open(context.Background(), f.dir, known, hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
