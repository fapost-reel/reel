package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

func (t *tx) Silence(what string) (nodes.Silence, error) {
	return one(t, func(s scanner) (n nodes.Silence, err error) {
		var since string
		err = s.Scan(&n.What, &since, &n.Looks)
		n.Since = moment(since)
		return n, err
	}, "select what, since, looks from silences where what = ?", what)
}

func (t *tx) PutSilence(n nodes.Silence) error {
	return t.exec("insert into silences (what, since, looks) values (?,?,?) on conflict (what) do update set since = excluded.since, looks = excluded.looks",
		n.What, stamp(n.Since), n.Looks)
}

func (t *tx) DropSilence(what string) error {
	return t.exec("delete from silences where what = ?", what)
}
