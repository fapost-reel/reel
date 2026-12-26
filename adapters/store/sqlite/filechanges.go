package sqlite

import (
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The table is named after the first kind of change it kept.
const changeColumns = "id, project_id, branch, base, base_branch, level, keys, created, content, commit_hash, created_at, state, reason, pull_url, pull_number, opened_at, landed, updated_at, kind, files, decisions, edits"

func scanFileChange(s scanner) (c nodes.FileChange, err error) {
	var keys, at, opened, updated, files, decisions, edits string
	if err = s.Scan(&c.ID, &c.Project, &c.Branch, &c.Base, &c.BaseBranch, &c.Level, &keys, &c.Created, &c.Text, &c.Commit,
		&at, &c.State, &c.Reason, &c.PullURL, &c.PullNumber, &opened, &c.Landed, &updated, &c.Kind, &files, &decisions, &edits); err != nil {
		return c, err
	}
	c.At, c.OpenedAt, c.UpdatedAt = moment(at), moment(opened), moment(updated)
	if c.Keys, err = decodeList(keys); err != nil {
		return c, err
	}
	if c.Files, err = decodeFiles(files); err != nil {
		return c, err
	}
	if c.Decisions, err = decodeDecisions(decisions); err != nil {
		return c, err
	}
	c.Edits, err = decodeEdits(edits)
	return c, err
}

func (t *tx) FileChange(id string) (nodes.FileChange, error) {
	return one(t, scanFileChange, "select "+changeColumns+" from team_changes where id = ?", id)
}

func (t *tx) FileChanges(project string, kind nodes.ChangeKind) ([]nodes.FileChange, error) {
	return list(t, scanFileChange, "select "+changeColumns+" from team_changes where ? in ('', project_id) and kind = ? order by rowid", project, kind)
}

func (t *tx) InsertFileChange(c nodes.FileChange) error {
	return t.exec("insert into team_changes ("+changeColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		c.ID, c.Project, c.Branch, c.Base, c.BaseBranch, c.Level, encodeList(c.Keys), c.Created, c.Text, c.Commit,
		stamp(c.At), c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt),
		c.Kind, encodeFiles(c.Files), encodeDecisions(c.Decisions), encodeEdits(c.Edits))
}

// UpdateFileChange moves where it got: the rest is written once.
func (t *tx) UpdateFileChange(c nodes.FileChange) error {
	return t.update("update team_changes set state = ?, reason = ?, pull_url = ?, pull_number = ?, opened_at = ?, landed = ?, updated_at = ? where id = ?",
		c.State, c.Reason, c.PullURL, c.PullNumber, stamp(c.OpenedAt), c.Landed, stamp(c.UpdatedAt), c.ID)
}

// The bytes of a file are written in base64: a document need not be UTF-8.
type storedFile struct {
	Path   string `json:"path"`
	Before []byte `json:"before"`
	After  []byte `json:"after"`
}

type storedDecision struct {
	Verdict string `json:"verdict"`
	ID      string `json:"id"`
	Path    string `json:"path"`
	Shown   string `json:"shown"`
	Again   bool   `json:"again,omitempty"`
}

type storedFiles struct {
	Schema int          `json:"schema"`
	Files  []storedFile `json:"files"`
}

type storedDecisions struct {
	Schema    int              `json:"schema"`
	Decisions []storedDecision `json:"decisions"`
}

func encodeFiles(files []nodes.WrittenFile) string {
	out := storedFiles{Schema: storedSchema}
	for _, f := range files {
		out.Files = append(out.Files, storedFile(f))
	}
	return encode(out)
}

// A change of before there were sets holds "", which is no file.
func decodeFiles(column string) (out []nodes.WrittenFile, err error) {
	if column == "" {
		return nil, nil
	}
	var stored storedFiles
	if err := decode(column, &stored); err != nil {
		return nil, err
	}
	for _, f := range stored.Files {
		out = append(out, nodes.WrittenFile(f))
	}
	return out, nil
}

func encodeDecisions(decisions []knowledge.Decision) string {
	out := storedDecisions{Schema: storedSchema}
	for _, d := range decisions {
		out.Decisions = append(out.Decisions, storedDecision{string(d.Verdict), d.ID, d.Path, d.Shown, d.Again})
	}
	return encode(out)
}

func decodeDecisions(column string) (out []knowledge.Decision, err error) {
	if column == "" {
		return nil, nil
	}
	var stored storedDecisions
	if err := decode(column, &stored); err != nil {
		return nil, err
	}
	for _, d := range stored.Decisions {
		out = append(out, knowledge.Decision{Verdict: knowledge.Verdict(d.Verdict), ID: d.ID, Path: d.Path, Shown: d.Shown, Again: d.Again})
	}
	return out, nil
}

type storedEdit struct {
	Spec   string `json:"spec"`
	Handle string `json:"handle"`
	Text   string `json:"text"`
	Phase  int    `json:"phase"`
	Action string `json:"action"`
	Task   string `json:"task"`
}

type storedEdits struct {
	Schema int          `json:"schema"`
	Edits  []storedEdit `json:"edits"`
}

func encodeEdits(edits []nodes.RoadmapEdit) string {
	out := storedEdits{Schema: storedSchema}
	for _, e := range edits {
		out.Edits = append(out.Edits, storedEdit(e))
	}
	return encode(out)
}

// A change of before there were sets of roadmap edits holds "", which is none.
func decodeEdits(column string) (out []nodes.RoadmapEdit, err error) {
	if column == "" {
		return nil, nil
	}
	var stored storedEdits
	if err := decode(column, &stored); err != nil {
		return nil, err
	}
	for _, e := range stored.Edits {
		out = append(out, nodes.RoadmapEdit(e))
	}
	return out, nil
}
