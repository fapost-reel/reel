package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

const changeColumns = "id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at"

func scanFileChange(s scanner) (c nodes.FileChange, err error) {
	var keys, at, opened, updated string
	if err = s.Scan(&c.ID, &c.Project, &c.Branch, &c.Base, &c.BaseBranch, &c.Level, &keys, &c.Created, &c.Text, &c.Commit,
		&at, &c.State, &c.Reason, &c.PullURL, &c.PullNumber, &opened, &c.Landed, &updated); err != nil {
		return c, err
	}
	c.At, c.OpenedAt, c.UpdatedAt = moment(at), moment(opened), moment(updated)
	c.Keys, err = decodeList(keys)
	return c, err
}

func (t *tx) FileChange(id string) (nodes.FileChange, error) {
	return one(t, scanFileChange, "select "+changeColumns+" from team_changes where id = ?", id)
}

func (t *tx) FileChanges(project string) ([]nodes.FileChange, error) {
	return list(t, scanFileChange, "select "+changeColumns+" from team_changes where ? in ('', project_id) order by rowid", project)
}

func (t *tx) InsertFileChange(c nodes.FileChange) error {
	return t.exec("insert into team_changes ("+changeColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		c.ID, c.Project, c.Branch, c.Base, c.BaseBranch, c.Level, encodeList(c.Keys), c.Created, c.Text, c.Commit,
		stamp(c.At), c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt))
}

// UpdateFileChange moves where it got: the rest is written once.
func (t *tx) UpdateFileChange(c nodes.FileChange) error {
	return t.update("update team_changes set state = ?, reason = ?, pull_url = ?, pull_number = ?, opened_at = ?, landed = ?, updated_at = ? where id = ?",
		c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt), c.ID)
}
