package nodes

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// ProposalKind says what an agent proposes a person to press. The list is closed: there is none
// for what only the run's own page decides, such as a gate or a class.
type ProposalKind string

const (
	ProposeAnswer    ProposalKind = "answer"
	ProposeCancel    ProposalKind = "cancel_run"
	ProposeSend      ProposalKind = "send"
	ProposeMerge     ProposalKind = "merge"
	ProposeCloseTask ProposalKind = "close_task"
	ProposeAutopilot ProposalKind = "autopilot"
	ProposeSpec      ProposalKind = "spec_edit"
)

// ProposalKinds are every kind there is.
var ProposalKinds = []ProposalKind{ProposeAnswer, ProposeCancel, ProposeSend, ProposeMerge, ProposeCloseTask, ProposeAutopilot, ProposeSpec}

// OfRun reports whether a proposal of the kind is about a run.
func (k ProposalKind) OfRun() bool {
	return k == ProposeAnswer || k == ProposeCancel || k == ProposeSend || k == ProposeMerge
}

// ProposalState is open until it is settled, once.
type ProposalState string

const (
	ProposalOpen     ProposalState = "open"
	ProposalTaken    ProposalState = "taken"
	ProposalDeclined ProposalState = "declined"
	ProposalRefused  ProposalState = "refused"
	ProposalReplaced ProposalState = "replaced"
)

// Proposal is a record and nothing else: it changes no run, task, queue or switch until a person
// presses on it.
type Proposal struct {
	ID int64
	// Run is that of the kinds about a run, Task that of the run or of close_task; a proposal of the
	// autopilot has neither.
	Project, Run, Task string
	Kind               ProposalKind
	// Seen names the state it was made for, which a press is compared with: StopMark of the run for
	// answer, cancel_run and send, the commit for merge, the task's newest run for close_task, the
	// switch's position for autopilot.
	Seen   string
	Body   ProposalBody
	Reason string
	// Conversation and Client are the agent's.
	Conversation, Client string
	MadeAt               time.Time
	State                ProposalState
	// Outcome is "as proposed", "edited", why it was refused or the number of the one that replaced it.
	Outcome   string
	SettledBy journal.Actor
	SettledAt time.Time
}

// ProposalBody is what the press carries with it beside the target.
type ProposalBody struct {
	Answers  []artifacts.Answer `json:"answers,omitempty"`
	Position Switch             `json:"position,omitempty"`
	// Spec is the draft of an edit of a specification.
	Spec *SpecDraft `json:"spec,omitempty"`
}

// specID is the specification of a draft, "" for a proposal of another kind.
func (b ProposalBody) specID() string {
	if b.Spec == nil {
		return ""
	}
	return b.Spec.ID
}

// ProposalFilter selects the proposals of a project. Open and Settled select by state, neither
// selects all. Settled ones come newest settled first, at most Limit of them; 0 means all. Every
// other list comes in the order of insertion.
type ProposalFilter struct {
	Project       string
	Open, Settled bool
	Limit         int
}

const (
	proposalMade   = "proposal.made"
	proposalPrefix = "proposal."
)

// ByAgent reports whether ctx carries an agent's action, for what refuses one before it begins.
func ByAgent(ctx context.Context) bool { return byAgent(ctx) }

// StoppedAt is where a run waits: its last node and the number of the event by which it began to
// wait, or nothing when it does not wait.
func StoppedAt(tx Tx, run Run) (node string, stop int64, err error) {
	if run.Status != RunWaiting {
		return "", 0, nil
	}
	made, err := tx.Nodes(run.ID)
	if err != nil || len(made) == 0 {
		return "", 0, err
	}
	events, err := tx.RunEvents(EventFilter{Run: run.ID, Types: []string{"run." + string(RunWaiting)}, Limit: 1})
	if err != nil || len(events) == 0 {
		return "", 0, err
	}
	return made[len(made)-1].ID, events[len(events)-1].Seq, nil
}

// StopMark is a stop as a proposal keeps it.
func StopMark(node string, stop int64) string { return node + ":" + strconv.FormatInt(stop, 10) }

func proposalScope(p Proposal) journal.Scope {
	return journal.Scope{Project: p.Project, Task: p.Task, Run: p.Run}
}

