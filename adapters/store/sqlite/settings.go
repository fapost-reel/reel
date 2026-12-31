package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

// The machine is the one row of its table.

func (t *tx) Machine() (nodes.Machine, error) {
	return one(t, func(s scanner) (m nodes.Machine, err error) {
		var trackers, shown string
		err = s.Scan(&m.Parallel, &m.NotifyMac, &m.NotifyAutopilot, &m.NotifyManual, &m.Chat, &m.ChatName, &m.NoticesAfter, &m.SharedFolder, &m.Spoken, &m.Documents, &trackers, &shown)
		if err != nil {
			return m, err
		}
		m.DesktopShown = moment(shown)
		m.Trackers, err = decodeTrackers(trackers)
		return m, err
	}, "select parallel, notify_mac, notify_autopilot, notify_manual, telegram_chat, telegram_chat_name, notices_after, shared_folder, spoken_language, documents_language, trackers, desktop_shown_at from machine where id = 1")
}

func (t *tx) UpdateMachine(m nodes.Machine) error {
	// Never is kept as "", which the zero time written out is not.
	var shown string
	if !m.DesktopShown.IsZero() {
		shown = stamp(m.DesktopShown)
	}
	return t.update("update machine set parallel = ?, notify_mac = ?, notify_autopilot = ?, notify_manual = ?, telegram_chat = ?, telegram_chat_name = ?, notices_after = ?, shared_folder = ?, spoken_language = ?, documents_language = ?, trackers = ?, desktop_shown_at = ? where id = 1",
		m.Parallel, m.NotifyMac, m.NotifyAutopilot, m.NotifyManual, m.Chat, m.ChatName, m.NoticesAfter, m.SharedFolder, m.Spoken, m.Documents, encodeTrackers(m.Trackers), shown)
}

// LastStarted goes by the rowid, which is the order of insertion: runs are never deleted.
func (t *tx) LastStarted(project string) (n int64, err error) {
	err = t.on.QueryRowContext(t.ctx, "select coalesce(max(rowid), 0) from runs where project_id = ? and mode <> 'manual'", project).Scan(&n)
	return n, err
}
