package acts_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

var digestShown = strings.Repeat("a", 64)

const commit = "0000000000000000000000000000000000000000"

const twoQuestions = `{"questions":[` +
	`{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"},` +
	`{"id":"q2","text":"And when?","options":["now","later"],"recommended":"now","reason":"it waits"}]}`

func (f *fixture) finish(run string, kind artifacts.Kind, content []byte) {
	f.Helper()
	a := f.claim(run)
	f.must(f.engine.Finish(f.ctx, a.ID, executors.Result{Status: executors.Completed, Kind: kind, Artifact: content}))
}

// asking is a manual run of a new task that waits for an answer to two questions.
func (f *fixture) asking(task string) nodes.Run {
	f.Helper()
	f.file(f.ctx, task)
	run, err := f.acts.Start(f.ctx, f.project, task, acts.Way{})
	f.must(err)
	f.finish(run.ID, artifacts.Questions, []byte(twoQuestions))
	return f.run(run.ID)
}

// shipping is a manual run of a new task, of a project whose route ends in ship, up to its ship stage.
func (f *fixture) shipping(task string, level reach.Level) nodes.Run {
	f.Helper()
	f.engine.Source.(*processtest.Source).Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	f.must(f.engine.SetReach(f.ctx, f.project, level))
	f.file(f.ctx, task)
	run, err := f.acts.Start(f.ctx, f.project, task, acts.Way{})
	f.must(err)
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "# c\n", Base: commit, Tree: commit, Patch: "p"})
	f.must(err)
	f.finish(run.ID, artifacts.Specification, []byte("# s\n"))
	f.finish(run.ID, artifacts.Change, change)
	f.finish(run.ID, artifacts.Verification, []byte("---\nresult: passed\n---\n# v\n"))
	f.finish(run.ID, artifacts.Knowledge, change)
	return f.run(run.ID)
}

func (f *fixture) claimShip(run string) (held bool, attempt nodes.Attempt) {
	f.Helper()
	var node string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(run)
		node = list[len(list)-1].ID
		return err
	}))
	a, _, held, err := f.engine.ClaimShip(f.ctx, node, nodes.Previewed{})
	f.must(err)
	return held, a
}

// sending is a run that waits for a yes to what it would send.
func (f *fixture) sending(task string) nodes.Run {
	f.Helper()
	run := f.shipping(task, reach.Ask)
	if held, _ := f.claimShip(run.ID); !held {
		f.Fatal("not held")
	}
	return f.run(run.ID)
}

// merging is a finished run of which a person is asked whether to merge.
func (f *fixture) merging(task string) nodes.Run {
	f.Helper()
	run := f.shipping(task, reach.Merge)
	if held, _ := f.claimShip(run.ID); !held {
		f.Fatal("not held")
	}
	f.must(f.engine.Send(f.ctx, run.ID, digestShown, false))
	_, a := f.claimShip(run.ID)
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: commit, URL: "https://example.invalid/pull/2", Number: 2})
	f.must(err)
	f.must(f.engine.Started(f.ctx, a.ID))
	f.must(f.engine.Finish(f.ctx, a.ID, executors.Result{Status: executors.Completed, Kind: artifacts.PullRequest, Artifact: pull}))
	f.must(f.engine.AskMerge(f.ctx, run.ID, commit))
	return f.run(run.ID)
}

func (f *fixture) run(id string) (r nodes.Run) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { r, err = tx.Run(id); return err }))
	return r
}

func (f *fixture) proposal(id int64) (p nodes.Proposal) {
	f.Helper()
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Proposal(id); return err }))
	return p
}

func (f *fixture) queued() (ids []string) {
	f.Helper()
	q, err := f.engine.Queue(f.ctx, f.project)
	f.must(err)
	for _, i := range q.Items {
		ids = append(ids, i.ID)
	}
	return ids
}