// Propose writes what an agent proposes. An open proposal of the same kind for the same run, task
// or project is replaced by it, so that a draft revised in conversation takes the old one's place.
// Whether what is proposed may be done now is the caller's to ask (adapters/delivery/acts).
func (e *Engine) Propose(ctx context.Context, p Proposal) (Proposal, error) {
	if !byAgent(ctx) {
		return p, fmt.Errorf("%w: only an agent proposes; a person presses what they mean to do", ErrRefused)
	}
	p.Reason = oneLine(p.Reason)
	if strings.TrimSpace(p.Reason) == "" {
		return p, fmt.Errorf("%w: say why it is proposed", ErrRefused)
	}
	switch {
	case !slices.Contains(ProposalKinds, p.Kind):
		return p, fmt.Errorf("%w: there is no proposal %q", ErrRefused, p.Kind)
	case p.Kind.OfRun() && p.Run == "":
		return p, fmt.Errorf("%w: name the run", ErrRefused)
	case p.Kind == ProposeCloseTask && p.Task == "":
		return p, fmt.Errorf("%w: name the task", ErrRefused)
	case p.Kind == ProposeSpec && (p.Body.specID() == "" || len(p.Body.Spec.Files) == 0):
		return p, fmt.Errorf("%w: an edit of a specification names it and the files it changes", ErrRefused)
	case p.Kind == ProposeAutopilot && p.Body.Position != Stops && p.Body.Position != Free:
		return p, fmt.Errorf("%w: the autopilot is switched on with stops or without", ErrRefused)
	}
	switch {
	case p.Kind.OfRun():
		p.Task = ""
	case p.Kind == ProposeCloseTask:
		p.Run = ""
	default:
		p.Run, p.Task = "", ""
	}
	err := e.write(ctx, journal.Person, func(c *change) error {
		if _, err := c.Project(p.Project); err != nil {
			return err
		}
		if p.Kind.OfRun() {
			r, err := c.Run(p.Run)
			if err != nil {
				return err
			}
			if r.Project != p.Project {
				return ErrNotFound
			}
			p.Task = r.Task
		}
		who := whoOf(c.ctx)
		p.Conversation, p.Client, p.MadeAt = who.Conversation, who.Client, c.now
		p.State, p.Outcome, p.SettledBy, p.SettledAt = ProposalOpen, "", "", time.Time{}
		open, err := c.Proposals(ProposalFilter{Project: p.Project, Open: true})
		if err != nil {
			return err
		}
		if p.ID, err = c.AddProposal(p); err != nil {
			return err
		}
		for _, old := range open {
			// Of one kind, the run, the task or the specification names the target; the autopilot's is the
			// project's.
			if old.Kind != p.Kind || old.Run != p.Run || old.Task != p.Task || old.Body.specID() != p.Body.specID() {
				continue
			}
			if err := c.settleProposal(old, ProposalReplaced, strconv.FormatInt(p.ID, 10)); err != nil {
				return err
			}
		}
		return c.event(proposalScope(p), proposalMade, string(p.Kind)+": "+p.Reason)
	})
	return p, err
}

func (c *change) settleProposal(p Proposal, state ProposalState, outcome string) error {
	if err := c.Tx.SettleProposal(p.ID, state, outcome, c.by, c.now); err != nil {
		return err
	}
	return c.event(proposalScope(p), proposalPrefix+string(state), outcome)
}

// SettleProposal ends an open proposal: taken or declined by a person, which no agent may say, or
// refused by Reel because the state it was made for has passed, with that as the outcome.
func (e *Engine) SettleProposal(ctx context.Context, id int64, state ProposalState, outcome string) error {
	by := journal.Person
	switch state {
	case ProposalRefused:
		by = journal.Reel
	case ProposalTaken, ProposalDeclined:
		if byAgent(ctx) {
			return fmt.Errorf("%w: only a person decides a proposal, on Reel's page", ErrRefused)
		}
	default:
		return fmt.Errorf("%w: a proposal is not settled as %q", ErrRefused, state)
	}
	return e.write(ctx, by, func(c *change) error {
		p, err := c.Proposal(id)
		if err != nil {
			return err
		}
		if p.State != ProposalOpen {
			return fmt.Errorf("%w: it was decided already", ErrRefused)
		}
		return c.settleProposal(p, state, outcome)
	})
}

// Why the state a proposal was made for has passed, as the person is told.
const (
	runMoved       = "The run has moved on since the agent proposed this."
	runEnded       = "The run has finished."
	mergeMoved     = "The merge question was answered or is about another commit."
	TaskMoved      = "The task left the queue or a run of it started."
	autopilotMoved = "The autopilot was switched since."
)

// ProposalStands says why the state a proposal was made for has passed, "" while it holds. Whether
// the task of a close_task is still in the queue, which is a file of Jig and no record, the caller
// asks beside it: what is seen here is a removal made through Reel.
func ProposalStands(tx Tx, p Proposal) (string, error) {
	switch p.Kind {
	case ProposeMerge:
		asked, err := PullOf(tx, p.Run)
		if err != nil || asked.Waits() && asked.Commit == p.Seen {
			return "", err
		}
		return mergeMoved, nil
	case ProposeAnswer, ProposeCancel, ProposeSend:
		r, err := tx.Run(p.Run)
		if err != nil {
			return "", err
		}
		if r.Status.Finished() {
			return runEnded, nil
		}
		node, stop, err := StoppedAt(tx, r)
		if err != nil || StopMark(node, stop) == p.Seen {
			return "", err
		}
		return runMoved, nil
	case ProposeCloseTask:
		runs, err := tx.Runs(RunFilter{Project: p.Project, Task: p.Task})
		if err != nil {
			return "", err
		}
		newest := ""
		for _, r := range runs {
			if newest = r.ID; !r.Status.Finished() {
				return TaskMoved, nil
			}
		}
		events, err := tx.TaskEvents(p.Project, p.Task)
		if err != nil || newest != p.Seen {
			return TaskMoved, err
		}
		if slices.ContainsFunc(events, func(e journal.Event) bool {
			return e.Type == queueSaid && e.Reason == "remove task:"+p.Task && !e.OccurredAt.Before(p.MadeAt)
		}) {
			return TaskMoved, nil
		}
		return "", nil
	case ProposeAutopilot:
		project, err := tx.Project(p.Project)
		if err != nil || project.Autopilot == Off {
			return "", err
		}
		return autopilotMoved, nil
	}
	return "", nil
}
