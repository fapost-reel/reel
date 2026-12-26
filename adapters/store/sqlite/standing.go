package sqlite

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Standing is what the records say of a project to a program that is not the daemon.
type Standing struct {
	Path, Autopilot string
	// Held says that git is held off the project until a person has looked at what a check changed.
	Held bool
	// Unfinished are the tasks with a run that has not ended.
	Unfinished []string
}

// Standings reads the projects of the records in dir beside a daemon that may be at work, and writes
// nothing. A folder without records has none. Records it cannot read, those of an older build among
// them, are an error: the caller would take a project for free that is not.
func Standings(ctx context.Context, dir string) (all []Standing, err error) {
	path := filepath.Join(dir, File)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	d, err := readOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	rows, err := d.QueryContext(ctx, `select p.id, p.path, p.autopilot, p.tampered <> '', coalesce(r.task_id, '')
		from projects p left join runs r on r.project_id = p.id and r.status in ('running', 'waiting', 'ready')
		order by p.rowid, r.rowid`)
	if err != nil {
		return nil, fmt.Errorf("the records in %s cannot be read: %w", dir, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	last := ""
	for rows.Next() {
		var id, task string
		var s Standing
		if err := rows.Scan(&id, &s.Path, &s.Autopilot, &s.Held, &task); err != nil {
			return nil, err
		}
		if id != last {
			all, last = append(all, s), id
		}
		if task != "" {
			one := &all[len(all)-1]
			one.Unfinished = append(one.Unfinished, task)
		}
	}
	return all, rows.Err()
}
