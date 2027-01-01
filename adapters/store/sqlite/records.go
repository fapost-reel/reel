package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Times are stored as RFC 3339 text in UTC.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// moment reads a stored time. Only stamp writes the column, so it cannot fail.
func moment(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

const projectColumns = "id, path, autopilot, suspended, failures, account, reach, parallel, checks_wait, depth, access, tracker_consent, scripts_digest, scripts_since, board_digest, board_since, board_leads, conversations, check_place, place_digest, place_consent, tampered, home_tools, disconnected, models, trust"

func scanProject(s scanner) (p nodes.Project, err error) {
	err = s.Scan(&p.ID, &p.Path, &p.Autopilot, &p.Suspended, &p.Failures, &p.Account, &p.Reach, &p.Parallel, &p.ChecksWait, &p.Depth, &p.Access, &p.TrackerConsent, &p.ScriptsDigest, &p.ScriptsSince, &p.BoardDigest, &p.BoardSince, &p.BoardLeads, &p.Conversations,
		&p.CheckPlace, &p.PlaceDigest, &p.PlaceConsent, &p.Tampered, &p.HomeTools, &p.Disconnected, &p.Models, &p.Trust)
	return p, err
}

func (t *tx) Project(id string) (nodes.Project, error) {
	return one(t, scanProject, "select "+projectColumns+" from projects where id = ? and disconnected = 0", id)
}

func (t *tx) Projects() ([]nodes.Project, error) {
	return list(t, scanProject, "select "+projectColumns+" from projects where disconnected = 0 order by rowid")
}

func (t *tx) Disconnected() ([]nodes.Project, error) {
	return list(t, scanProject, "select "+projectColumns+" from projects where disconnected = 1 order by rowid")
}

func (t *tx) InsertProject(p nodes.Project) error {
	return t.exec("insert into projects ("+projectColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", p.ID, p.Path, p.Autopilot, p.Suspended, p.Failures, p.Account, p.Reach, p.Parallel, p.ChecksWait, p.Depth, p.Access, p.TrackerConsent,
		p.ScriptsDigest, p.ScriptsSince, p.BoardDigest, p.BoardSince, p.BoardLeads, p.Conversations,
		p.CheckPlace, p.PlaceDigest, p.PlaceConsent, p.Tampered, p.HomeTools, p.Disconnected, p.Models, p.Trust)
}

func (t *tx) UpdateProject(p nodes.Project) error {
	return t.update("update projects set autopilot = ?, suspended = ?, failures = ?, account = ?, reach = ?, parallel = ?, checks_wait = ?, depth = ?, access = ?, tracker_consent = ?, scripts_digest = ?, scripts_since = ?, board_digest = ?, board_since = ?, board_leads = ?, conversations = ?, check_place = ?, place_digest = ?, place_consent = ?, tampered = ?, home_tools = ?, disconnected = ?, models = ?, trust = ? where id = ?",
		p.Autopilot, p.Suspended, p.Failures, p.Account, p.Reach, p.Parallel, p.ChecksWait, p.Depth, p.Access, p.TrackerConsent, p.ScriptsDigest, p.ScriptsSince, p.BoardDigest, p.BoardSince, p.BoardLeads, p.Conversations,
		p.CheckPlace, p.PlaceDigest, p.PlaceConsent, p.Tampered, p.HomeTools, p.Disconnected, p.Models, p.Trust, p.ID)
}

func scanTask(s scanner) (v nodes.Task, err error) {
	var at string
	err = s.Scan(&v.Project, &v.ID, &at)
	v.CreatedAt = moment(at)
	return v, err
}

func (t *tx) Task(project, id string) (nodes.Task, error) {
	return one(t, scanTask, "select project_id, id, created_at from tasks where project_id = ? and id = ?", project, id)
}

func (t *tx) InsertTask(v nodes.Task) error {
	return t.exec("insert into tasks (project_id, id, created_at) values (?,?,?)", v.Project, v.ID, stamp(v.CreatedAt))
}

const runColumns = "id, project_id, task_id, mode, status, need, reason, class, route, brief, base_commit, tree, previous, created_at, reach, branch, issue, fix, release, own_tree"

func scanRun(s scanner) (r nodes.Run, err error) {
	var route, at string
	err = s.Scan(&r.ID, &r.Project, &r.Task, &r.Mode, &r.Status, &r.Need, &r.Reason, &r.Class, &route, &r.Brief, &r.BaseCommit, &r.Tree, &r.Previous, &at, &r.Reach, &r.Branch, &r.Issue, &r.Fix, &r.Release, &r.OwnTree)
	if err != nil {
		return r, err
	}
	r.CreatedAt = moment(at)
	r.Route, err = decodeRoute(route)
	return r, err
}

func (t *tx) Run(id string) (nodes.Run, error) {
	return one(t, scanRun, "select "+runColumns+" from runs where id = ?", id)
}

func (t *tx) Runs(f nodes.RunFilter) ([]nodes.Run, error) {
	return list(t, scanRun, "select "+runColumns+` from runs
		where (?1 = '' or project_id = ?1) and (?2 = '' or task_id = ?2) and (?3 = '' or status = ?3)
			and (?7 = '' or reach = ?7)
			and (not ?4 or coalesce((select type from events where events.run_id = runs.id and events.type in (?5, ?6, ?8)
				order by seq desc limit 1), ?8) = ?8)
		order by rowid`, f.Project, f.Task, f.Status, f.Unsettled, nodes.PullMerged, nodes.PullLeft, f.Reach, nodes.PullAgain)
}

func (t *tx) InsertRun(r nodes.Run) error {
	return t.exec("insert into runs ("+runColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		r.ID, r.Project, r.Task, r.Mode, r.Status, r.Need, r.Reason, r.Class, encodeRoute(r.Route), r.Brief, r.BaseCommit, r.Tree, r.Previous, stamp(r.CreatedAt), r.Reach, r.Branch, r.Issue, r.Fix, r.Release, r.OwnTree)
}

// UpdateRun writes what may change of a run: who leads it and how far it got.
func (t *tx) UpdateRun(r nodes.Run) error {
	return t.update("update runs set mode = ?, status = ?, need = ?, reason = ? where id = ?", r.Mode, r.Status, r.Need, r.Reason, r.ID)
}

const nodeColumns = "id, run_id, stage, inputs, runtime, provider, model, instruction_version, max_attempts, from_node, status, output, created_at"

func scanNode(s scanner) (n nodes.Node, err error) {
	var inputs, at string
	e := &n.Executor
	err = s.Scan(&n.ID, &n.Run, &n.Stage, &inputs, &e.Runtime, &e.Provider, &e.Model, &n.InstructionVersion, &n.MaxAttempts, &n.From, &n.Status, &n.Output, &at)
	if err != nil {
		return n, err
	}
	n.CreatedAt = moment(at)
	n.Inputs, err = decodeList(inputs)
	return n, err
}

func (t *tx) Node(id string) (nodes.Node, error) {
	return one(t, scanNode, "select "+nodeColumns+" from nodes where id = ?", id)
}

func (t *tx) Nodes(run string) ([]nodes.Node, error) {
	return list(t, scanNode, "select "+nodeColumns+" from nodes where run_id = ? order by rowid", run)
}

func (t *tx) InsertNode(n nodes.Node) error {
	e := n.Executor
	return t.exec("insert into nodes ("+nodeColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		n.ID, n.Run, n.Stage, encodeList(n.Inputs), e.Runtime, e.Provider, e.Model, n.InstructionVersion, n.MaxAttempts, n.From, n.Status, n.Output, stamp(n.CreatedAt))
}

func (t *tx) UpdateNode(n nodes.Node) error {
	return t.update("update nodes set status = ?, output = ?, runtime = ?, provider = ?, model = ? where id = ?",
		n.Status, n.Output, n.Executor.Runtime, n.Executor.Provider, n.Executor.Model, n.ID)
}

const attemptColumns = "id, node_id, number, status, runtime, provider, model, actual_model, runtime_version, tree_hash, failure, message, created_at"

func scanAttempt(s scanner) (a nodes.Attempt, err error) {
	var at string
	e := &a.Requested
	err = s.Scan(&a.ID, &a.Node, &a.Number, &a.Status, &e.Runtime, &e.Provider, &e.Model, &a.Model, &a.RuntimeVersion, &a.TreeHash, &a.Failure.Kind, &a.Failure.Message, &at)
	a.CreatedAt = moment(at)
	return a, err
}

func (t *tx) Attempt(id string) (nodes.Attempt, error) {
	return one(t, scanAttempt, "select "+attemptColumns+" from attempts where id = ?", id)
}

func (t *tx) Attempts(node string) ([]nodes.Attempt, error) {
	return list(t, scanAttempt, "select "+attemptColumns+" from attempts where node_id = ? order by rowid", node)
}

func (t *tx) ActiveAttempts() ([]nodes.Attempt, error) {
	return list(t, scanAttempt, "select "+attemptColumns+" from attempts where status in ('scheduled','running') order by rowid")
}

func (t *tx) UnknownAttempts(project, tree string) ([]nodes.Attempt, error) {
	return list(t, scanAttempt, "select "+attemptColumns+" from attempts where status = 'unknown' and node_id in (select n.id from nodes n join runs r on r.id = n.run_id where r.project_id = ? and r.tree = ?) order by rowid", project, tree)
}

func (t *tx) InsertAttempt(a nodes.Attempt) error {
	e := a.Requested
	return t.exec("insert into attempts ("+attemptColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		a.ID, a.Node, a.Number, a.Status, e.Runtime, e.Provider, e.Model, a.Model, a.RuntimeVersion, a.TreeHash, a.Failure.Kind, a.Failure.Message, stamp(a.CreatedAt))
}

func (t *tx) UpdateAttempt(a nodes.Attempt) error {
	return t.update("update attempts set status = ?, actual_model = ?, runtime_version = ?, tree_hash = ?, failure = ?, message = ? where id = ?",
		a.Status, a.Model, a.RuntimeVersion, a.TreeHash, a.Failure.Kind, a.Failure.Message, a.ID)
}

const artifactColumns = "id, project_id, task_id, kind, schema_version, producer, producer_node, producer_attempt, inputs, digest, size, created_at"

func scanArtifact(s scanner) (a artifacts.Envelope, err error) {
	var inputs, at string
	p := &a.Producer
	err = s.Scan(&a.ID, &a.Project, &a.Task, &a.Kind, &a.SchemaVersion, &p.Actor, &p.Node, &p.Attempt, &inputs, &a.Digest, &a.Size, &at)
	if err != nil {
		return a, err
	}
	if a.SchemaVersion != artifacts.SchemaVersion {
		return a, fmt.Errorf("sqlite: the artifact %s has the unknown schema version %d", a.ID, a.SchemaVersion)
	}
	a.CreatedAt = moment(at)
	a.Inputs, err = decodeList(inputs)
	return a, err
}

func (t *tx) Artifact(id string) (artifacts.Envelope, error) {
	return one(t, scanArtifact, "select "+artifactColumns+" from artifacts where id = ?", id)
}

func (t *tx) Artifacts(project, task string) ([]artifacts.Envelope, error) {
	return list(t, scanArtifact, "select "+artifactColumns+" from artifacts where project_id = ? and task_id = ? order by rowid", project, task)
}

func (t *tx) InsertArtifact(a artifacts.Envelope) error {
	p := a.Producer
	return t.exec("insert into artifacts ("+artifactColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?)",
		a.ID, a.Project, a.Task, a.Kind, a.SchemaVersion, p.Actor, p.Node, p.Attempt, encodeList(a.Inputs), a.Digest, a.Size, stamp(a.CreatedAt))
}

