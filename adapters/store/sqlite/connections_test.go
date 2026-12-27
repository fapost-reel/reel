package sqlite

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestAConnectionIsKeptUntilItsFolderIsAProject(t *testing.T) {
	f := newFixture(t)
	folder, other := filepath.Join(t.TempDir(), "app"), filepath.Join(t.TempDir(), "other")
	link := filepath.Join(t.TempDir(), "link")
	for _, dir := range []string{folder, other} {
		f.must(os.Mkdir(dir, 0o700))
	}
	f.must(os.Symlink(folder, link))
	real, err := filepath.EvalSymlinks(folder)
	f.must(err)
	connections := func() (all []nodes.Connection) {
		f.read(func(tx nodes.Tx) (err error) { all, err = tx.Connections(); return err })
		return all
	}

	f.must(f.engine.KeepConnection(f.ctx, link, ""))
	f.must(f.engine.KeepConnection(f.ctx, folder, "ada"))
	f.must(f.engine.KeepConnection(f.ctx, folder, ""))
	f.must(f.engine.KeepConnection(f.ctx, other, ""))
	all := connections()
	if len(all) != 2 || all[0].Path != real || all[0].Account != "ada" || all[0].At.IsZero() {
		t.Fatalf("kept: %+v", all)
	}
	f.must(f.engine.ForgetConnection(f.ctx, other))
	f.must(f.engine.ForgetConnection(f.ctx, other))
	if all := connections(); len(all) != 1 {
		t.Fatalf("forgotten: %+v", all)
	}

	// Added under another of its names, it takes the account and is being connected no more.
	p, err := f.engine.AddProject(f.ctx, link)
	f.must(err)
	if p.Account != "ada" || len(connections()) != 0 {
		t.Errorf("added: %q %+v", p.Account, connections())
	}
	f.read(func(tx nodes.Tx) error {
		kept, err := tx.Project(p.ID)
		if kept.Account != "ada" {
			t.Errorf("recorded account %q", kept.Account)
		}
		return err
	})

	// A send that ends after its folder became a project leaves no row, and gives the account it went out as.
	late, err := f.engine.AddProject(f.ctx, other)
	f.must(err)
	f.must(f.engine.KeepConnection(f.ctx, other, "bob"))
	f.must(f.engine.KeepConnection(f.ctx, folder, "bob"))
	if all := connections(); len(all) != 0 {
		t.Errorf("a project is being connected: %+v", all)
	}
	// Disconnected and connected again, it is the same project, sent as the account chosen last.
	f.must(f.engine.DisconnectProject(f.ctx, p.ID))
	f.must(f.engine.KeepConnection(f.ctx, folder, "eve"))
	if all := connections(); len(all) != 1 {
		t.Errorf("a disconnected project cannot be connected: %+v", all)
	}
	back, err := f.engine.AddProject(f.ctx, folder)
	f.must(err)
	if back.ID != p.ID || back.Account != "eve" || len(connections()) != 0 {
		t.Errorf("came back as %q sent as %q, %+v", back.ID, back.Account, connections())
	}
	f.read(func(tx nodes.Tx) error {
		first, err := tx.Project(p.ID)
		f.must(err)
		second, err := tx.Project(late.ID)
		if first.Account != "eve" || second.Account != "bob" {
			t.Errorf("accounts %q %q", first.Account, second.Account)
		}
		return err
	})
}
