package acts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ProposeInput is what an agent proposes, as it names it.
type ProposeInput struct {
	Kind      nodes.ProposalKind
	Run, Task string
	// Node and Stop name the stop an answer is for, as `run` showed them.
	Node     string
	Stop     int64
	Answers  []artifacts.Answer
	Position nodes.Switch
	Reason   string
	// Spec and Edits are of an edit of a specification.
	Spec  string
	Edits []nodes.SpecEdit
}

// TakeInput is what the person's press carries: the answers as they stand on the page, nil for the
// draft as it is, and the digest of what they were shown would be sent.
type TakeInput struct {
	Answers []artifacts.Answer
	Digest  string
	// Merge is whether what was shown named the merge too, for a send alone.
	Merge bool
}

// ErrPassed says that the state a proposal was made for has passed, so nothing was done. The error
// that wraps it says why, and no more.
var ErrPassed = fmt.Errorf("%w: the state it was made for has passed", nodes.ErrRefused)

// passed is ErrPassed with the sentence the person is told.
type passed struct{ why string }

func (p passed) Error() string { return p.why }

func (p passed) Is(target error) bool { return target == ErrPassed || target == nodes.ErrRefused }

// Propose writes what an agent proposes, after seeing that the person could press it now. The state
// it is made for is read under the lock of the actions, so that no press moves it meanwhile.
func (a *Acts) Propose(ctx context.Context, project string, in ProposeInput) (nodes.Proposal, error) {
	p := nodes.Proposal{Project: project, Kind: in.Kind}
	var err error
	if p.Reason, err = Reason(in.Reason); err != nil {
		return p, err
	}
	// What an agent writes is shown on the page and kept: a key it has read goes to neither.
	texts := []string{p.Reason}
	for _, answer := range in.Answers {
		texts = append(texts, answer.ID, answer.Choice)
	}
	for _, edit := range in.Edits {
		texts = append(texts, edit.New)
	}
	if kinds := artifacts.FindSecrets([]byte(strings.Join(texts, "\n"))); len(kinds) > 0 {
		return p, fmt.Errorf("%w: it holds what looks like a secret (%s), so nothing was proposed", nodes.ErrRefused, strings.Join(kinds, ", "))
	}
	if in.Kind == nodes.ProposeSpec {
		if err := a.draftSpec(ctx, project, &p, in); err != nil {
			return p, err
		}
	}
	defer a.Acting()()
	switch in.Kind {
	case nodes.ProposeAnswer, nodes.ProposeCancel, nodes.ProposeSend, nodes.ProposeMerge:
		p.Run = in.Run
		err = a.seenOfRun(ctx, &p, in)
	case nodes.ProposeCloseTask:
		p.Task = in.Task
		err = a.seenOfTask(ctx, &p)
	case nodes.ProposeAutopilot:
		p.Body.Position, p.Seen = in.Position, string(nodes.Off)
		err = a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
			of, err := tx.Project(project)
			if err == nil && of.Autopilot != nodes.Off {
				err = fmt.Errorf("%w: the autopilot is on already", nodes.ErrRefused)
			}
			return err
		})
	}
	if err != nil {
		return p, err
	}
	// The domain refuses a kind there is none of, and whoever is no agent.
	return a.Engine.Propose(ctx, p)
}