// state is all that a press could change: the runs and what was decided in them, the queue and the
// switch. Proposals and their events are no part of it.
func (f *fixture) state() string {
	f.Helper()
	var out []string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(f.project)
		if err != nil {
			return err
		}
		out = append(out, "autopilot "+string(p.Autopilot))
		runs, err := tx.Runs(nodes.RunFilter{Project: f.project})
		if err != nil {
			return err
		}
		for _, r := range runs {
			out = append(out, fmt.Sprintf("run %s %s %s", r.Task, r.Status, r.Need))
			decisions, err := tx.Decisions(r.ID)
			if err != nil {
				return err
			}
			for _, d := range decisions {
				out = append(out, fmt.Sprintf("decision %s %s %s", d.Kind, d.Choice, d.By))
			}
		}
		return nil
	}))
	return strings.Join(append(out, "queue "+strings.Join(f.queued(), " ")), "\n")
}

// kinds are each kind of proposal with the state it may be made for, what moves that state on, what
// the press does where it stands and the sentence once it has passed.
func kinds() []struct {
	kind   nodes.ProposalKind
	passed string
	make   func(f *fixture) (in acts.ProposeInput, take acts.TakeInput, move func(), done func() string)
} {
	decided := func(f *fixture, run, kind string) func() string {
		return func() string {
			var out []string
			f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
				list, err := tx.Decisions(run)
				for _, d := range list {
					if d.Kind == kind {
						out = append(out, string(d.By)+" "+d.Choice)
					}
				}
				return err
			}))
			return strings.Join(out, ", ")
		}
	}
	const moved = "The run has moved on since the agent proposed this."
	return []struct {
		kind   nodes.ProposalKind
		passed string
		make   func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string)
	}{
		{nodes.ProposeAnswer, moved, func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			run := f.asking("a")
			at := f.named(run.ID)
			answers := []artifacts.Answer{{ID: "q1", Choice: "long"}, {ID: "q2", Choice: "now"}}
			return acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run.ID, Node: at.Node, Stop: at.Stop, Answers: answers, Reason: "long is safer"},
				acts.TakeInput{}, func() { f.must(f.engine.Answer(f.ctx, run.ID, answers)) }, decided(f, run.ID, "answer")
		}},
		{nodes.ProposeCancel, moved, func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			f.file(f.ctx, "a")
			run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
			f.must(err)
			return acts.ProposeInput{Kind: nodes.ProposeCancel, Run: run.ID, Reason: "no longer needed"}, acts.TakeInput{},
				func() { f.finish(run.ID, artifacts.Questions, []byte(twoQuestions)) }, decided(f, run.ID, "cancel")
		}},
		{nodes.ProposeSend, moved, func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			run := f.sending("a")
			return acts.ProposeInput{Kind: nodes.ProposeSend, Run: run.ID, Reason: "the work is good"}, acts.TakeInput{Digest: digestShown},
				func() { f.must(f.engine.Send(f.ctx, run.ID, digestShown, false)) }, decided(f, run.ID, "send")
		}},
		{nodes.ProposeMerge, "The merge question was answered or is about another commit.", func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			run := f.merging("a")
			return acts.ProposeInput{Kind: nodes.ProposeMerge, Run: run.ID, Reason: "checks passed"}, acts.TakeInput{},
				func() { f.must(f.engine.LeaveOpen(f.ctx, run.ID, commit)) }, decided(f, run.ID, "merge")
		}},
		{nodes.ProposeCloseTask, "The task left the queue or a run of it started.", func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			f.file(f.ctx, "a", "b")
			return acts.ProposeInput{Kind: nodes.ProposeCloseTask, Task: "a", Reason: "done elsewhere"}, acts.TakeInput{},
				func() {
					_, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
					f.must(err)
				},
				func() string { return strings.Join(f.queued(), " ") }
		}},
		{nodes.ProposeAutopilot, "The autopilot was switched since.", func(f *fixture) (acts.ProposeInput, acts.TakeInput, func(), func() string) {
			return acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops, Reason: "the queue waits"}, acts.TakeInput{},
				func() { f.must(f.engine.SetAutopilot(f.ctx, f.project, nodes.Free)) },
				func() string {
					var p nodes.Project
					f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(f.project); return err }))
					return string(p.Autopilot)
				}
		}},
	}
}

