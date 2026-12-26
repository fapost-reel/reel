package sqlite

import (
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// The schema is the last guard of history, so it is tried with SQL that goes around the rules.
func TestHistoryCannotBeChanged(t *testing.T) {
	f := newFixture(t)
	run := f.manual("a")
	one := 1.0
	for i, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		a := f.claim(run.ID)
		res := output(kind)
		res.Model = "sonnet-5"
		if i == 0 {
			res.Usage = []journal.Measurement{{Metric: "tokens.output", Value: &one, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"}}
		}
		f.must(f.engine.Finish(f.ctx, a.ID, res))
	}
	f.must(f.engine.Accept(f.ctx, run.ID, true, ""))
	// One change of the team's file that has ended and one under way.
	ended := nodes.FileChange{ID: "t1", Kind: nodes.TeamSettings, Project: f.project.ID, Branch: "b", Base: "c", BaseBranch: "main", Level: reach.Merge, Keys: []string{"forge"}, Text: "x", Commit: "d", At: time.Now(), State: nodes.ChangeSending, UpdatedAt: time.Now()}
	f.must(f.engine.RecordFileChange(f.ctx, ended, nodes.Anew{}))
	ended.State = nodes.ChangeMerged
	f.must(f.engine.MoveFileChange(f.ctx, ended))
	going := ended
	going.ID, going.State = "t2", nodes.ChangeSending
	f.must(f.engine.RecordFileChange(f.ctx, going, nodes.Anew{}))
	going.State = nodes.ChangeWaiting
	f.must(f.engine.MoveFileChange(f.ctx, going))
	edits := going
	edits.ID, edits.Kind, edits.State, edits.Keys, edits.Text = "t4", nodes.RoadmapEdits, nodes.ChangeSending, nil, ""
	edits.Edits = []nodes.RoadmapEdit{{Spec: "reel", Handle: "i-1", Action: nodes.EditCheck, Task: "a"}}
	f.must(f.engine.RecordFileChange(f.ctx, edits, nodes.Anew{}))
	open, err := f.auto("b", 5)
	f.must(err)
	active := f.claim(open.ID)

	newArtifact := func(digest string) string {
		return "insert into artifacts select 'n" + digest + "', project_id, task_id, kind, schema_version, producer, producer_node, producer_attempt, inputs, '" + digest + "', size, created_at from artifacts limit 1"
	}
	columnsAfterID := strings.TrimPrefix(changeColumns, "id, ")

	for name, statement := range map[string]string{
		"a finished run":              "update runs set status = 'running' where id = '" + run.ID + "'",
		"its reason":                  "update runs set reason = 'x' where id = '" + run.ID + "'",
		"a run's brief":               "update runs set brief = brief || '' , base_commit = 'x' where id = '" + open.ID + "'",
		"a run's task":                "update runs set task_id = 'a' where id = '" + open.ID + "'",
		"a run's route":               "update runs set route = '{}' where id = '" + open.ID + "'",
		"a run's level":               "update runs set reach = 'commit' where id = '" + open.ID + "'",
		"a finished node":             "update nodes set status = 'pending' where run_id = '" + run.ID + "'",
		"a node's inputs":             "update nodes set inputs = '[]' where run_id = '" + open.ID + "'",
		"a node's limit":              "update nodes set max_attempts = 9 where run_id = '" + open.ID + "'",
		"a node's model":              "update nodes set model = 'x' where run_id = '" + open.ID + "'",
		"a node back to the start":    "update nodes set status = 'pending' where run_id = '" + open.ID + "'",
		"a finished attempt":          "update attempts set message = 'x' where status = 'completed'",
		"an attempt's request":        "update attempts set model = 'x' where id = '" + active.ID + "'",
		"an attempt's number":         "update attempts set number = 7 where id = '" + active.ID + "'",
		"a task":                      "update tasks set created_at = 'x'",
		"a project's path":            "update projects set path = '/other'",
		"an artifact":                 "update artifacts set digest = 'x'",
		"an event":                    "update events set reason = 'x'",
		"an observation":              "update observations set value = 0",
		"a decision":                  "update decisions set choice = 'rejected'",
		"an acceptance":               "update acceptances set status = 'rejected'",
		"a replaced artifact":         "insert or replace into artifacts select id, project_id, task_id, kind, schema_version, producer, producer_node, producer_attempt, inputs, '" + strings.Repeat("a", 64) + "', size, created_at from artifacts limit 1",
		"a replaced active attempt":   "insert or replace into attempts select 'z', node_id, 9, status, runtime, provider, model, actual_model, runtime_version, tree_hash, failure, message, created_at from attempts where id = '" + active.ID + "'",
		"an artifact with no digest":  newArtifact(""),
		"an artifact with half a one": newArtifact(strings.Repeat("a", 32)),
		"a digest that is not hex":    newArtifact(strings.Repeat("g", 64)),
		"unavailable with a value":    "insert into observations (project_id, task_id, run_id, node_id, attempt_id, metric, value, unit, source, availability, method_version, occurred_at, recorded_at) values ('','','','','','m',0,'u','s','unavailable','1','','')",
		"not applicable with a value": "insert into observations (project_id, task_id, run_id, node_id, attempt_id, metric, value, unit, source, availability, method_version, occurred_at, recorded_at) values ('','','','','','m',0,'u','s','not_applicable','1','','')",
		"measured without a value":    "insert into observations (project_id, task_id, run_id, node_id, attempt_id, metric, value, unit, source, availability, method_version, occurred_at, recorded_at) values ('','','','','','m',null,'u','s','measured','1','','')",
		"estimated without a value":   "insert into observations (project_id, task_id, run_id, node_id, attempt_id, metric, value, unit, source, availability, method_version, occurred_at, recorded_at) values ('','','','','','m',null,'u','s','estimated','1','','')",
		"an ended team change":        "update team_changes set reason = 'x' where id = 't1'",
		"a team change's text":        "update team_changes set content = 'y' where id = 't2'",
		"a team change's commit":      "update team_changes set commit_hash = 'y' where id = 't2'",
		"a team change back":          "update team_changes set state = 'sending' where id = 't2'",
		"a second under way":          "insert into team_changes (" + changeColumns + ") select 't3', " + columnsAfterID + " from team_changes where id = 't2'",
		"a change's kind":             "update team_changes set kind = 'knowledge' where id = 't2'",
		"a set's files":               "update team_changes set files = 'y' where id = 't2'",
		"a set's decisions":           "update team_changes set decisions = 'y' where id = 't2'",
		"a set's edits":               "update team_changes set edits = 'y' where id = 't4'",
		"a kind that is none":         "insert into team_changes (" + changeColumns + ") select 't5', " + strings.Replace(columnsAfterID, "kind", "'other'", 1) + " from team_changes where id = 't4'",
		"a deleted team change":       "delete from team_changes",
		"a deleted project":           "delete from projects",
		"a deleted task":              "delete from tasks",
		"a deleted run":               "delete from runs",
		"a deleted node":              "delete from nodes",
		"a deleted attempt":           "delete from attempts",
		"a deleted artifact":          "delete from artifacts",
		"a deleted event":             "delete from events",
		"a deleted observation":       "delete from observations",
		"a deleted decision":          "delete from decisions",
		"a deleted acceptance":        "delete from acceptances",
	} {
		// Foreign keys would refuse some of these by themselves; they are off to try the guards.
		conn, err := f.store.db.Pool().Conn(f.ctx)
		f.must(err)
		_, err = conn.ExecContext(f.ctx, "pragma foreign_keys = off")
		f.must(err)
		if _, err := conn.ExecContext(f.ctx, statement); err == nil {
			t.Errorf("%s: %s was let through", name, statement)
		}
		_, err = conn.ExecContext(f.ctx, "pragma foreign_keys = on")
		f.must(err)
		f.must(conn.Close())
	}
}
