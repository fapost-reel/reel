package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A project there was before the setting talks in one session, and what a person chooses is kept and
// said once. A project's column takes no other word.
func TestTheConversationsOfAProjectAreStored(t *testing.T) {
	now := newFixture(t)

	dir := dataDir(t)
	now.must(os.MkdirAll(dir, 0o700))
	d, err := db.Open(db.Config{URL: "sqlite://" + filepath.Join(dir, File)}, driver.Driver)
	now.must(err)
	_, err = (db.Migrator{DB: d, Migrations: migrations()[:10]}).Migrate(d.Context(now.ctx))
	now.must(err)
	copyRows(t, d, filepath.Join(now.dir, File))
	now.must(d.Close())

	s, engine := engineOn(t, dir)
	upgraded := &fixture{T: t, ctx: now.ctx, dir: dir, store: s, project: now.project}
	read := func() (p nodes.Project, said int) {
		upgraded.read(func(tx nodes.Tx) (err error) {
			if p, err = tx.Project(now.project.ID); err != nil {
				return err
			}
			events, err := tx.Events(0, 0)
			for _, e := range events {
				if e.Type == "project.conversations" {
					said++
				}
			}
			return err
		})
		return p, said
	}
	if p, _ := read(); p.Conversations != nodes.OneConversation {
		t.Errorf("an older project talks %q", p.Conversations)
	}
	upgraded.must(engine.SetConversations(now.ctx, now.project.ID, nodes.NewConversation))
	upgraded.must(engine.SetConversations(now.ctx, now.project.ID, nodes.NewConversation))
	if p, said := read(); p.Conversations != nodes.NewConversation || said != 1 {
		t.Errorf("kept %q, said %d times", p.Conversations, said)
	}
	if err := engine.SetConversations(now.ctx, now.project.ID, "both"); err == nil {
		t.Error("another word is taken")
	}
	if err := s.Write(now.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(now.project.ID)
		if err != nil {
			return err
		}
		p.Conversations = "both"
		return tx.UpdateProject(p)
	}); err == nil {
		t.Error("the column takes another word")
	}
}
