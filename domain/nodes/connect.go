package nodes

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Connection is a folder a person is connecting that is no project yet. All else about it is read
// from its git and the forge each time.
type Connection struct {
	// Path is the folder by its real name.
	Path string
	// Account is the one chosen to send its branch as, "" where none was.
	Account string
	At      time.Time
}

// RealFolder is the name a connection is kept under: the path with its links followed, or cleaned
// where the folder is not there.
func RealFolder(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// SameFolder reports whether two paths name one folder, under whatever names.
func SameFolder(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	first, errA := os.Stat(a)
	second, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(first, second)
}

// connection is the one of the folder among those there are.
func connection(tx Tx, path string) (Connection, bool, error) {
	all, err := tx.Connections()
	at := slices.IndexFunc(all, func(c Connection) bool { return SameFolder(c.Path, path) })
	if at < 0 {
		return Connection{}, false, err
	}
	return all[at], true, err
}

// KeepConnection notes that the folder is being connected; an account "" keeps the one there is. A
// folder that became a project meanwhile gets no note, and the account where it has none.
func (e *Engine) KeepConnection(ctx context.Context, path, account string) error {
	return e.Store.Write(ctx, func(tx Tx) error {
		projects, err := tx.Projects()
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(projects, func(p Project) bool { return SameFolder(p.Path, path) }); i >= 0 {
			if p := projects[i]; account != "" && p.Account == "" {
				p.Account = account
				return tx.UpdateProject(p)
			}
			return nil
		}
		c, there, err := connection(tx, path)
		if err != nil {
			return err
		}
		if !there {
			c = Connection{Path: RealFolder(path), At: e.Now().UTC()}
		}
		if account != "" {
			c.Account = account
		}
		return tx.PutConnection(c)
	})
}

// ForgetConnection takes the note of the folder away. Nothing of the folder is touched.
func (e *Engine) ForgetConnection(ctx context.Context, path string) error {
	return e.Store.Write(ctx, func(tx Tx) error {
		c, there, err := connection(tx, path)
		if err != nil || !there {
			return err
		}
		return tx.DropConnection(c.Path)
	})
}
