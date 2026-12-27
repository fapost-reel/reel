package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

func (t *tx) FolderReadings() ([]nodes.FolderReading, error) {
	return list(t, scanReading, "select path, content, at from readings order by rowid")
}

func scanReading(s scanner) (r nodes.FolderReading, err error) {
	var at string
	if err = s.Scan(&r.Path, &r.Content, &at); err != nil {
		return r, err
	}
	r.At = moment(at)
	return r, nil
}

func (t *tx) PutFolderReading(r nodes.FolderReading) error {
	return t.exec("insert into readings (path, content, at) values (?,?,?) on conflict (path) do update set content = excluded.content, at = excluded.at",
		r.Path, r.Content, stamp(r.At))
}

func (t *tx) DropFolderReading(path string) error {
	return t.exec("delete from readings where path = ?", path)
}
