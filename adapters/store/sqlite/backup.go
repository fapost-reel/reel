package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"go.laravel.com/db"
)

// What the data directory holds beside the database: the copies made before migrations, the note
// of a migration that is under way, and the lock of whoever brings the schema up to date.
const (
	backupsName = "backups"
	underWay    = "migrating.json"
	recordsLock = "records.lock"
	// keptCopies is how many copies stay.
	keptCopies = 20
	copyPrefix = "reel-"
	copyStamp  = "20060102T150405.000000000Z"
)

// hooks are what a test puts in the way of bringing the schema up to date.
type hooks struct {
	now func() time.Time
	// step is called after each step on disk; a test ends the work there, as a kill would.
	step func(string)
	// hold keeps what a return takes after the migration, see Holding.
	hold bool
}

func (h hooks) time() time.Time {
	if h.now == nil {
		return time.Now()
	}
	return h.now()
}

func (h hooks) reached(step string) {
	if h.step != nil {
		h.step(step)
	}
}

// ErrNewer says that the records were kept by a newer build, which this one does not write over.
var ErrNewer = errors.New("These records were kept by a newer Reel")

// MigrationError is a migration that failed. Copy is the copy made before it, "" when the database
// had nothing to keep, and Failed the broken database, kept beside. Return is why the copy could not
// be put back, nil when it was.
type MigrationError struct {
	Cause        error
	Copy, Failed string
	Return       error
}

func (e *MigrationError) Error() string {
	said := "the records could not be brought up to date: " + e.Cause.Error()
	switch {
	case e.Copy == "":
		return said
	case e.Return != nil:
		return fmt.Sprintf("%s\nThey could not be put back yet: %v. The copy is %s, and the next start tries again.", said, e.Return, e.Copy)
	}
	return fmt.Sprintf("%s\nThey were put back as they were, from %s. The broken database is kept as %s.", said, e.Copy, e.Failed)
}

func (e *MigrationError) Unwrap() error { return e.Cause }

// Copy is a copy of the records made before a migration.
type Copy struct {
	Path string
	At   time.Time
	Size int64
}

// BackupsDir is where the copies of the records in dir are.
func BackupsDir(dir string) string { return filepath.Join(dir, backupsName) }

// LastCopy is the newest copy of the records in dir; ok is false when there is none.
func LastCopy(dir string) (c Copy, ok bool, err error) {
	all, err := copiesOf(dir)
	if err != nil || len(all) == 0 {
		return Copy{}, false, err
	}
	return all[0], true, nil
}

// copiesOf are the copies in dir, the newest first. A copy that was not finished has another name.
func copiesOf(dir string) ([]Copy, error) {
	entries, err := os.ReadDir(BackupsDir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Copy
	for _, e := range slices.Backward(entries) {
		name, ok := strings.CutPrefix(e.Name(), copyPrefix)
		if !ok || !strings.HasSuffix(name, ".db") || len(name) < len(copyStamp) {
			continue
		}
		at, err := time.Parse(copyStamp, name[:len(copyStamp)])
		if err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, Copy{Path: filepath.Join(BackupsDir(dir), e.Name()), At: at, Size: info.Size()})
	}
	return out, nil
}

// upgrade brings the schema of the database in dir to the level of list and returns it open. Records
// of a newer build are refused before anything of them is written. Before the first migration of
// records that are there a copy is made, and a migration that fails has it put back.
func upgrade(ctx context.Context, dir string, list []db.Migration, h hooks) (*db.DB, error) {
	unlock, err := lockRecords(dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// A migration that a kill cut off left the records between two levels.
	if err := putBack(dir, h); err != nil {
		return nil, fmt.Errorf("the records of an update that did not finish cannot be put back: %w", err)
	}
	if err := rollBack(ctx, filepath.Join(dir, File)); err != nil {
		return nil, fmt.Errorf("sqlite: what a cut off write left cannot be rolled back: %w", err)
	}
	ran, err := applied(ctx, filepath.Join(dir, File))
	if err != nil {
		return nil, fmt.Errorf("sqlite: the records cannot be read: %w", err)
	}
	pending := map[string]bool{}
	for _, m := range list {
		pending[m.Name] = true
	}
	var unknown []string
	for _, name := range ran {
		if _, known := pending[name]; !known {
			unknown = append(unknown, name)
		}
		delete(pending, name)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("%w (%s). Start that one, or put back a copy from %s", ErrNewer, slices.Max(unknown), BackupsDir(dir))
	}
	var note pendingNote
	if len(ran) > 0 && len(pending) > 0 {
		at := h.time()
		path, err := keepCopy(ctx, dir, slices.Max(ran), at)
		if err != nil {
			return nil, fmt.Errorf("no copy of the records could be made, so they were not changed: %w", err)
		}
		note = pendingNote{Copy: filepath.Base(path), Failed: copyPrefix + "failed-" + at.UTC().Format(copyStamp) + ".db"}
		if err := writeNote(dir, note); err != nil {
			return nil, fmt.Errorf("the update cannot be noted, so the records were not changed: %w", err)
		}
		if h.hold {
			// Written before anything is changed, so that the parent can return the records whenever
			// this process ends.
			if err := writeAt(filepath.Join(dir, switching), note); err != nil {
				return nil, fmt.Errorf("the switch cannot be noted, so the records were not changed: %w", err)
			}
		}
	}
	h.reached("migrating")
	d, err := writer(dir)
	if err != nil {
		return nil, err
	}
	if _, err := (db.Migrator{DB: d, Migrations: list}).Migrate(d.Context(ctx)); err != nil {
		failed := &MigrationError{Cause: err}
		if closed := d.Close(); closed != nil {
			failed.Cause = errors.Join(err, closed)
		}
		if note.Copy != "" {
			failed.Copy, failed.Failed = filepath.Join(BackupsDir(dir), note.Copy), filepath.Join(dir, note.Failed)
			failed.Return = putBack(dir, h)
		}
		return nil, failed
	}
	if note.Copy != "" {
		if err := removeNote(dir); err != nil {
			return nil, errors.Join(err, d.Close())
		}
	}
	return d, nil
}

// lockRecords keeps a second process that opens the same database from copying or returning it
// meanwhile. The system gives the lock up when the process ends, however it ends.
func lockRecords(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, recordsLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return func() { _ = f.Close() }, nil
}

// readOnly is a connection that writes nothing of the records. It reads what is in the journal of
// the database too.
func readOnly(path string) (*sql.DB, error) {
	return sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String()+"?mode=ro&_pragma=busy_timeout(5000)")
}

