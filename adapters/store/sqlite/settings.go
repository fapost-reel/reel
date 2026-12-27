package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

// The machine is the one row of its table.

func (t *tx) Machine() (nodes.Machine, error) {
	return one(t, func(s scanner) (m nodes.Machine, err error) {
		err = s.Scan(&m.Parallel, &m.NotifyMac, &m.NotifyAutopilot, &m.NotifyManual, &m.Chat, &m.ChatName, &m.NoticesAfter, &m.SharedFolder, &m.Spoken, &m.Documents)
		return m, err
	}, "select parallel, notify_mac, notify_autopilot, notify_manual, telegram_chat, telegram_chat_name, notices_after, shared_folder, spoken_language, documents_language from machine where id = 1")
}

func (t *tx) UpdateMachine(m nodes.Machine) error {
	return t.update("update machine set parallel = ?, notify_mac = ?, notify_autopilot = ?, notify_manual = ?, telegram_chat = ?, telegram_chat_name = ?, notices_after = ?, shared_folder = ?, spoken_language = ?, documents_language = ? where id = 1",
		m.Parallel, m.NotifyMac, m.NotifyAutopilot, m.NotifyManual, m.Chat, m.ChatName, m.NoticesAfter, m.SharedFolder, m.Spoken, m.Documents)
}

// LastStarted goes by the rowid, which is the order of insertion: runs are never deleted.
func (t *tx) LastStarted(project string) (n int64, err error) {
	err = t.on.QueryRowContext(t.ctx, "select coalesce(max(rowid), 0) from runs where project_id = ? and mode <> 'manual'", project).Scan(&n)
	return n, err
}
