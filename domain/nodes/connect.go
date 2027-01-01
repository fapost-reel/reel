package nodes

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// Connection is a folder a person is connecting that is no project yet. All else about it is read
// from its git and the forge each time.
type Connection struct {
	// Path is the folder by its real name.
	Path string
	// Account is the one chosen to send its branch as, "" where none was.
	Account string
	// Trust is the person's answer, which goes over to the project.
	Trust Trust
	At    time.Time
}

// FolderReading is what an agent proposed for a folder that is being connected. Its content is the caller's.
type FolderReading struct {
	// Path is the folder by its real name; there is one reading of a folder.
	Path    string
	Content []byte
	At      time.Time
}

// ReadingOf is what is kept of the folder, ErrNotFound when nothing is.
func (e *Engine) ReadingOf(ctx context.Context, path string) (out FolderReading, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		var there bool
		out, there, err = reading(tx, path)
		if err == nil && !there {
			err = ErrNotFound
		}
		return err
	})
	return out, err
}

// KeepReading keeps what an agent proposed for a folder, in place of what was there. A folder that is
// no project, project "", goes on the list of those being connected in the same write.
func (e *Engine) KeepReading(ctx context.Context, path, project string, content []byte) error {
	return e.Store.Write(ctx, func(tx Tx) error {
		kept, there, err := reading(tx, path)
		if err != nil {
			return err
		}
		if !there {
			kept.Path = RealFolder(path)
		}
		kept.Content, kept.At = content, e.Now().UTC()
		if err := tx.PutFolderReading(kept); err != nil {
			return err
		}
		if project != "" {
			return nil
		}
		_, there, err = connection(tx, path)
		if err != nil || there {
			return err
		}
		return tx.PutConnection(Connection{Path: RealFolder(path), At: e.Now().UTC()})
	})
}

// reading is the one of the folder among those there are.
func reading(tx Tx, path string) (FolderReading, bool, error) {
	all, err := tx.FolderReadings()
	at := slices.IndexFunc(all, func(r FolderReading) bool { return SameFolder(r.Path, path) })
	if at < 0 {
		return FolderReading{}, false, err
	}
	return all[at], true, err
}

// dropReading takes what was proposed for the folder away: it was used, or nobody will use it.
func dropReading(tx Tx, path string) error {
	kept, there, err := reading(tx, path)
	if err != nil || !there {
		return err
	}
	return tx.DropFolderReading(kept.Path)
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
// folder that became a project meanwhile gets no note, and the account where it has none. What was
// proposed for the folder goes in the same write: its commit is made.
func (e *Engine) KeepConnection(ctx context.Context, path, account string) error {
	return e.Store.Write(ctx, func(tx Tx) error {
		if err := dropReading(tx, path); err != nil {
			return err
		}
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

// ForgetConnection takes the note of the folder away, and what was proposed for it. Nothing of the
// folder is touched.
func (e *Engine) ForgetConnection(ctx context.Context, path string) error {
	return e.Store.Write(ctx, func(tx Tx) error {
		if err := dropReading(tx, path); err != nil {
			return err
		}
		c, there, err := connection(tx, path)
		if err != nil || !there {
			return err
		}
		return tx.DropConnection(c.Path)
	})
}

// FolderReadingStarted writes into the journal that an agent reads a folder being connected, of the project
// it is or of none. Nothing of what is said is written.
func (e *Engine) FolderReadingStarted(ctx context.Context, project, path string) error {
	return e.folderReadingEvent(ctx, journal.Person, project, "reading.started", path)
}

// FolderReadingEnded writes how it ended.
func (e *Engine) FolderReadingEnded(ctx context.Context, project, path, how string) error {
	return e.folderReadingEvent(ctx, journal.Reel, project, "reading.ended", path+": "+how)
}

func (e *Engine) folderReadingEvent(ctx context.Context, by journal.Actor, project, kind, reason string) error {
	return e.write(ctx, by, func(c *change) error {
		return c.event(journal.Scope{Project: project}, kind, reason)
	})
}
