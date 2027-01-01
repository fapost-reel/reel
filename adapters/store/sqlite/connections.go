package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

func (t *tx) Connections() ([]nodes.Connection, error) {
	return list(t, scanConnection, "select path, account, at, trust from connections order by rowid")
}

func scanConnection(s scanner) (c nodes.Connection, err error) {
	var at string
	if err = s.Scan(&c.Path, &c.Account, &at, &c.Trust); err != nil {
		return c, err
	}
	c.At = moment(at)
	return c, nil
}

func (t *tx) PutConnection(c nodes.Connection) error {
	return t.exec("insert into connections (path, account, at, trust) values (?,?,?,?) on conflict (path) do update set account = excluded.account, at = excluded.at, trust = excluded.trust",
		c.Path, c.Account, stamp(c.At), c.Trust)
}

func (t *tx) DropConnection(path string) error {
	return t.exec("delete from connections where path = ?", path)
}
