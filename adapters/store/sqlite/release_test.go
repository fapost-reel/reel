package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// That a run prepares a release is kept, written once, and refused by a build that does not know it.
func TestAReleaseRunIsKeptAndWrittenOnce(t *testing.T) {
	f := newFixture(t)
	plain := f.manual("a")
	f.must(f.engine.CreateTask(f.ctx, f.project.ID, nodes.NewTask{ID: "b", Title: "b"}))
	release := plain
	release.ID, release.Task, release.Tree, release.Release = "release-run", "b", "/work/trees/b", true
	f.must(f.store.Write(f.ctx, func(tx nodes.Tx) error { return tx.InsertRun(release) }))
	read := func(id string) (got nodes.Run) {
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { got, err = tx.Run(id); return err }))
		return got
	}
	if !read(release.ID).Release || read(plain.ID).Release || read(release.ID).InCheckout() {
		t.Errorf("release %+v, plain %v", read(release.ID), read(plain.ID).Release)
	}
	f.must(f.store.Close())
	db := raw(t, f.dir)
	if _, err := db.Exec("update runs set release = 0 where id = ?", release.ID); err == nil {
		t.Error("the mark was changed")
	}
	if _, err := db.Exec("update runs set release = 1 where id = ?", plain.ID); err == nil {
		t.Error("the mark was set")
	}
	f.must(db.Close())
	// The build that has not this migration leaves the records alone.
	known := migrations()
	if _, err := open(context.Background(), f.dir, known[:len(known)-1], hooks{}); !errors.Is(err, ErrNewer) {
		t.Error("an older build opened the records", err)
	}
}
