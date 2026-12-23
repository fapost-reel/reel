package sqlite

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// A change is kept whole, so that a daemon that starts again builds the same commit; each of its
// states is an event, and a project has one under way.
func TestATeamChangeIsKept(t *testing.T) {
	f := newFixture(t)
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	want := nodes.TeamChange{
		ID: "one", Project: f.project.ID, Branch: "task/team-settings-1", Base: "base", BaseBranch: "main",
		Level: reach.Merge, Keys: []string{"git.base_branch", "worktree.carry"}, Created: true, Text: "worktree.carry: [a]\n",
		Commit: "sha", At: at, State: nodes.TeamSending, UpdatedAt: at,
	}
	f.must(f.engine.RecordTeamChange(f.ctx, want))
	second := want
	second.ID = "two"
	if err := f.engine.RecordTeamChange(f.ctx, second); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a second under way: %v", err)
	}
	want.State, want.PullURL, want.PullNumber, want.OpenedAt = nodes.TeamWaiting, "https://example.invalid/1", 1, at.Add(time.Minute)
	f.must(f.engine.MoveTeamChange(f.ctx, want))
	want.State, want.Reason, want.Landed = nodes.TeamMerged, "", "tip"
	f.must(f.engine.MoveTeamChange(f.ctx, want))
	f.must(f.engine.RecordTeamChange(f.ctx, second))

	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		all, err := tx.TeamChanges(f.project.ID)
		if err != nil || len(all) != 2 || all[1].ID != "two" {
			t.Fatalf("%+v, %v", all, err)
		}
		got, err := tx.TeamChange("one")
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