// AC-01: a proposal is a record and nothing else, and neither its author nor any other agent can
// press on it.
func TestAProposalDoesNothingByItself(t *testing.T) {
	for _, k := range kinds() {
		t.Run(string(k.kind), func(t *testing.T) {
			f := newFixture(t)
			in, take, _, _ := k.make(f)
			before := f.state()
			p, err := f.acts.Propose(f.agent, f.project, in)
			f.must(err)
			if got := f.proposal(p.ID); got.State != nodes.ProposalOpen || got.Kind != k.kind || got.Client != "claude-code" {
				t.Fatalf("%+v", got)
			}
			if err := f.acts.Take(f.agent, f.project, p.ID, take); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("an agent took it: %v", err)
			}
			if err := f.acts.Decline(f.agent, f.project, p.ID); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("an agent declined it: %v", err)
			}
			if after := f.state(); after != before {
				t.Errorf("something changed:\n%s\nwas:\n%s", after, before)
			}
			if got := f.proposal(p.ID); got.State != nodes.ProposalOpen {
				t.Errorf("%+v", got)
			}
		})
	}
}

// AC-02 and AC-04: a press does what the button of the run's page does, as the person, and the
// journal holds the agent that proposed and the person that decided.
// A press of a send carries what the person was shown of the merge: another state sends nothing.
func TestAPressOfASendCarriesWhatWasShownOfTheMerge(t *testing.T) {
	f := newFixture(t)
	run := f.sending("a")
	p, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeSend, Run: run.ID, Reason: "good"})
	f.must(err)
	err = f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{Digest: digestShown, Merge: true})
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "look again") {
		t.Fatalf("%v", err)
	}
	f.must(f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{Digest: digestShown}))
}

func TestAPressDoesItAsThePerson(t *testing.T) {
	want := map[nodes.ProposalKind]string{
		nodes.ProposeAnswer: "person ", nodes.ProposeCancel: "person cancel", nodes.ProposeSend: "person send",
		nodes.ProposeMerge: "person merge", nodes.ProposeCloseTask: "b", nodes.ProposeAutopilot: "stops",
	}
	for _, k := range kinds() {
		t.Run(string(k.kind), func(t *testing.T) {
			f := newFixture(t)
			in, take, _, done := k.make(f)
			p, err := f.acts.Propose(f.agent, f.project, in)
			f.must(err)
			f.must(f.acts.Take(f.ctx, f.project, p.ID, take))
			if got := done(); !strings.HasPrefix(got, want[k.kind]) || k.kind != nodes.ProposeAnswer && got != want[k.kind] {
				t.Errorf("the press did %q, want %q", got, want[k.kind])
			}
			if got := f.proposal(p.ID); got.State != nodes.ProposalTaken || got.Outcome != "as proposed" || got.SettledBy != journal.Person {
				t.Errorf("%+v", got)
			}
			var made, taken journal.Actor
			for _, e := range f.events() {
				switch e.Type {
				case "proposal.made":
					made = e.Actor
				case "proposal.taken":
					taken = e.Actor
				}
			}
			if made != journal.Agent || taken != journal.Person {
				t.Errorf("made by %q, taken by %q", made, taken)
			}
			if err := f.acts.Take(f.ctx, f.project, p.ID, take); !errors.Is(err, nodes.ErrRefused) {
				t.Errorf("taken twice: %v", err)
			}
		})
	}
}

// AC-03: a press on a proposal whose state passed does nothing, and says and keeps why.
func TestAPassedStateIsRefused(t *testing.T) {
	for _, k := range kinds() {
		t.Run(string(k.kind), func(t *testing.T) {
			f := newFixture(t)
			in, take, move, _ := k.make(f)
			p, err := f.acts.Propose(f.agent, f.project, in)
			f.must(err)
			move()
			before := f.state()
			err = f.acts.Take(f.ctx, f.project, p.ID, take)
			if !errors.Is(err, acts.ErrPassed) || !errors.Is(err, nodes.ErrRefused) || err.Error() != k.passed {
				t.Fatalf("%v, want %q", err, k.passed)
			}
			if after := f.state(); after != before {
				t.Errorf("something was done:\n%s\nwas:\n%s", after, before)
			}
			if got := f.proposal(p.ID); got.State != nodes.ProposalRefused || got.Outcome != k.passed || got.SettledBy != journal.Reel {
				t.Errorf("%+v", got)
			}
			if !slices.ContainsFunc(f.events(), func(e journal.Event) bool {
				return e.Type == "proposal.refused" && e.Actor == journal.Reel && e.Reason == k.passed
			}) {
				t.Error("the journal says nothing of the refusal")
			}
		})
	}
}