// seenOfRun fills in what a proposal about a run was made for.
func (a *Acts) seenOfRun(ctx context.Context, p *nodes.Proposal, in ProposeInput) error {
	var run nodes.Run
	var at Named
	var asked nodes.PullStanding
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if run, err = tx.Run(p.Run); err != nil {
			return err
		}
		if run.Project != p.Project {
			return nodes.ErrNotFound
		}
		if at, err = StopOf(tx, run); err != nil {
			return err
		}
		if p.Kind == nodes.ProposeMerge {
			asked, err = nodes.PullOf(tx, run.ID)
		}
		return err
	}); err != nil {
		return err
	}
	waits := func(needs ...nodes.Need) bool {
		return run.Status == nodes.RunWaiting && slices.Contains(needs, run.Need)
	}
	p.Seen = nodes.StopMark(at.Node, at.Stop)
	switch p.Kind {
	case nodes.ProposeCancel:
		if run.Status.Finished() {
			return fmt.Errorf("%w: the run is %s", nodes.ErrRefused, run.Status)
		}
	case nodes.ProposeSend:
		if !waits(nodes.NeedSend) {
			return fmt.Errorf("%w: the run does not wait for a yes to sending", nodes.ErrRefused)
		}
	case nodes.ProposeMerge:
		if !asked.Waits() {
			return fmt.Errorf("%w: the run asks for no merge", nodes.ErrRefused)
		}
		p.Seen = asked.Commit
	case nodes.ProposeAnswer:
		if !waits(nodes.NeedAnswer, nodes.NeedCircling) {
			return fmt.Errorf("%w: the run waits for no answer", nodes.ErrRefused)
		}
		if at != (Named{Node: in.Node, Stop: in.Stop}) {
			return ErrMoved
		}
		questions, err := a.Questions(ctx, run.ID)
		if err != nil {
			return err
		}
		for _, answer := range in.Answers {
			p.Body.Answers = append(p.Body.Answers, artifacts.Answer{ID: answer.ID, Choice: strings.TrimSpace(answer.Choice)})
		}
		if len(questions) == 0 || len(p.Body.Answers) != len(questions) || slices.ContainsFunc(questions, func(q artifacts.Question) bool {
			return !slices.ContainsFunc(p.Body.Answers, func(x artifacts.Answer) bool { return x.ID == q.ID && x.Choice != "" })
		}) {
			return fmt.Errorf("%w: give every question of the run one answer, by its id, and no other", nodes.ErrRefused)
		}
	}
	return nil
}

// seenOfTask fills in what a proposal to take a task out of the queue was made for: the task's
// newest run.
func (a *Acts) seenOfTask(ctx context.Context, p *nodes.Proposal) error {
	queued, err := a.queued(ctx, p.Project, p.Task)
	if err != nil {
		return err
	}
	if !queued {
		return fmt.Errorf("%w: %q is not a task in the queue", nodes.ErrRefused, p.Task)
	}
	return a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: p.Project, Task: p.Task})
		for _, r := range runs {
			if p.Seen = r.ID; !r.Status.Finished() {
				return fmt.Errorf("%w: %s has a run that is not finished", nodes.ErrRefused, p.Task)
			}
		}
		return err
	})
}

func (a *Acts) queued(ctx context.Context, project, task string) (bool, error) {
	q, err := a.Engine.Queue(ctx, project)
	return slices.ContainsFunc(q.Items, func(i nodes.Queued) bool { return i.ID == task }), err
}

// open reads an open proposal of the project for a press on it. The caller holds the lock of the
// actions until the proposal is settled, so that a second press reads it settled.
func (a *Acts) open(ctx context.Context, project string, id int64) (p nodes.Proposal, err error) {
	if nodes.ByAgent(ctx) {
		return p, fmt.Errorf("%w: only a person decides a proposal, on Reel's page", nodes.ErrRefused)
	}
	err = a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		if p, err = tx.Proposal(id); err != nil {
			return err
		}
		if p.Project != project {
			return nodes.ErrNotFound
		}
		if p.State != nodes.ProposalOpen {
			return fmt.Errorf("%w: it was decided already", nodes.ErrRefused)
		}
		return nil
	})
	return p, err
}

// stands says why the state a proposal was made for has passed, "" while it holds. The queue is
// a file of Jig, so it is asked beside the records.
func (a *Acts) stands(ctx context.Context, p nodes.Proposal) (why string, err error) {
	if err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		why, err = nodes.ProposalStands(tx, p)
		return err
	}); err != nil || why != "" || p.Kind != nodes.ProposeCloseTask {
		return why, err
	}
	queued, err := a.queued(ctx, p.Project, p.Task)
	if err != nil || queued {
		return "", err
	}
	return nodes.TaskMoved, nil
}

