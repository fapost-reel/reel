package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

func (t *tx) FolderPlaces() ([]nodes.FolderPlace, error) {
	return list(t, scanPlace, "select path, content from tracker_places order by rowid")
}

func scanPlace(s scanner) (p nodes.FolderPlace, err error) {
	err = s.Scan(&p.Path, &p.Content)
	return p, err
}

func (t *tx) PutFolderPlace(p nodes.FolderPlace) error {
	return t.exec("insert into tracker_places (path, content) values (?,?) on conflict (path) do update set content = excluded.content", p.Path, p.Content)
}

func (t *tx) DropFolderPlace(path string) error {
	return t.exec("delete from tracker_places where path = ?", path)
}