// scopeColumns are the columns every journal record starts with.
const scopeColumns = "project_id, task_id, run_id, node_id, attempt_id"

const eventColumns = scopeColumns + ", type, actor, reason, version, occurred_at, recorded_at, conversation, client"

func scanEvent(s scanner) (e journal.Event, err error) {
	var occurred, recorded string
	var conversation, client sql.NullString
	err = s.Scan(&e.Seq, &e.Project, &e.Task, &e.Run, &e.Node, &e.Attempt, &e.Type, &e.Actor, &e.Reason, &e.Version, &occurred, &recorded, &conversation, &client)
	e.OccurredAt, e.RecordedAt = moment(occurred), moment(recorded)
	e.Conversation, e.Client = conversation.String, client.String
	return e, err
}

func (t *tx) AppendEvent(e journal.Event) error {
	return t.exec("insert into events ("+eventColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		e.Project, e.Task, e.Run, e.Node, e.Attempt, e.Type, e.Actor, e.Reason, e.Version, stamp(e.OccurredAt), stamp(e.RecordedAt),
		orNull(e.Conversation), orNull(e.Client))
}

func (t *tx) Events(after int64, limit int) ([]journal.Event, error) {
	if limit <= 0 {
		limit = -1
	}
	return list(t, scanEvent, "select seq, "+eventColumns+" from events where seq > ? order by seq limit ?", after, limit)
}

