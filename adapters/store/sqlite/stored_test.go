package sqlite

import (
	"reflect"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// The route a run pinned is frozen for ever, so its stored shape is pinned here: a run of today
// must read the same after any renaming in the code.
const storedT1Stage = `{"name":"analyze","inputs":["brief"],"output":"specification","max_attempts":2,` +
	`"executor":{"runtime":"claude-code","provider":"subscription","model":"sonnet"},"instruction_version":"none","acts_outside":false}`

// storedShape is storedT1Stage as a run of the fixture writes it: with the version of its text.
func storedShape() string {
	return strings.Replace(storedT1Stage, `"none"`, `"`+processtest.Route(process.T1).Stages[0].InstructionVersion+`"`, 1)
}

func (f *fixture) column(query string, args ...any) (value string) {
	f.Helper()
	f.must(f.store.db.QueryRowContext(f.ctx, query, args...).Scan(&value))
	return value
}

func TestTheStoredShapes(t *testing.T) {
	f := newFixture(t)
	run := f.manual("a")

	route := f.column("select route from runs where id = ?", run.ID)
	if want := `{"schema":1,"class":"T1","version":"T1/fixture","stages":[` + storedShape() + `,`; !strings.HasPrefix(route, want) {
		t.Errorf("route:\n%s", route)
	}
	want := `{"schema":1,"items":["` + run.Brief + `"]}`
	if got := f.column("select inputs from nodes where run_id = ?", run.ID); got != want {
		t.Errorf("a node's inputs: %s", got)
	}
	if got := f.column("select inputs from artifacts where id = ?", run.Brief); got != `{"schema":1,"items":null}` {
		t.Errorf("an artifact's inputs: %s", got)
	}
	f.must(f.engine.Cancel(f.ctx, run.ID, "no"))
	if got := f.column("select options from decisions where run_id = ?", run.ID); !strings.HasPrefix(got, `{"schema":1,"items":[`) {
		t.Errorf("a decision's options: %s", got)
	}

	// And what was written by version 1 is read by every later code.
	literal := `{"schema":1,"class":"T1","version":"t1/1","stages":[` + storedT1Stage + `]}`
	one := processtest.Route(process.T1)
	one.Version, one.Stages = "t1/1", one.Stages[:1]
	one.Stages[0].InstructionVersion = "none"
	if got, err := decodeRoute(literal); err != nil || !reflect.DeepEqual(got, one) {
		t.Errorf("a stored literal: %+v, %v", got, err)
	}

	one.External = []external.Stage{{Name: "qa", Signal: external.Person}}
	outside := strings.TrimSuffix(literal, "}") + `,"external":[{"name":"qa","signal":"person"}]}`
	if got := encodeRoute(one); got != outside {
		t.Errorf("a route with an external stage:\n%s", got)
	}
	if got, err := decodeRoute(outside); err != nil || !reflect.DeepEqual(got, one) {
		t.Errorf("read back: %+v, %v", got, err)
	}

	f.read(func(tx nodes.Tx) error {
		got, err := tx.Run(run.ID)
		if !reflect.DeepEqual(got.Route, processtest.Route(process.T1)) {
			t.Errorf("read back: %+v", got.Route)
		}
		return err
	})
}

func TestAnUnknownStoredVersionIsNotRead(t *testing.T) {
	f := newFixture(t)
	run := f.manual("a")
	insert := func(route, artifactVersion string) {
		t.Helper()
		_, err := f.store.db.ExecContext(f.ctx, `insert into runs select 'other', project_id, task_id, mode, 'cancelled', need, reason,
			class, ?, brief, base_commit, tree, previous, created_at, reach, branch, issue, fix, release, own_tree from runs where id = ?`, route, run.ID)
		f.must(err)
		_, err = f.store.db.ExecContext(f.ctx, `insert into artifacts select 'new', project_id, task_id, kind, `+artifactVersion+`, producer,
			producer_node, producer_attempt, inputs, digest, size, created_at from artifacts where id = ?`, run.Brief)
		f.must(err)
	}
	insert(`{"schema":2,"stages":[]}`, "2")
	for name, read := range map[string]func(nodes.Tx) error{
		"a route":     func(tx nodes.Tx) error { _, err := tx.Run("other"); return err },
		"an artifact": func(tx nodes.Tx) error { _, err := tx.Artifact("new"); return err },
	} {
		if err := f.store.Read(f.ctx, read); err == nil || !strings.Contains(err.Error(), "version") {
			t.Errorf("%s of a later version: %v", name, err)
		}
	}
}

// A field added to a route and forgotten here would be lost on the way to the database.
func TestEveryFieldOfARouteIsStored(t *testing.T) {
	route := processtest.Route(process.T1)
	route.Stages = route.Stages[1:2]
	route.Stages[0].ActsOutside, route.Stages[0].Checks, route.Stages[0].Evidence, route.Stages[0].Hooks, route.Stages[0].Settles = true, true, true, true, true
	route.Stages[0].Knowledge, route.Stages[0].Stacks, route.Stages[0].Inert, route.Stages[0].Access, route.Stages[0].Covers, route.Stages[0].Proves, route.Stages[0].Carries, route.Stages[0].Place, route.Stages[0].Compares = true, true, true, true, true, true, true, true, true
	route.Stages[0].Grounds = true
	route.Stages[0].Named = true
	route.Depth, route.NoKnowledge = process.Lean, true
	route.ReReview = route.Stages[0]
	route.ReReview.Name = process.ReReview
	route.External = []external.Stage{{Name: "team-review", Signal: external.Person}, {Name: "qa", Signal: external.Person}}
	for _, v := range []any{route, route.Stages[0], route.Stages[0].Executor, route.External[0]} {
		value := reflect.ValueOf(v)
		for i := range value.NumField() {
			if value.Field(i).IsZero() {
				t.Fatalf("the test leaves %s empty", value.Type().Field(i).Name)
			}
		}
	}
	got, err := decodeRoute(encodeRoute(route))
	if err != nil || !reflect.DeepEqual(got, route) {
		t.Errorf("%+v, %v", got, err)
	}
}