// Take is the person's press on a proposal: it does what the button of the run's page, the queue or
// the switch does, as the person. A proposal whose state has passed is refused by Reel and says why.
// Any other refusal leaves it open: a slip of the person does not spend the draft.
func (a *Acts) Take(ctx context.Context, project string, id int64, in TakeInput) error {
	defer a.Acting()()
	p, err := a.open(ctx, project, id)
	if err != nil {
		return err
	}
	// Held too where a task is taken out: no run of it starts between the look and the write.
	if p.Kind == nodes.ProposeCloseTask {
		defer a.Starting()()
	}
	why, err := a.stands(ctx, p)
	if err != nil {
		return err
	}
	if why != "" {
		return a.refuse(ctx, id, why)
	}
	// What was begun is finished and written down, also when the page has gone.
	ctx = context.WithoutCancel(ctx)
	outcome, at := "as proposed", stopNamed(p.Seen)
	switch p.Kind {
	case nodes.ProposeAnswer:
		answers := in.Answers
		if answers == nil {
			answers = p.Body.Answers
		}
		// No answer at all is one that says nothing.
		if len(answers) == 0 {
			return ErrUnanswered
		}
		if err = Answered(answers); err == nil {
			if !sameAnswers(answers, p.Body.Answers) {
				outcome = "edited"
			}
			err = a.act(ctx, project, p.Run, &at, func(ctx context.Context, run string) error { return a.Engine.Answer(ctx, run, answers) })
		}
	case nodes.ProposeCancel:
		// The agent's reason stays in the proposal: the decision is the person's.
		why := "on an agent's proposal #" + strconv.FormatInt(id, 10)
		err = a.act(ctx, project, p.Run, &at, func(ctx context.Context, run string) error { return a.Engine.Cancel(ctx, run, why) })
	case nodes.ProposeSend:
		err = a.act(ctx, project, p.Run, &at, func(ctx context.Context, run string) error { return a.Engine.Send(ctx, run, in.Digest, in.Merge) })
	case nodes.ProposeMerge:
		err = a.merge(ctx, project, p.Run, p.Seen, true)
	case nodes.ProposeCloseTask:
		err = a.ChangeQueue(ctx, project, nodes.QueueChange{Op: "remove", Ref: "task:" + p.Task})
	case nodes.ProposeAutopilot:
		err = a.Engine.SetAutopilot(ctx, project, p.Body.Position)
	case nodes.ProposeSpec:
		if a.Specs == nil {
			return errNoSpecs
		}
		_, err = a.Specs.SendSpec(ctx, project, *p.Body.Spec)
	}
	// A file that moved, or a draft that is sent already, is a passed state; any other refusal is not.
	if passedDraft(err) {
		return a.refuse(ctx, id, err.Error())
	}
	if errors.Is(err, ErrMoved) {
		why := "The run has moved on since the agent proposed this."
		if p.Kind == nodes.ProposeMerge {
			why = "The merge question was answered or is about another commit."
		}
		return a.refuse(ctx, id, why)
	}
	if err != nil {
		return err
	}
	return a.Engine.SettleProposal(ctx, id, nodes.ProposalTaken, outcome)
}

// refuse settles a proposal whose state has passed, and returns that as the press's answer.
func (a *Acts) refuse(ctx context.Context, id int64, why string) error {
	if err := a.Engine.SettleProposal(ctx, id, nodes.ProposalRefused, why); err != nil {
		return err
	}
	return passed{why}
}

// Decline is the person's dismissal of a proposal. One that no longer stands is refused by Reel
// instead, so that the record says that the state passed, not that the person turned it down.
func (a *Acts) Decline(ctx context.Context, project string, id int64) error {
	// The forge is asked how a draft stands before the lock is taken.
	moved, err := a.movedDraft(ctx, project, id)
	if err != nil {
		return err
	}
	defer a.Acting()()
	p, err := a.open(ctx, project, id)
	if err != nil {
		return err
	}
	why, err := a.stands(ctx, p)
	if err != nil {
		return err
	}
	if why = cmp.Or(why, moved); why != "" {
		return a.Engine.SettleProposal(ctx, id, nodes.ProposalRefused, why)
	}
	return a.Engine.SettleProposal(ctx, id, nodes.ProposalDeclined, "")
}

// stopNamed is the stop a mark of nodes.StopMark names.
func stopNamed(mark string) Named {
	i := strings.LastIndexByte(mark, ':')
	if i < 0 {
		return Named{}
	}
	stop, _ := strconv.ParseInt(mark[i+1:], 10, 64)
	return Named{Node: mark[:i], Stop: stop}
}

// sameAnswers reports whether the answers sent are the draft's, in whatever order.
func sameAnswers(sent, draft []artifacts.Answer) bool {
	choices := map[string]string{}
	for _, a := range draft {
		choices[a.ID] = a.Choice
	}
	return len(sent) == len(draft) && !slices.ContainsFunc(sent, func(a artifacts.Answer) bool { return choices[a.ID] != strings.TrimSpace(a.Choice) })
}