func (t *tx) TaskEvents(project, task string) ([]journal.Event, error) {
	return list(t, scanEvent, "select seq, "+eventColumns+" from events where project_id = ? and task_id = ? order by seq", project, task)
}

// orNull keeps an empty text out of a column that says nothing of most rows.
func orNull(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// RunEvents takes the newest events first, so that a limit keeps the end of the journal, and turns
// them back into its order. The index on (run_id, seq) makes the page cost what it returns.
func (t *tx) RunEvents(f nodes.EventFilter) ([]journal.Event, error) {
	where, args := "run_id = ? and seq > ?", []any{f.Run, f.After}
	if f.Every {
		where, args = "run_id <> '' and seq > ?", []any{f.After}
	}
	if f.Before != 0 {
		where, args = where+" and seq < ?", append(args, f.Before)
	}
	if clause, more := typesOf(f.Types); clause != "" {
		where, args = where+" and ("+clause+")", append(args, more...)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	events, err := list(t, scanEvent, "select seq, "+eventColumns+" from events where "+where+" order by seq desc limit ?", append(args, limit)...)
	slices.Reverse(events)
	return events, err
}

func (t *tx) LastEvent() (seq int64, err error) {
	err = t.on.QueryRowContext(t.ctx, "select coalesce(max(seq), 0) from events").Scan(&seq)
	return seq, err
}

const observationColumns = scopeColumns + ", metric, value, unit, source, availability, method_version, occurred_at, recorded_at"

func scanObservation(s scanner) (o journal.Observation, err error) {
	var occurred, recorded string
	err = s.Scan(&o.Seq, &o.Project, &o.Task, &o.Run, &o.Node, &o.Attempt, &o.Metric, &o.Value, &o.Unit, &o.Source, &o.Availability, &o.MethodVersion, &occurred, &recorded)
	o.OccurredAt, o.RecordedAt = moment(occurred), moment(recorded)
	return o, err
}

func (t *tx) AppendObservation(o journal.Observation) error {
	return t.exec("insert into observations ("+observationColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?)",
		o.Project, o.Task, o.Run, o.Node, o.Attempt, o.Metric, o.Value, o.Unit, o.Source, o.Availability, o.MethodVersion, stamp(o.OccurredAt), stamp(o.RecordedAt))
}

func (t *tx) Observations(run string) ([]journal.Observation, error) {
	return list(t, scanObservation, "select seq, "+observationColumns+" from observations where run_id = ? order by seq", run)
}

const checkColumns = scopeColumns + ", profile, check_name, state, reason, seconds, source, availability, method_version, occurred_at, recorded_at"

func scanCheckResult(s scanner) (c journal.CheckResult, err error) {
	var occurred, recorded string
	err = s.Scan(&c.Seq, &c.Project, &c.Task, &c.Run, &c.Node, &c.Attempt, &c.Profile, &c.Check, &c.State, &c.Reason, &c.Seconds,
		&c.Source, &c.Availability, &c.MethodVersion, &occurred, &recorded)
	c.OccurredAt, c.RecordedAt = moment(occurred), moment(recorded)
	return c, err
}

func (t *tx) AppendCheckResult(c journal.CheckResult) error {
	return t.exec("insert into check_results ("+checkColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		c.Project, c.Task, c.Run, c.Node, c.Attempt, c.Profile, c.Check, c.State, c.Reason, c.Seconds, c.Source, c.Availability, c.MethodVersion,
		stamp(c.OccurredAt), stamp(c.RecordedAt))
}

func (t *tx) CheckResults(run string) ([]journal.CheckResult, error) {
	return list(t, scanCheckResult, "select seq, "+checkColumns+" from check_results where run_id = ? order by seq", run)
}

const decisionColumns = scopeColumns + ", kind, question, options, choice, reason, made_by, occurred_at, conversation, client"

func scanDecision(s scanner) (d nodes.Decision, err error) {
	var options, at string
	var conversation, client sql.NullString
	err = s.Scan(&d.Seq, &d.Project, &d.Task, &d.Run, &d.Node, &d.Attempt, &d.Kind, &d.Question, &options, &d.Choice, &d.Reason, &d.By, &at, &conversation, &client)
	if err != nil {
		return d, err
	}
	d.At = moment(at)
	d.Conversation, d.Client = conversation.String, client.String
	d.Options, err = decodeList(options)
	return d, err
}

func (t *tx) AppendDecision(d nodes.Decision) error {
	return t.exec("insert into decisions ("+decisionColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		d.Project, d.Task, d.Run, d.Node, d.Attempt, d.Kind, d.Question, encodeList(d.Options), d.Choice, d.Reason, d.By, stamp(d.At),
		orNull(d.Conversation), orNull(d.Client))
}

func (t *tx) Decisions(run string) ([]nodes.Decision, error) {
	return list(t, scanDecision, "select seq, "+decisionColumns+" from decisions where run_id = ? order by seq", run)
}

const findingColumns = scopeColumns + ", finding, severity, status, place, summary, reason, found_by, round, made_by, occurred_at"

func scanFinding(s scanner) (f nodes.Finding, err error) {
	var at string
	err = s.Scan(&f.Seq, &f.Project, &f.Task, &f.Run, &f.Node, &f.Attempt, &f.ID, &f.Severity, &f.Status, &f.Where, &f.Summary,
		&f.Reason, &f.FoundBy, &f.Round, &f.By, &at)
	f.At = moment(at)
	return f, err
}

func (t *tx) AppendFinding(f nodes.Finding) error {
	return t.exec("insert into findings ("+findingColumns+") values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		f.Project, f.Task, f.Run, f.Node, f.Attempt, f.ID, f.Severity, f.Status, f.Where, f.Summary, f.Reason, f.FoundBy, f.Round, f.By, stamp(f.At))
}

func (t *tx) Findings(project, task string) ([]nodes.Finding, error) {
	return list(t, scanFinding, "select seq, "+findingColumns+" from findings where project_id = ? and (task_id = ? or ? = '') order by seq",
		project, task, task)
}

func (t *tx) Accept(run string, a nodes.Acceptance) error {
	return t.exec("insert into acceptances (run_id, status) values (?,?)", run, a)
}

func (t *tx) Acceptance(run string) (nodes.Acceptance, error) {
	a, err := one(t, func(s scanner) (a nodes.Acceptance, err error) {
		err = s.Scan(&a)
		return a, err
	}, "select status from acceptances where run_id = ?", run)
	if errors.Is(err, nodes.ErrNotFound) {
		return nodes.Pending, nil
	}
	return a, err
}
