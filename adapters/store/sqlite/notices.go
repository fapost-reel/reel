package sqlite

import (
	"strings"

	"github.com/fapost-reel/reel/domain/nodes"
)

const noticeColumns = "event_seq, channel, project_id, task_id, run_id, kind, state, note, at, updated_at"

func scanNotice(s scanner) (n nodes.Notice, err error) {
	var at, updated string
	err = s.Scan(&n.Event, &n.Channel, &n.Project, &n.Task, &n.Run, &n.Kind, &n.State, &n.Note, &at, &updated)
	n.At, n.Updated = moment(at), moment(updated)
	return n, err
}

// InsertNotice does nothing where the event has a message on the channel: the key is what keeps one
// event to one message.
func (t *tx) InsertNotice(n nodes.Notice) error {
	return t.exec("insert into notices ("+noticeColumns+") values (?,?,?,?,?,?,?,?,?,?) on conflict (event_seq, channel) do nothing",
		n.Event, n.Channel, n.Project, n.Task, n.Run, n.Kind, n.State, n.Note, stamp(n.At), stamp(n.Updated))
}

func (t *tx) UpdateNotice(n nodes.Notice) error {
	return t.update("update notices set state = ?, note = ?, updated_at = ? where event_seq = ? and channel = ?",
		n.State, n.Note, stamp(n.Updated), n.Event, n.Channel)
}

func (t *tx) Notices(f nodes.NoticeFilter) ([]nodes.Notice, error) {
	where, args := []string{"1"}, []any{}
	if f.Channel != "" {
		where, args = append(where, "channel = ?"), append(args, f.Channel)
	}
	if len(f.States) > 0 {
		where = append(where, "state in (?"+strings.Repeat(",?", len(f.States)-1)+")")
		for _, s := range f.States {
			args = append(args, s)
		}
	}
	order := "event_seq"
	if f.Newest {
		order += " desc"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	return list(t, scanNotice, "select "+noticeColumns+" from notices where "+strings.Join(where, " and ")+" order by "+order+", channel limit ?", append(args, limit)...)
}
