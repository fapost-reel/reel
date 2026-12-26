package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// That a run is a small fix is kept, written once, and refused by a build that does not know it.
func TestAFixIsKeptAndWrittenOnce(t *testing.T) {
	f := newFixture(t)
	source := processtest.New()
	source.Proc.Routes[process.T1] = processtest.Route(process.T1)
	f.engine.Source = source
	f.must(f.engine.SetAutopilot(f.ctx, f.project.ID, nodes.Off))
	f.must(f.engine.CreateTask(f.ctx, f.project.ID, nodes.NewTask{ID: "a", Title: "a"}))
	chosen, err := f.engine.PrepareFix(f.ctx, f.project.ID, "a", "abc")
	f.must(err)
	r, err := f.engine.StartFix(f.ctx, f.project.ID, "a", chosen, "/work/trees/a", nodes.Begun{Level: f.project.Reach})
	f.must(err)
	plain := f.manual("b")
	read := func(id string) (got nodes.Run) {
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Run(id); return err }))
		return got
	}
	if !read(r.ID).Fix || read(plain.ID).Fix {
		t.Errorf("fix %v, manual %v", read(r.ID).Fix, read(plain.ID).Fix)
	}
	f.must(f.store.Close())
	db := raw(t, f.dir)
	if _, err := db.Exec("update runs set fix = 0 where id = ?", r.ID); err == nil {
		t.Error("the mark was changed")
	}
	if _, err := db.Exec("update runs set fix = 1 where id = ?", plain.ID); err == nil {
		t.Error("the mark was set")
	}
	f.must(db.Close())
	// The build that has not this migration leaves the records alone.
	known := migrations()
	if _, err := open(context.Background(), f.dir, known[:len(known)-1], hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
