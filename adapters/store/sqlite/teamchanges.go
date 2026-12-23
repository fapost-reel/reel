package sqlite

import "github.com/fapost-reel/reel/domain/nodes"

const teamColumns = "id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at"

func scanTeamChange(s scanner) (c nodes.TeamChange, err error) {
	var keys, at, opened, updated string
	if err = s.Scan(&c.ID, &c.Project, &c.Branch, &c.Base, &c.BaseBranch, &c.Level, &keys, &c.Created, &c.Text, &c.Commit,
		&at, &c.State, &c.Reason, &c.PullURL, &c.PullNumber, &opened, &c.Landed, &updated); err != nil {
		return c, err
	}
	c.At, c.OpenedAt, c.UpdatedAt = moment(at), moment(opened), moment(updated)
	c.Keys, err = decodeList(keys)
	return c, err
}

func (t *tx) TeamChange(id string) (nodes.TeamChange, error) {
	return one(t, scanTeamChange, "select "+teamColumns+" from team_changes where id = ?", id)
}

func (t *tx) TeamChanges(project string) ([]nodes.TeamChange, error) {
	return list(t, scanTeamChange, "select "+teamColumns+" from team_changes where ? in ('', project_id) order by rowid", project)
}

func (t *tx) InsertTeamChange(c nodes.TeamChange) error {
	return t.exec("insert into team_changes ("+teamColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		c.ID, c.Project, c.Branch, c.Base, c.BaseBranch, c.Level, encodeList(c.Keys), c.Created, c.Text, c.Commit,
		stamp(c.At), c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt))
}

// UpdateTeamChange moves where it got: the rest is written once.
func (t *tx) UpdateTeamChange(c nodes.TeamChange) error {
	return t.update("update team_changes set state = ?, reason = ?, pull_url = ?, pull_number = ?, opened_at = ?, landed = ?, updated_at = ? where id = ?",
		c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt), c.ID)
}