// A dismissal of what no longer stands is no word of the person's on it.
func TestDismissingAnOutdatedOneIsReelsRefusal(t *testing.T) {
	f := newFixture(t)
	run := f.asking("a")
	at := f.named(run.ID)
	answers := []artifacts.Answer{{ID: "q1", Choice: "long"}, {ID: "q2", Choice: "now"}}
	in := acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run.ID, Node: at.Node, Stop: at.Stop, Answers: answers, Reason: "long is safer"}
	standing, err := f.acts.Propose(f.agent, f.project, in)
	f.must(err)
	f.must(f.acts.Decline(f.ctx, f.project, standing.ID))
	if got := f.proposal(standing.ID); got.State != nodes.ProposalDeclined || got.SettledBy != journal.Person {
		t.Errorf("%+v", got)
	}
	outdated, err := f.acts.Propose(f.agent, f.project, in)
	f.must(err)
	f.must(f.engine.Answer(f.ctx, run.ID, answers))
	f.must(f.acts.Decline(f.ctx, f.project, outdated.ID))
	if got := f.proposal(outdated.ID); got.State != nodes.ProposalRefused || got.SettledBy != journal.Reel || got.Outcome == "" {
		t.Errorf("%+v", got)
	}
}

// slowQueue lets two presses meet inside the one action a proposal makes.
type slowQueue struct {
	nodes.Tasks
	mu     sync.Mutex
	writes int
}

func (s *slowQueue) ChangeQueue(root string, edit nodes.QueueChange) error {
	s.mu.Lock()
	s.writes++
	s.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	return s.Tasks.ChangeQueue(root, edit)
}

func TestTwoPressesAreOneAction(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	p, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeCloseTask, Task: "a", Reason: "done elsewhere"})
	f.must(err)
	slow := &slowQueue{Tasks: f.engine.Tasks}
	f.engine.Tasks = slow
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{}) }()
	}
	refused := 0
	for range 2 {
		select {
		case err := <-results:
			if errors.Is(err, nodes.ErrRefused) {
				refused++
			} else if err != nil {
				t.Error(err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("a press never ended")
		}
	}
	if slow.writes != 1 || refused != 1 {
		t.Errorf("%d writes, %d refused", slow.writes, refused)
	}
}

// A refusal that says nothing of the state leaves the draft to be sent again.
func TestASlipDoesNotSpendTheProposal(t *testing.T) {
	f := newFixture(t)
	run := f.asking("a")
	at := f.named(run.ID)
	p, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run.ID, Node: at.Node, Stop: at.Stop,
		Answers: []artifacts.Answer{{ID: "q1", Choice: "long"}, {ID: "q2", Choice: "now"}}, Reason: "long is safer"})
	f.must(err)
	for name, answers := range map[string][]artifacts.Answer{
		"one says nothing": {{ID: "q1", Choice: "short"}, {ID: "q2"}},
		"one is left out":  {{ID: "q1", Choice: "short"}},
		"none":             {},
	} {
		if err := f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{Answers: answers}); !errors.Is(err, nodes.ErrRefused) || errors.Is(err, acts.ErrPassed) {
			t.Errorf("%s: %v", name, err)
		}
		if got := f.proposal(p.ID); got.State != nodes.ProposalOpen {
			t.Fatalf("%s spent it: %+v", name, got)
		}
	}
	f.must(f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{Answers: []artifacts.Answer{{ID: "q2", Choice: "later"}, {ID: "q1", Choice: "long"}}}))
	if got := f.proposal(p.ID); got.State != nodes.ProposalTaken || got.Outcome != "edited" {
		t.Errorf("%+v", got)
	}
}

