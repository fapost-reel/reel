package sqlite

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
)

func finding(change func(*nodes.Finding)) nodes.Finding {
	f := nodes.Finding{
		Scope: journal.Scope{Project: "p", Task: "a", Run: "r", Node: "n"}, ID: "F1", Severity: "P1", Status: nodes.FindingOpen,
		Where: "a.go:1", Summary: "broken", Reason: "why", FoundBy: "review-behaviour", Round: 1, By: journal.Reel,
		At: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC),
	}
	if change != nil {
		change(&f)
	}
	return f
}

// The database and the store of the tests keep and refuse the same.
func TestFindingsAreOnlyAppended(t *testing.T) {
	f := newFixture(t)
	for name, store := range map[string]nodes.Store{"sqlite": f.store, "memory": &nodestest.Memory{}} {
		write := func(row nodes.Finding) error {
			return store.Write(f.ctx, func(tx nodes.Tx) error { return tx.AppendFinding(row) })
		}
		rows := []nodes.Finding{
			finding(nil),
			finding(func(x *nodes.Finding) { x.ID, x.Severity, x.Status = "F2", "P2", nodes.FindingDeferred }),
			finding(func(x *nodes.Finding) { x.Status, x.Run, x.Reason = nodes.FindingFixed, "r2", "" }),
			finding(func(x *nodes.Finding) { x.ID, x.Severity, x.Status, x.Where = "F3", "P3", nodes.FindingDismissed, "" }),
			finding(func(x *nodes.Finding) { x.ID, x.Severity, x.Status = "F4", "P0", nodes.FindingClosed }),
		}
		for _, row := range rows {
			if err := write(row); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		for _, other := range []func(*nodes.Finding){func(x *nodes.Finding) { x.Task = "b" }, func(x *nodes.Finding) { x.Project = "q" }} {
			if err := write(finding(other)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		for why, bad := range map[string]func(*nodes.Finding){
			"an unknown severity": func(x *nodes.Finding) { x.Severity = "P4" },
			"no severity":         func(x *nodes.Finding) { x.Severity = "" },
			"an unknown status":   func(x *nodes.Finding) { x.Status = "gone" },
			"a deferred P0":       func(x *nodes.Finding) { x.Severity, x.Status = "P0", nodes.FindingDeferred },
			"a deferred P1":       func(x *nodes.Finding) { x.Status = nodes.FindingDeferred },
			"no id":               func(x *nodes.Finding) { x.ID = "" },
			"no summary":          func(x *nodes.Finding) { x.Summary = "" },
		} {
			if err := write(finding(bad)); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("%s takes %s: %v", name, why, err)
			}
		}
		var got []nodes.Finding
		if err := store.Read(f.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Findings("p", "a"); return err }); err != nil {
			t.Fatal(err)
		}
		var last int64
		for i := range got {
			if got[i].Seq <= last {
				t.Errorf("%s: row %d has the number %d after %d", name, i, got[i].Seq, last)
			}
			last, got[i].Seq = got[i].Seq, 0
		}
		if !reflect.DeepEqual(got, rows) {
			t.Errorf("%s: %+v", name, got)
		}
		// Those of no task in particular are every task's of the project, and no other project's.
		if err := store.Read(f.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Findings("p", ""); return err }); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(rows)+1 || got[len(rows)].Task != "b" {
			t.Errorf("%s: every task: %+v", name, got)
		}
	}
	for _, statement := range []string{
		"update findings set status = 'closed'",
		"delete from findings",
		"insert or replace into findings select * from findings where seq = 1",
	} {
		if _, err := f.store.db.ExecContext(f.ctx, statement); err == nil {
			t.Errorf("%s was done", statement)
		}
	}
}

func TestWhichFindingsBlock(t *testing.T) {
	for _, c := range []struct {
		severity      string
		status        nodes.FindingStatus
		minor, blocks bool
	}{
		{"P0", nodes.FindingOpen, false, true},
		{"P1", nodes.FindingFixed, false, true},
		{"P1", nodes.FindingClosed, false, false},
		{"P0", nodes.FindingDismissed, false, false},
		{"P2", nodes.FindingOpen, true, false},
		{"P3", nodes.FindingFixed, true, false},
	} {
		row := finding(func(x *nodes.Finding) { x.Severity, x.Status = c.severity, c.status })
		if row.Minor() != c.minor || row.Blocks() != c.blocks {
			t.Errorf("%s %s: minor %t, blocks %t", c.severity, c.status, row.Minor(), row.Blocks())
		}
	}
}
