// Package nodestest holds what tests of the domain keep records in: a store, the contents and the
// task folders, all in memory. Product code does not import it.
package nodestest

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
)

// Memory is a store: a Write works on a copy that replaces the records only when it succeeds. It
// has none of the guards of a real store, so what passes here passes by the rules alone.
type Memory struct {
	mu sync.Mutex
	records
}

type records struct {
	projects     []nodes.Project
	tasks        []nodes.Task
	runs         []nodes.Run
	nodes        []nodes.Node
	attempts     []nodes.Attempt
	artifacts    []artifacts.Envelope
	events       []journal.Event
	observations []journal.Observation
	checks       []journal.CheckResult
	decisions    []nodes.Decision
	accepted     map[string]nodes.Acceptance
	machine      nodes.Machine
	team         []nodes.FileChange
	findings     []nodes.Finding
	notices      []nodes.Notice
	proposals    []nodes.Proposal
	connections  []nodes.Connection
	readings     []nodes.FolderReading
	places       []nodes.FolderPlace
	silences     map[string]nodes.Silence
}

func (m *Memory) Write(_ context.Context, fn func(nodes.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.records
	next.projects, next.tasks, next.runs = slices.Clone(m.projects), slices.Clone(m.tasks), slices.Clone(m.runs)
	next.nodes, next.attempts, next.artifacts = slices.Clone(m.nodes), slices.Clone(m.attempts), slices.Clone(m.artifacts)
	next.team, next.findings = slices.Clone(m.team), slices.Clone(m.findings)
	next.checks = slices.Clone(m.checks)
	next.notices = slices.Clone(m.notices)
	next.proposals = slices.Clone(m.proposals)
	next.connections = slices.Clone(m.connections)
	next.readings = slices.Clone(m.readings)
	next.places = slices.Clone(m.places)
	next.silences = map[string]nodes.Silence{}
	maps.Copy(next.silences, m.silences)
	next.events, next.observations, next.decisions = slices.Clone(m.events), slices.Clone(m.observations), slices.Clone(m.decisions)
	next.accepted = map[string]nodes.Acceptance{}
	for k, v := range m.accepted {
		next.accepted[k] = v
	}
	if err := fn(&next); err != nil {
		return err
	}
	m.records = next
	return nil
}

func (m *Memory) Read(_ context.Context, fn func(nodes.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(&m.records)
}

func find[T any](list []T, match func(T) bool) (T, error) {
	if i := slices.IndexFunc(list, match); i >= 0 {
		return list[i], nil
	}
	var none T
	return none, nodes.ErrNotFound
}

func replace[T any](list []T, v T, match func(T) bool) error {
	i := slices.IndexFunc(list, match)
	if i < 0 {
		return nodes.ErrNotFound
	}
	list[i] = v
	return nil
}

func keep[T any](list []T, match func(T) bool) []T {
	var out []T
	for _, v := range list {
		if match(v) {
			out = append(out, v)
		}
	}
	return out
}

func (r *records) Connections() ([]nodes.Connection, error) {
	return slices.Clone(r.connections), nil
}

// PutConnection keeps one of a path, as the real store's key does.
func (r *records) PutConnection(c nodes.Connection) error {
	if replace(r.connections, c, func(x nodes.Connection) bool { return x.Path == c.Path }) != nil {
		r.connections = append(r.connections, c)
	}
	return nil
}

func (r *records) DropConnection(path string) error {
	r.connections = slices.DeleteFunc(r.connections, func(c nodes.Connection) bool { return c.Path == path })
	return nil
}

func (r *records) Silence(what string) (nodes.Silence, error) {
	s, found := r.silences[what]
	if !found {
		return s, nodes.ErrNotFound
	}
	return s, nil
}

func (r *records) PutSilence(s nodes.Silence) error { r.silences[s.What] = s; return nil }

func (r *records) DropSilence(what string) error { delete(r.silences, what); return nil }

func (r *records) FolderReadings() ([]nodes.FolderReading, error) {
	return slices.Clone(r.readings), nil
}

// PutFolderReading keeps one of a path, as the real store's key does.
func (r *records) PutFolderReading(n nodes.FolderReading) error {
	if replace(r.readings, n, func(x nodes.FolderReading) bool { return x.Path == n.Path }) != nil {
		r.readings = append(r.readings, n)
	}
	return nil
}

func (r *records) DropFolderReading(path string) error {
	r.readings = slices.DeleteFunc(r.readings, func(n nodes.FolderReading) bool { return n.Path == path })
	return nil
}

func (r *records) FolderPlaces() ([]nodes.FolderPlace, error) { return slices.Clone(r.places), nil }

// PutFolderPlace keeps one of a path, as the real store's key does.
func (r *records) PutFolderPlace(n nodes.FolderPlace) error {
	if replace(r.places, n, func(x nodes.FolderPlace) bool { return x.Path == n.Path }) != nil {
		r.places = append(r.places, n)
	}
	return nil
}

func (r *records) DropFolderPlace(path string) error {
	r.places = slices.DeleteFunc(r.places, func(n nodes.FolderPlace) bool { return n.Path == path })
	return nil
}

func (r *records) Project(id string) (nodes.Project, error) {
	return find(r.projects, func(p nodes.Project) bool { return p.ID == id && !p.Disconnected })
}
func (r *records) Projects() ([]nodes.Project, error) {
	return keep(r.projects, func(p nodes.Project) bool { return !p.Disconnected }), nil
}
func (r *records) Disconnected() ([]nodes.Project, error) {
	return keep(r.projects, func(p nodes.Project) bool { return p.Disconnected }), nil
}
func (r *records) InsertProject(p nodes.Project) error {
	r.projects = append(r.projects, p)
	return nil
}
func (r *records) UpdateProject(p nodes.Project) error {
	return replace(r.projects, p, func(x nodes.Project) bool { return x.ID == p.ID })
}
func (r *records) Task(project, id string) (nodes.Task, error) {
	return find(r.tasks, func(t nodes.Task) bool { return t.Project == project && t.ID == id })
}
func (r *records) InsertTask(t nodes.Task) error { r.tasks = append(r.tasks, t); return nil }
func (r *records) Run(id string) (nodes.Run, error) {
	return find(r.runs, func(x nodes.Run) bool { return x.ID == id })
}
func (r *records) Runs(f nodes.RunFilter) ([]nodes.Run, error) {
	return keep(r.runs, func(x nodes.Run) bool {
		return (f.Project == "" || x.Project == f.Project) && (f.Task == "" || x.Task == f.Task) && (f.Status == "" || x.Status == f.Status) && (f.Reach == "" || x.Reach == f.Reach) &&
			(!f.Unsettled || !r.settled(x.ID))
	}), nil
}

// settled reports whether the wait for the merge of a run has ended.
func (r *records) settled(run string) bool {
	for _, e := range slices.Backward(r.events) {
		if e.Run == run && (e.Type == nodes.PullMerged || e.Type == nodes.PullLeft || e.Type == nodes.PullAgain) {
			return e.Type != nodes.PullAgain
		}
	}
	return false
}
func (r *records) InsertRun(x nodes.Run) error { r.runs = append(r.runs, x); return nil }
func (r *records) UpdateRun(x nodes.Run) error {
	return replace(r.runs, x, func(y nodes.Run) bool { return y.ID == x.ID })
}
func (r *records) Node(id string) (nodes.Node, error) {
	return find(r.nodes, func(n nodes.Node) bool { return n.ID == id })
}
func (r *records) Nodes(run string) ([]nodes.Node, error) {
	return keep(r.nodes, func(n nodes.Node) bool { return n.Run == run }), nil
}
func (r *records) InsertNode(n nodes.Node) error { r.nodes = append(r.nodes, n); return nil }
func (r *records) UpdateNode(n nodes.Node) error {
	return replace(r.nodes, n, func(x nodes.Node) bool { return x.ID == n.ID })
}
func (r *records) Attempt(id string) (nodes.Attempt, error) {
	return find(r.attempts, func(a nodes.Attempt) bool { return a.ID == id })
}
func (r *records) Attempts(node string) ([]nodes.Attempt, error) {
	return keep(r.attempts, func(a nodes.Attempt) bool { return a.Node == node }), nil
}
func (r *records) ActiveAttempts() ([]nodes.Attempt, error) {
	return keep(r.attempts, func(a nodes.Attempt) bool { return !a.Status.Finished() }), nil
}
func (r *records) UnknownAttempts(project, tree string) ([]nodes.Attempt, error) {
	return keep(r.attempts, func(a nodes.Attempt) bool {
		n, err := r.Node(a.Node)
		if err != nil || a.Status != nodes.AttemptUnknown {
			return false
		}
		of, err := r.Run(n.Run)
		return err == nil && of.Project == project && of.Tree == tree
	}), nil
}
func (r *records) InsertAttempt(a nodes.Attempt) error {
	r.attempts = append(r.attempts, a)
	return nil
}
func (r *records) UpdateAttempt(a nodes.Attempt) error {
	return replace(r.attempts, a, func(x nodes.Attempt) bool { return x.ID == a.ID })
}
func (r *records) Artifact(id string) (artifacts.Envelope, error) {
	return find(r.artifacts, func(a artifacts.Envelope) bool { return a.ID == id })
}
func (r *records) Artifacts(project, task string) ([]artifacts.Envelope, error) {
	return keep(r.artifacts, func(a artifacts.Envelope) bool { return a.Project == project && a.Task == task }), nil
}
func (r *records) InsertArtifact(a artifacts.Envelope) error {
	r.artifacts = append(r.artifacts, a)
	return nil
}
func (r *records) AppendEvent(e journal.Event) error {
	e.Seq = int64(len(r.events) + 1)
	r.events = append(r.events, e)
	return nil
}
func (r *records) Events(after int64, limit int) ([]journal.Event, error) {
	out := keep(r.events, func(e journal.Event) bool { return e.Seq > after })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func (r *records) TaskEvents(project, task string) (out []journal.Event, err error) {
	all, err := r.Events(0, 0)
	for _, e := range all {
		if e.Project == project && e.Task == task {
			out = append(out, e)
		}
	}
	return out, err
}

func (r *records) RunEvents(f nodes.EventFilter) ([]journal.Event, error) {
	out := keep(r.events, func(e journal.Event) bool {
		typed := len(f.Types) == 0 || slices.ContainsFunc(f.Types, func(t string) bool {
			return e.Type == t || strings.HasSuffix(t, ".") && strings.HasPrefix(e.Type, t)
		})
		return (e.Run == f.Run && !f.Every || f.Every && e.Run != "") && typed && e.Seq > f.After && (f.Before == 0 || e.Seq < f.Before)
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[len(out)-f.Limit:]
	}
	return out, nil
}
func (r *records) LastEvent() (int64, error) { return int64(len(r.events)), nil }
func (r *records) AppendObservation(o journal.Observation) error {
	o.Seq = int64(len(r.observations) + 1)
	r.observations = append(r.observations, o)
	return nil
}
func (r *records) Observations(run string) ([]journal.Observation, error) {
	return keep(r.observations, func(o journal.Observation) bool { return o.Run == run }), nil
}
func (r *records) AppendCheckResult(c journal.CheckResult) error {
	if err := c.Validate(); err != nil {
		return err
	}
	c.Seq = int64(len(r.checks) + 1)
	r.checks = append(r.checks, c)
	return nil
}
func (r *records) CheckResults(run string) ([]journal.CheckResult, error) {
	return keep(r.checks, func(c journal.CheckResult) bool { return c.Run == run }), nil
}
func (r *records) AppendDecision(d nodes.Decision) error {
	d.Seq = int64(len(r.decisions) + 1)
	r.decisions = append(r.decisions, d)
	return nil
}
func (r *records) Decisions(run string) ([]nodes.Decision, error) {
	return keep(r.decisions, func(d nodes.Decision) bool { return d.Run == run }), nil
}
func (r *records) AppendFinding(f nodes.Finding) error {
	if err := f.Validate(); err != nil {
		return err
	}
	f.Seq = int64(len(r.findings) + 1)
	r.findings = append(r.findings, f)
	return nil
}
func (r *records) Findings(project, task string) ([]nodes.Finding, error) {
	return keep(r.findings, func(f nodes.Finding) bool { return f.Project == project && (task == "" || f.Task == task) }), nil
}
func (r *records) Accept(run string, a nodes.Acceptance) error {
	if _, done := r.accepted[run]; done {
		return nodes.ErrRefused
	}
	r.accepted[run] = a
	return nil
}
func (r *records) Acceptance(run string) (nodes.Acceptance, error) {
	if a, ok := r.accepted[run]; ok {
		return a, nil
	}
	return nodes.Pending, nil
}

func (r *records) Machine() (nodes.Machine, error) {
	if r.machine.Parallel == 0 {
		return nodes.Machine{Parallel: settings.DefaultMachineParallel, NotifyMac: true, NotifyAutopilot: true}, nil
	}
	return r.machine, nil
}

func (r *records) UpdateMachine(m nodes.Machine) error {
	r.machine = m
	return nil
}

func sameNotice(a nodes.Notice) func(nodes.Notice) bool {
	return func(b nodes.Notice) bool { return a.Event == b.Event && a.Channel == b.Channel }
}

func (r *records) InsertNotice(n nodes.Notice) error {
	if !slices.ContainsFunc(r.notices, sameNotice(n)) {
		r.notices = append(r.notices, n)
	}
	return nil
}

// UpdateNotice refuses what the real store's triggers refuse.
func (r *records) UpdateNotice(n nodes.Notice) error {
	i := slices.IndexFunc(r.notices, sameNotice(n))
	if i < 0 {
		return nodes.ErrNotFound
	}
	from := r.notices[i].State
	ended := from != nodes.NoticeDue && from != nodes.NoticeSending
	after := n.State == nodes.NoticeSent || n.State == nodes.NoticeFailed || n.State == nodes.NoticeUnknown
	if ended || n.State == nodes.NoticeDue && from != nodes.NoticeDue || after && from != nodes.NoticeSending {
		return nodes.ErrRefused
	}
	r.notices[i] = n
	return nil
}

func (r *records) Notices(f nodes.NoticeFilter) ([]nodes.Notice, error) {
	out := keep(r.notices, func(n nodes.Notice) bool {
		return (f.Channel == "" || n.Channel == f.Channel) && (len(f.States) == 0 || slices.Contains(f.States, n.State))
	})
	slices.SortStableFunc(out, func(a, b nodes.Notice) int {
		if f.Newest {
			a, b = b, a
		}
		return int(a.Event - b.Event)
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func (r *records) LastStarted(project string) (int64, error) {
	for i := len(r.runs) - 1; i >= 0; i-- {
		if r.runs[i].Project == project && r.runs[i].Mode.Autopilot() {
			return int64(i + 1), nil
		}
	}
	return 0, nil
}

func (r *records) FileChange(id string) (nodes.FileChange, error) {
	return find(r.team, func(c nodes.FileChange) bool { return c.ID == id })
}

func (r *records) FileChanges(project string, kind nodes.ChangeKind) (out []nodes.FileChange, err error) {
	for _, c := range r.team {
		if (project == "" || c.Project == project) && c.Kind == kind {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *records) InsertFileChange(c nodes.FileChange) error {
	for _, o := range r.team {
		if o.Project == c.Project && o.Kind == c.Kind && o.State.UnderWay() && c.State.UnderWay() {
			return nodes.ErrRefused
		}
	}
	r.team = append(r.team, c)
	return nil
}

func (r *records) UpdateFileChange(c nodes.FileChange) error {
	// As the database: where it got is moved, the rest is written once.
	was, err := r.FileChange(c.ID)
	if err != nil {
		return err
	}
	was.State, was.Reason, was.Landed, was.UpdatedAt = c.State, c.Reason, c.Landed, c.UpdatedAt
	was.PullURL, was.PullNumber, was.OpenedAt = c.PullURL, c.PullNumber, c.OpenedAt
	return replace(r.team, was, func(o nodes.FileChange) bool { return o.ID == c.ID })
}

func (r *records) AddProposal(p nodes.Proposal) (int64, error) {
	p.ID = int64(len(r.proposals) + 1)
	r.proposals = append(r.proposals, p)
	return p.ID, nil
}

func (r *records) Proposal(id int64) (nodes.Proposal, error) {
	return find(r.proposals, func(p nodes.Proposal) bool { return p.ID == id })
}

func (r *records) Proposals(f nodes.ProposalFilter) ([]nodes.Proposal, error) {
	out := keep(r.proposals, func(p nodes.Proposal) bool {
		return (f.Project == "" || p.Project == f.Project) &&
			(!f.Open || p.State == nodes.ProposalOpen) && (!f.Settled || p.State != nodes.ProposalOpen)
	})
	if f.Settled {
		slices.SortStableFunc(out, func(a, b nodes.Proposal) int {
			if d := b.SettledAt.Compare(a.SettledAt); d != 0 {
				return d
			}
			return int(b.ID - a.ID)
		})
		if f.Limit > 0 && len(out) > f.Limit {
			out = out[:f.Limit]
		}
	}
	return out, nil
}

func (r *records) SettleProposal(id int64, state nodes.ProposalState, outcome string, by journal.Actor, at time.Time) error {
	i := slices.IndexFunc(r.proposals, func(p nodes.Proposal) bool { return p.ID == id })
	if i < 0 {
		return nodes.ErrNotFound
	}
	p := r.proposals[i]
	if p.State != nodes.ProposalOpen {
		return nodes.ErrRefused
	}
	p.State, p.Outcome, p.SettledBy, p.SettledAt = state, outcome, by, at
	r.proposals[i] = p
	return nil
}