// The agent's reason stays in the proposal: the person's cancel says whose proposal it was made on.
func TestTheReasonIsNotWrittenOnTheCancel(t *testing.T) {
	f := newFixture(t)
	f.file(f.ctx, "a")
	run, err := f.acts.Start(f.ctx, f.project, "a", acts.Way{})
	f.must(err)
	p, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeCancel, Run: run.ID, Reason: "the person is wrong"})
	f.must(err)
	f.must(f.acts.Take(f.ctx, f.project, p.ID, acts.TakeInput{}))
	var asked nodes.Decision
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { asked, _, err = nodes.CancelAsked(tx, run.ID); return err }))
	if want := fmt.Sprintf("on an agent's proposal #%d", p.ID); asked.Reason != want || asked.By != journal.Person || asked.Conversation != "" {
		t.Errorf("%+v, want the reason %q", asked, want)
	}
}

func TestOnlyWhatMayBeDoneIsProposed(t *testing.T) {
	f := newFixture(t)
	run := f.asking("a")
	at := f.named(run.ID)
	f.file(f.ctx, "b")
	answers := []artifacts.Answer{{ID: "q1", Choice: "long"}, {ID: "q2", Choice: "now"}}
	answer := func(edit func(in *acts.ProposeInput)) acts.ProposeInput {
		in := acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run.ID, Node: at.Node, Stop: at.Stop, Answers: slices.Clone(answers), Reason: "why"}
		edit(&in)
		return in
	}
	for name, in := range map[string]acts.ProposeInput{
		"another stop":           answer(func(in *acts.ProposeInput) { in.Stop-- }),
		"no stop":                answer(func(in *acts.ProposeInput) { in.Node, in.Stop = "", 0 }),
		"a question left out":    answer(func(in *acts.ProposeInput) { in.Answers = in.Answers[:1] }),
		"an answer that is none": answer(func(in *acts.ProposeInput) { in.Answers[1].Choice = " " }),
		"an unknown question":    answer(func(in *acts.ProposeInput) { in.Answers[1].ID = "q3" }),
		"no reason":              answer(func(in *acts.ProposeInput) { in.Reason = " " }),
		"a reason too long":      answer(func(in *acts.ProposeInput) { in.Reason = strings.Repeat("x", acts.ReasonLimit+1) }),
		"send where none waits":  {Kind: nodes.ProposeSend, Run: run.ID, Reason: "why"},
		"merge where none asks":  {Kind: nodes.ProposeMerge, Run: run.ID, Reason: "why"},
		"close with a run":       {Kind: nodes.ProposeCloseTask, Task: "a", Reason: "why"},
		"close what is unqueued": {Kind: nodes.ProposeCloseTask, Task: "nope", Reason: "why"},
		"an unknown run":         {Kind: nodes.ProposeCancel, Run: "nope", Reason: "why"},
		"a kind that is none":    {Kind: "approve", Run: run.ID, Reason: "why"},
	} {
		if p, err := f.acts.Propose(f.agent, f.project, in); err == nil {
			t.Errorf("%s was proposed: %+v", name, p)
		}
	}
	f.must(f.engine.SetAutopilot(f.ctx, f.project, nodes.Stops))
	if _, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Free, Reason: "why"}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a switch that is on already: %v", err)
	}
	f.must(f.engine.Cancel(f.ctx, run.ID, ""))
	if _, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeCancel, Run: run.ID, Reason: "why"}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a finished run: %v", err)
	}
	for _, e := range f.events() {
		if strings.HasPrefix(e.Type, "proposal.") {
			t.Errorf("written: %+v", e)
		}
	}
	// Another project's proposal is not there, whoever asks.
	p, err := f.acts.Propose(f.agent, f.project, acts.ProposeInput{Kind: nodes.ProposeCloseTask, Task: "b", Reason: "why"})
	f.must(err)
	for name, err := range map[string]error{
		"take":    f.acts.Take(f.ctx, "another", p.ID, acts.TakeInput{}),
		"decline": f.acts.Decline(f.ctx, "another", p.ID),
		"unknown": f.acts.Take(f.ctx, f.project, p.ID+100, acts.TakeInput{}),
	} {
		if !errors.Is(err, nodes.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What looks like a key is neither kept nor told back.
func TestASecretIsNotKept(t *testing.T) {
	f := newFixture(t)
	run := f.asking("a")
	at := f.named(run.ID)
	const key = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	for name, in := range map[string]acts.ProposeInput{
		"in the reason": {Kind: nodes.ProposeCancel, Run: run.ID, Reason: "use " + key},
		"in an answer": {Kind: nodes.ProposeAnswer, Run: run.ID, Node: at.Node, Stop: at.Stop, Reason: "why",
			Answers: []artifacts.Answer{{ID: "q1", Choice: key}, {ID: "q2", Choice: "now"}}},
	} {
		_, err := f.acts.Propose(f.agent, f.project, in)
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, e := range f.events() {
		if strings.Contains(e.Reason, key) || strings.HasPrefix(e.Type, "proposal.") {
			t.Errorf("written: %+v", e)
		}
	}
}

// The list: the gates apart, a proposal with the item it is about, one of its own beside them, and
// what has passed apart and not counted.
func TestTheListForThePerson(t *testing.T) {
	f := newFixture(t)
	merge := f.merging("m")
	f.engine.Source.(*processtest.Source).Proc.Routes[process.T1] = processtest.Route(process.T1)
	ask := f.asking("a")
	at := f.named(ask.ID)
	f.file(f.ctx, "b")
	propose := func(in acts.ProposeInput) nodes.Proposal {
		p, err := f.acts.Propose(f.agent, f.project, in)
		f.must(err)
		return p
	}
	draft := propose(acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: ask.ID, Node: at.Node, Stop: at.Stop, Reason: "why",
		Answers: []artifacts.Answer{{ID: "q1", Choice: "long"}, {ID: "q2", Choice: "now"}}})
	yes := propose(acts.ProposeInput{Kind: nodes.ProposeMerge, Run: merge.ID, Reason: "why"})
	closing := propose(acts.ProposeInput{Kind: nodes.ProposeCloseTask, Task: "b", Reason: "why"})
	list := func() (l acts.List) {
		f.must(f.store.Read(f.ctx, func(tx nodes.Tx) (err error) { l, err = acts.ForPerson(tx, f.project); return err }))
		return l
	}
	items := func(l acts.List) (out []string) {
		for _, i := range l.Rest {
			ids := []string{}
			for _, p := range i.Proposals {
				ids = append(ids, fmt.Sprint(p.ID))
			}
			out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s", i.Kind, i.Task, strings.Join(ids, ","))))
		}
		return out
	}
	want := []string{
		fmt.Sprintf("proposal b %d", closing.ID),
		fmt.Sprintf("question a %d", draft.ID),
		fmt.Sprintf("merge m %d", yes.ID),
	}
	if got := list(); !slices.Equal(items(got), want) || len(got.Important) != 0 || len(got.Outdated) != 0 || got.Count() != 3 {
		t.Fatalf("%v, want %v, %+v", items(got), want, got)
	}
	f.must(f.engine.LeaveOpen(f.ctx, merge.ID, commit))
	got := list()
	if len(got.Outdated) != 1 || got.Outdated[0].Proposal.ID != yes.ID || got.Outdated[0].Why == "" || got.Count() != 2 {
		t.Errorf("%+v", got)
	}
	// A paused run asks for nothing.
	f.must(f.engine.Cancel(f.ctx, ask.ID, ""))
	f.file(f.ctx, "c")
	paused, err := f.acts.Start(f.ctx, f.project, "c", acts.Way{})
	f.must(err)
	attempt := f.claim(paused.ID)
	f.must(f.acts.Pause(f.ctx, f.project, paused.ID, ""))
	f.must(f.engine.Finish(f.ctx, attempt.ID, finished()))
	var next string
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(paused.ID)
		next = list[len(list)-1].ID
		return err
	}))
	if _, err := f.engine.Claim(f.ctx, next); !errors.Is(err, nodes.ErrHeld) {
		t.Fatalf("not held: %v", err)
	}
	if r := f.run(paused.ID); r.Need != nodes.NeedPaused {
		t.Fatalf("%+v", r)
	}
	if got := list(); got.Count() != 1 {
		t.Errorf("%v", items(got))
	}
}
