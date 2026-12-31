package sqlite

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// That a run works in a tree of its own is kept, written once, and refused by a build that does not
// know it.
func TestARunsOwnTreeIsKeptAndWrittenOnce(t *testing.T) {
	f := newFixture(t)
	plain := f.manual("a")
	f.must(f.engine.Cancel(f.ctx, plain.ID, "no"))
	own := plain
	own.ID, own.Previous, own.Tree, own.OwnTree, own.Status = "continued", plain.ID, "/work/trees/a", true, nodes.RunRunning
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.InsertRun(own) }))
	read := func(id string) (got nodes.Run) {
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Run(id); return err }))
		return got
	}
	if !read(own.ID).OwnTree || read(plain.ID).OwnTree {
		t.Errorf("own tree %v, plain %v", read(own.ID).OwnTree, read(plain.ID).OwnTree)
	}
	f.must(f.store.Close())
	db := raw(t, f.dir)
	if _, err := db.Exec("update runs set own_tree = 0 where id = ?", own.ID); err == nil {
		t.Error("the mark was changed")
	}
	f.must(db.Close())
	known := migrations()
	if _, err := open(context.Background(), f.dir, known[:len(known)-1], hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}

// A continuation is written past every guard of the real records: the node that is done without an
// attempt, its change and the decision that says what the new run continues.
func TestAContinuedRunIsWritten(t *testing.T) {
	f := newFixture(t)
	source := processtest.New()
	source.Proc.Routes[process.T1] = processtest.Route(process.T1)
	source.Proc.Routes[process.T1].Stages[2].Checks = true
	f.engine.Source = source
	f.must(f.engine.SetAutopilot(f.ctx, f.project.ID, nodes.Off))
	old := f.manual("a")
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change} {
		f.must(f.engine.Finish(f.ctx, f.claim(old.ID).ID, output(kind)))
	}
	red := executors.Result{Status: executors.Completed, Kind: artifacts.Verification, Framed: true, Checked: true,
		Artifact: []byte("---\nresult: failed\nchecks: blocked\njudged: 1\n---\n# Verification\n## Checks run by Reel\ngo: tests (go test): blocked (red without the change too: a)\n\n## The agent's report\n\n## Judged\n\n- fault | the brief | go test\n")}
	f.must(f.engine.Finish(f.ctx, f.claim(old.ID).ID, red))
	stuck, err := f.engine.MayContinue(f.ctx, old.ID)
	f.must(err)
	base := strings.Repeat("d", 40)
	next, err := f.engine.ContinueOnFresh(f.ctx, stuck, base, "/work/trees/next", strings.Repeat("1", 40))
	f.must(err)
	f.read(func(tx nodes.Tx) error {
		list, err := tx.Nodes(next.ID)
		if err != nil {
			return err
		}
		if len(list) != 2 || list[0].Status != nodes.NodeCompleted || list[0].Output == "" || list[1].Stage != "verify" {
			t.Errorf("%+v", list)
		}
		on, err := nodes.ContinuedOnFresh(tx, old.ID)
		if !on {
			t.Error("nothing says that the run was continued")
		}
		return err
	})
}
