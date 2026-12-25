// Package sqlite keeps Reel's records in one SQLite database with Laravel for Go's database
// package and plain SQL. It decides no transition; its schema refuses what would damage history.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/db"
	driver "go.laravel.com/db/sqlite"

	"github.com/fapost-reel/reel/domain/nodes"
)

// File is the database's name inside Reel's data directory.
const File = "reel.db"

// DefaultDir is Reel's data directory: one database for every project of the machine.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Application Support", "Reel"), nil
}

// Store is the database. It implements nodes.Store.
type Store struct{ db *db.DB }

// Open opens the database in dir, creating both, and brings its schema up to date. Records of a
// newer build are refused with ErrNewer, a migration that fails is a *MigrationError.
func Open(ctx context.Context, dir string, options ...Option) (*Store, error) {
	var o opening
	for _, set := range options {
		set(&o)
	}
	return open(ctx, dir, append(migrations(), o.more...), hooks{hold: o.hold})
}

// open is Open with the migrations of the build and what a test puts in the way.
func open(ctx context.Context, dir string, list []db.Migration, h hooks) (*Store, error) {
	if !filepath.IsAbs(dir) || strings.Contains(dir, "?") {
		// The driver reads what follows "?" as its options.
		return nil, fmt.Errorf("sqlite: the data directory %q must be an absolute path without \"?\"", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	d, err := upgrade(ctx, dir, list, h)
	if err != nil {
		return nil, err
	}
	return &Store{d}, nil
}

func writer(dir string) (*db.DB, error) {
	// Recursive triggers make "insert or replace" fire the triggers that forbid a delete.
	url := "sqlite://" + filepath.Join(dir, File) + "?_pragma=recursive_triggers(1)"
	return db.Open(db.Config{URL: url}, driver.Driver)
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Write runs fn in one transaction that holds the database's write lock from its start, so what
// fn reads stays true until it ends.
func (s *Store) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return refusal(db.Transaction(s.db.Context(ctx), func(ctx context.Context) error { return fn(&tx{ctx, db.From(ctx)}) }))
}

// Read runs fn on one view of the database, without the write lock: it neither waits for a writer
// nor keeps one waiting. What fn might write is thrown away.
func (s *Store) Read(ctx context.Context, fn func(nodes.Tx) error) (err error) {
	// The driver makes transactions take the write lock at once, a read-only one excepted, which
	// db.Transaction cannot ask for. So the view is opened on the pool.
	view, err := s.db.Pool().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, view.Rollback()) }()
	return fn(&tx{ctx, view})
}

// refusal marks what the schema refused: a constraint or a trigger.
func refusal(err error) error {
	var coded interface{ Code() int }
	const constraint = 19
	if errors.As(err, &coded) && coded.Code()&0xff == constraint {
		return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return err
}

// tx is one transaction: what its statements run on, and their context.
type tx struct {
	ctx context.Context
	on  interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func (t *tx) exec(query string, args ...any) error {
	_, err := t.on.ExecContext(t.ctx, query, args...)
	return refusal(err)
}

// update writes one existing row.
func (t *tx) update(query string, args ...any) error {
	res, err := t.on.ExecContext(t.ctx, query, args...)
	if err != nil {
		return refusal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return nodes.ErrNotFound
}

type scanner interface{ Scan(...any) error }

func list[T any](t *tx, scan func(scanner) (T, error), query string, args ...any) (out []T, err error) {
	rows, err := t.on.QueryContext(t.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func one[T any](t *tx, scan func(scanner) (T, error), query string, args ...any) (T, error) {
	v, err := scan(t.on.QueryRowContext(t.ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return v, nodes.ErrNotFound
	}
	return v, err
}