// rollBack finishes what a kill cut off in a database that keeps no WAL, such as one just put back.
// Its journal returns it to what was committed, which a connection that writes nothing cannot do,
// and without that it cannot be read at all.
func rollBack(ctx context.Context, path string) (err error) {
	if _, err := os.Stat(path + "-journal"); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	d, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	var tables int
	return d.QueryRowContext(ctx, "select count(*) from sqlite_schema").Scan(&tables)
}

// applied are the names of the migrations the database at path has run, none when there is no
// database or it holds nothing yet. The framework's Migrator passes over a name it does not know and
// creates its table first, so this is asked before it.
func applied(ctx context.Context, path string) (names []string, err error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	d, err := readOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	var tables int
	if err := d.QueryRowContext(ctx, "select count(*) from sqlite_schema where type = 'table' and name = 'migrations'").Scan(&tables); err != nil || tables == 0 {
		return nil, err
	}
	return texts(ctx, d, "select migration from migrations")
}

// querier is a database or a transaction of one.
type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func texts(ctx context.Context, d querier, query string) (out []string, err error) {
	rows, err := d.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// keepCopy returns a copy of the records in dir as they are, at the level named. When the newest
// copy holds the same records it is that one, so that a migration that fails again and again pushes
// no older copy out.
func keepCopy(ctx context.Context, dir, level string, at time.Time) (string, error) {
	folder := BackupsDir(dir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	// What a kill left of a copy.
	if left, err := filepath.Glob(filepath.Join(folder, ".*.partial")); err == nil {
		for _, path := range left {
			_ = os.Remove(path)
		}
	}
	all, err := copiesOf(dir)
	if err != nil {
		return "", err
	}
	records := filepath.Join(dir, File)
	if len(all) > 0 && same(ctx, all[0].Path, records) {
		return all[0].Path, nil
	}
	name := copyPrefix + at.UTC().Format(copyStamp) + "-" + level + ".db"
	path, partial := filepath.Join(folder, name), filepath.Join(folder, "."+name+".partial")
	if err := vacuumInto(ctx, records, partial); err != nil {
		_ = os.Remove(partial)
		return "", err
	}
	if err := publish(partial, path); err != nil {
		return "", err
	}
	// A copy too many is no reason to keep the build from its records.
	_ = prune(dir, path)
	return path, nil
}

func vacuumInto(ctx context.Context, from, to string) (err error) {
	d, err := readOnly(from)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	_, err = d.ExecContext(ctx, "vacuum into ?", to)
	return err
}

// prune removes the copies past the newest ones. The one a return needs stays, whatever its age by
// its name says.
func prune(dir, needed string) error {
	all, err := copiesOf(dir)
	if err != nil {
		return err
	}
	for i, c := range all {
		if i >= keptCopies && c.Path != needed {
			if err := os.Remove(c.Path); err != nil {
				return err
			}
		}
	}
	return nil
}

// same reports whether two databases hold the same records. The files differ even then, so the
// schema and the rows are compared. What cannot be read counts as a difference.
func same(ctx context.Context, a, b string) bool {
	first, err := fingerprint(ctx, a)
	if err != nil {
		return false
	}
	second, err := fingerprint(ctx, b)
	return err == nil && first == second
}

func fingerprint(ctx context.Context, path string) (sum string, err error) {
	d, err := readOnly(path)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	h := sha256.New()
	if err := rowsInto(ctx, h, d, "select type, name, sql from sqlite_schema order by type, name"); err != nil {
		return "", err
	}
	tables, err := texts(ctx, d, "select name from sqlite_schema where type = 'table' order by name")
	if err != nil {
		return "", err
	}
	for _, name := range tables {
		quoted := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		fmt.Fprintf(h, "table %q\n", name)
		if err := rowsInto(ctx, h, d, "select * from "+quoted+" order by rowid"); err != nil {
			return "", err
		}
	}
	return string(h.Sum(nil)), nil
}

// rowsInto writes the rows of the query into h, without the columns that skip names.
func rowsInto(ctx context.Context, h hash.Hash, d querier, query string, skip ...string) error {
	rows, err := d.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	values := make([]any, len(columns))
	into := make([]any, len(columns))
	for i := range values {
		into[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return err
		}
		for i, v := range values {
			if slices.Contains(skip, columns[i]) {
				continue
			}
			fmt.Fprintf(h, "%T %q,", v, fmt.Sprint(v))
		}
		fmt.Fprintln(h)
	}
	return rows.Err()
}

// pendingNote says that a migration is under way: the copy made before it, and the name the broken
// database gets. Both are names inside the data directory's own folders.
type pendingNote struct {
	Copy   string `json:"copy"`
	Failed string `json:"failed"`
}

// writeNote puts the note in place whole or not at all.
func writeNote(dir string, n pendingNote) error { return writeAt(filepath.Join(dir, underWay), n) }

func writeAt(path string, n pendingNote) error {
	content, err := json.Marshal(n)
	if err != nil {
		return err
	}
	partial := path + ".partial"
	if err := os.WriteFile(partial, content, 0o600); err != nil {
		return err
	}
	return publish(partial, path)
}

// publish gives a finished file its name, only once its content would survive a crash, and makes the
// name survive one too.
func publish(partial, path string) error {
	if err := synced(partial); err != nil {
		return err
	}
	if err := os.Rename(partial, path); err != nil {
		return err
	}
	return synced(filepath.Dir(path))
}

func removeNote(dir string) error {
	return errors.Join(os.Remove(filepath.Join(dir, underWay)), synced(dir))
}

// The files SQLite keeps beside a database. Read into another database, they would damage it.
var sidecars = []string{"-wal", "-shm", "-journal"}

// putBack returns the records to the copy named by the note of a migration, and does nothing when
// there is no note. Every step can be done again, so a kill in the middle only has it run anew. The
// broken database stays beside under the name of the note.
func putBack(dir string, h hooks) error {
	n, ok, err := readNote(filepath.Join(dir, underWay))
	if err != nil || !ok {
		return err
	}
	copied := filepath.Join(BackupsDir(dir), n.Copy)
	// Without the copy nothing is moved.
	if _, err := os.Stat(copied); err != nil {
		return fmt.Errorf("the copy to put back: %w", err)
	}
	records, failed := filepath.Join(dir, File), filepath.Join(dir, n.Failed)
	h.reached("return")
	// Once the broken database stands under its own name, what is under the usual one is a copy
	// that was being put in place, and is made again.
	if _, err := os.Stat(failed); errors.Is(err, fs.ErrNotExist) {
		// The journal goes first: without its database it would be read into the next one.
		for _, s := range sidecars {
			if err := move(records+s, failed+s); err != nil {
				return err
			}
		}
		h.reached("aside-wal")
		if err := move(records, failed); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	h.reached("aside")
	for _, s := range sidecars {
		if err := os.Remove(records + s); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// Before a database stands under the usual name again, its journal must be gone for good.
	if err := synced(dir); err != nil {
		return err
	}
	h.reached("cleared")
	partial := records + ".restoring"
	if err := duplicate(copied, partial); err != nil {
		return err
	}
	h.reached("copied")
	if err := publish(partial, records); err != nil {
		return err
	}
	h.reached("placed")
	if err := removeNote(dir); err != nil {
		return err
	}
	h.reached("returned")
	// The broken databases of earlier tries held the same: the last one is enough.
	if earlier, err := filepath.Glob(filepath.Join(dir, copyPrefix+"failed-*")); err == nil {
		for _, path := range earlier {
			if !strings.HasPrefix(path, failed) {
				_ = os.Remove(path)
			}
		}
	}
	return nil
}

// readNote reads a note of a migration; ok is false when there is none.
func readNote(path string) (n pendingNote, ok bool, err error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return n, false, nil
	}
	if err != nil {
		return n, false, err
	}
	if err := json.Unmarshal(content, &n); err != nil || n.Copy == "" || n.Failed == "" ||
		n.Copy != filepath.Base(n.Copy) || n.Failed != filepath.Base(n.Failed) {
		return n, false, fmt.Errorf("%s cannot be read", path)
	}
	return n, true, nil
}

// move renames a file that is there.
func move(from, to string) error {
	err := os.Rename(from, to)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// duplicate writes the content of from to to, so that it survives a crash.
func duplicate(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}

func synced(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
