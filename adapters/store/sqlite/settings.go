package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

// The machine is the one row of its table.

func (t *tx) Machine() (nodes.Machine, error) {
	return one(t, func(s scanner) (m nodes.Machine, err error) {
		err = s.Scan(&m.Parallel)
		return m, err
	}, "select parallel from machine where id = 1")
}

func (t *tx) UpdateMachine(m nodes.Machine) error {
	return t.update("update machine set parallel = ? where id = 1", m.Parallel)
}

// LastStarted goes by the rowid, which is the order of insertion: runs are never deleted.
func (t *tx) LastStarted(project string) (n int64, err error) {
	err = t.on.QueryRowContext(t.ctx, "select coalesce(max(rowid), 0) from runs where project_id = ? and mode <> 'manual'", project).Scan(&n)
	return n, err
}
