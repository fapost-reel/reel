package waiting_test

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

const questions = `{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`

type proposal struct {
	ID                                int64
	Kind, Task, Reason, Client, State string
	Outcome, By, Why, Position        string
	Answers                           []struct{ ID, Choice string }
}

type item struct {
	Kind, Run, Task, Need, Stage, Node string
	Stop                               int64
	Questions                          []struct {
		ID, Text, Recommended string
		Options               []string
	}
	Proposals []proposal
}

type list struct {
	Important, Rest   []item
	Outdated, Decided []proposal
}

type page struct {
	e     *reeltest.Env
	at    string
	acts  *acts.Acts
	agent context.Context
}

func serve(t *testing.T, source ...*processtest.Source) page {
	t.Helper()
	e := reeltest.New(t)
	for _, s := range source {
		e.Engine.Source = s
	}
	deps := e.Deps()
	deps.Acts = acts.New(e.Engine, nil, "")
	e.Serve(deps)
	return page{e: e, at: "/projects/" + e.Project.ID + "/conversations", acts: deps.Acts,
		agent: nodes.As(e.Ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})}
}

func (p page) show() (l list, count int, refusal string) {
	p.e.Helper()
	got := p.e.Get(p.at)
	l, refusal = p.read(got)
	return l, len(l.Important) + len(l.Rest), refusal
}

func (p page) read(got reeltest.Page) (l list, refusal string) {
	p.e.Helper()
	if got.Component != "Conversations" {
		p.e.Fatalf("%d %q", got.Status, got.Component)
	}
	got.Prop(p.e, "list", &l)
	var errs map[string]string
	got.Prop(p.e, "errors", &errs)
	return l, errs["action"]
}

// press posts as the page does and returns the page it is led back to.
func (p page) press(id int64, what, body string) (list, string) {
	p.e.Helper()
	got := p.e.Post(p.at, "/projects/"+p.e.Project.ID+"/proposals/"+strconv.FormatInt(id, 10)+"/"+what, body)
	return p.read(got)
}

// asking is a run that waits for an answer, with an agent's draft of it.
func (p page) asking() (nodes.Run, nodes.Proposal) {
	p.e.Helper()
	run := p.e.Start("a")
	p.e.Finish(p.e.Claim(run.ID).ID, artifacts.Questions, []byte(questions))
	l, _, _ := p.show()
	draft, err := p.acts.Propose(p.agent, p.e.Project.ID, acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run.ID,
		Node: l.Rest[0].Node, Stop: l.Rest[0].Stop, Answers: []artifacts.Answer{{ID: "q1", Choice: "long"}}, Reason: "long is safer"})
	p.e.Must(err)
	return run, draft
}

func answered(e *reeltest.Env, run string) (choices []string) {
	e.Helper()
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Decisions(run)
		for _, d := range list {
			if d.Kind == "answer" {
				choices = append(choices, string(d.By)+" "+d.Choice)
			}
		}
		return err
	}))
	return choices
}

// The draft stands with its question, and what the person sends is what they edited.
func TestAnEditedDraftIsWhatIsSent(t *testing.T) {
	p := serve(t)
	run, draft := p.asking()
	l, count, _ := p.show()
	if count != 1 || len(l.Rest) != 1 || l.Rest[0].Kind != "question" || len(l.Rest[0].Questions) != 1 || l.Rest[0].Questions[0].Text != "Which way?" {
		t.Fatalf("%d %+v", count, l)
	}
	// The rail counts it beside the conversations, though it stands with a run's question.
	var proposed int
	p.e.Get(p.at).Prop(p.e, "proposedCount", &proposed)
	if proposed != 1 {
		t.Errorf("%d proposals", proposed)
	}
	got := l.Rest[0].Proposals
	if len(got) != 1 || got[0].ID != draft.ID || got[0].Reason != "long is safer" || got[0].Client != "Claude Code" || len(got[0].Answers) != 1 || got[0].Answers[0].Choice != "long" {
		t.Fatalf("%+v", got)
	}
	l, refusal := p.press(draft.ID, "take", `{"answers":[{"id":"q1","choice":"short, but tested"}]}`)
	if refusal != "" || !slices.Equal(answered(p.e, run.ID), []string{"person short, but tested"}) {
		t.Fatalf("%q %v", refusal, answered(p.e, run.ID))
	}
	if len(l.Rest) != 0 || len(l.Decided) != 1 || l.Decided[0].State != "taken" || l.Decided[0].Outcome != "edited" || l.Decided[0].By != "you" {
		t.Errorf("%+v", l)
	}
}

// A press on what has passed says so, does nothing, and the record says why.
func TestAStaleProposalSaysWhyOnThePage(t *testing.T) {
	p := serve(t)
	run, draft := p.asking()
	p.e.Must(p.e.Engine.Answer(p.e.Ctx, run.ID, []artifacts.Answer{{ID: "q1", Choice: "short"}}))
	l, _, _ := p.show()
	if len(l.Outdated) != 1 || l.Outdated[0].ID != draft.ID || l.Outdated[0].Why == "" {
		t.Fatalf("%+v", l)
	}
	l, refusal := p.press(draft.ID, "take", `{}`)
	if !strings.Contains(refusal, "moved on since the agent proposed this") || !slices.Equal(answered(p.e, run.ID), []string{"person short"}) {
		t.Errorf("%q %v", refusal, answered(p.e, run.ID))
	}
	if len(l.Outdated) != 0 || len(l.Decided) != 1 || l.Decided[0].State != "refused" || l.Decided[0].By != "reel" {
		t.Errorf("%+v", l)
	}
}

func TestAProposalOfAnotherProjectIsNotThisOnes(t *testing.T) {
	p := serve(t)
	run, draft := p.asking()
	other := p.e.AddProject("other")
	for _, path := range []string{"take", "decline"} {
		got := p.e.Post(p.at, "/projects/"+other.ID+"/proposals/"+strconv.FormatInt(draft.ID, 10)+"/"+path, `{}`)
		if got.Status != 404 {
			t.Errorf("%s: %d", path, got.Status)
		}
	}
	if got := p.e.Post(p.at, "/projects/"+p.e.Project.ID+"/proposals/nope/take", `{}`); got.Status != 404 {
		t.Errorf("no number: %d", got.Status)
	}
	if l, _, _ := p.show(); len(l.Rest) != 1 || len(l.Rest[0].Proposals) != 1 || len(answered(p.e, run.ID)) != 0 {
		t.Errorf("%+v", l)
	}
}

// A design is shown apart, and the list holds nothing that would approve it.
func TestAGateIsNotApprovedInTheList(t *testing.T) {
	p := serve(t, &processtest.Source{Proc: processtest.Gated()})
	p.e.Must(p.e.Engine.CreateTask(p.e.Ctx, p.e.Project.ID, nodes.NewTask{ID: "big", Title: "Big", Goal: "It changes.", Class: process.T3}))
	run, err := p.e.Engine.StartManual(p.e.Ctx, p.e.Project.ID, "big", "abc")
	p.e.Must(err)
	p.e.Finish(p.e.Claim(run.ID).ID, artifacts.Discovery, []byte("# Found\n"))
	p.e.Finish(p.e.Claim(run.ID).ID, artifacts.Design, []byte("# Design\n\nThe shape.\n\n## Gate questions\n\nNone.\n"))
	// The reader of the design, which finds nothing.
	p.e.Finish(p.e.Claim(run.ID).ID, artifacts.PlanCheck, []byte("---\nfindings: 0\n---\n# Read\n"))
	l, count, _ := p.show()
	if count != 1 || len(l.Important) != 1 || len(l.Rest) != 0 || l.Important[0].Kind != "gate" || l.Important[0].Run != run.ID || len(l.Important[0].Proposals) != 0 {
		t.Fatalf("%d %+v", count, l)
	}
	for _, kind := range []nodes.ProposalKind{"approve", "gate"} {
		if _, err := p.acts.Propose(p.agent, p.e.Project.ID, acts.ProposeInput{Kind: kind, Run: run.ID, Reason: "why"}); err == nil {
			t.Errorf("%s was proposed", kind)
		}
	}
	// Nothing under the list's addresses approves: a proposal is all they know.
	if got := p.e.Post(p.at, "/projects/"+p.e.Project.ID+"/waiting/approve", `{"run":"`+run.ID+`"}`); got.Status < 400 {
		t.Errorf("%d", got.Status)
	}
	var got nodes.Run
	p.e.Must(p.e.Store.Read(p.e.Ctx, func(tx nodes.Tx) (err error) { got, err = tx.Run(run.ID); return err }))
	if got.Need != nodes.NeedGate {
		t.Errorf("%+v", got)
	}
}

// Who proposed and who decided are seen together, also of what no run's journal shows.
func TestTheSwitchIsSeenAsAPair(t *testing.T) {
	p := serve(t)
	on, err := p.acts.Propose(p.agent, p.e.Project.ID, acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops, Reason: "the queue waits"})
	p.e.Must(err)
	l, count, _ := p.show()
	if count != 1 || len(l.Rest) != 1 || l.Rest[0].Kind != "proposal" || len(l.Rest[0].Proposals) != 1 || l.Rest[0].Proposals[0].Position != "stops" {
		t.Fatalf("%d %+v", count, l)
	}
	l, refusal := p.press(on.ID, "decline", `{}`)
	if refusal != "" || len(l.Rest) != 0 || len(l.Decided) != 1 {
		t.Fatalf("%q %+v", refusal, l)
	}
	if d := l.Decided[0]; d.Kind != "autopilot" || d.Client != "Claude Code" || d.State != "declined" || d.By != "you" {
		t.Errorf("%+v", d)
	}
}

// Every page of a project carries the count of its runs that wait, and apart from it what agents proposed.
func TestEveryPageCountsWhatWaits(t *testing.T) {
	p := serve(t)
	p.asking()
	var count int
	p.e.Get("/projects/"+p.e.Project.ID+"/queue").Prop(p.e, "waitingCount", &count)
	if count != 1 {
		t.Errorf("%d", count)
	}
	_, err := p.acts.Propose(p.agent, p.e.Project.ID, acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops, Reason: "it is calm"})
	p.e.Must(err)
	var proposed int
	page := p.e.Get("/projects/" + p.e.Project.ID + "/queue")
	page.Prop(p.e, "waitingCount", &count)
	page.Prop(p.e, "proposedCount", &proposed)
	if count != 1 || proposed != 2 {
		t.Errorf("%d wait, %d proposed", count, proposed)
	}
}

// drafts stands for the leader that drafts, compares and sends an edit of a specification.
type drafts struct{ standing nodes.SpecStanding }

func (d *drafts) DraftSpec(_ context.Context, _, spec string, _ []nodes.SpecEdit) (nodes.SpecDraft, error) {
	return nodes.SpecDraft{ID: spec, Commit: "abc", Files: []nodes.DraftFile{
		{Path: ".ai/specs/" + spec + "/spec.md", Before: "# <b>old</b>\n", After: "# <b>new</b>\n"}}}, nil
}

func (d *drafts) SpecStanding(context.Context, string, nodes.SpecDraft) (nodes.SpecStanding, error) {
	return d.standing, nil
}

func (d *drafts) SendSpec(context.Context, string, nodes.SpecDraft) (nodes.FileChange, error) {
	return nodes.FileChange{}, &nodes.SpecMovedError{Files: []string{".ai/specs/reel/spec.md"}}
}

type specShown struct {
	ID, Commit string
	Files      []struct{ Path, Before, After string }
}

// The page carries the draft word for word and how it stands; a decided row carries no text.
func TestTheDraftOfASpecIsCarriedToThePage(t *testing.T) {
	p := serve(t)
	d := &drafts{}
	p.acts.Specs = d
	draft, err := p.acts.Propose(p.agent, p.e.Project.ID, acts.ProposeInput{Kind: nodes.ProposeSpec, Spec: "reel", Reason: "agreed",
		Edits: []nodes.SpecEdit{{File: "spec.md", Old: "old", New: "new"}}})
	p.e.Must(err)
	var l struct {
		Rest, Decided []struct {
			Spec      *specShown
			Proposals []struct{ Spec *specShown }
		}
	}
	read := func() {
		p.e.Get(p.at).Prop(p.e, "list", &l)
	}
	read()
	if len(l.Rest) != 1 || len(l.Rest[0].Proposals) != 1 {
		t.Fatalf("%+v", l)
	}
	spec := l.Rest[0].Proposals[0].Spec
	if spec == nil || spec.ID != "reel" || spec.Commit != "abc" || len(spec.Files) != 1 || spec.Files[0].Path != ".ai/specs/reel/spec.md" ||
		spec.Files[0].Before != "# <b>old</b>\n" || spec.Files[0].After != "# <b>new</b>\n" {
		t.Errorf("%+v", spec)
	}
	d.standing = nodes.SpecStanding{Moved: []string{".ai/specs/reel/spec.md"}, Blocked: "an open epic"}
	at := "/projects/" + p.e.Project.ID + "/waiting/proposals/" + strconv.FormatInt(draft.ID, 10) + "/standing"
	res, err := p.e.Client().Get(p.e.URL() + at)
	p.e.Must(err)
	defer func() { _ = res.Body.Close() }()
	var standing struct {
		Moved          []string
		Already        bool
		Blocked, Stale string
		Error          string
	}
	p.e.Must(json.NewDecoder(res.Body).Decode(&standing))
	if res.StatusCode != 200 || !slices.Equal(standing.Moved, []string{"spec.md"}) || standing.Blocked != "an open epic" || standing.Already || standing.Stale != "" {
		t.Errorf("%d %+v", res.StatusCode, standing)
	}
	p.press(draft.ID, "take", `{}`)
	var after struct {
		Decided []struct {
			Outcome string
			Spec    *specShown
		}
	}
	p.e.Get(p.at).Prop(p.e, "list", &after)
	if len(after.Decided) != 1 || !strings.Contains(after.Decided[0].Outcome, "Nothing was sent") || after.Decided[0].Spec == nil ||
		len(after.Decided[0].Spec.Files) != 1 || after.Decided[0].Spec.Files[0].Before != "" || after.Decided[0].Spec.Files[0].After != "" {
		t.Errorf("%+v", after.Decided)
	}
}

// The page of its own is gone; its address, kept in an agent's words, still leads to the list.
func TestTheOldAddressLeadsToTheList(t *testing.T) {
	t.Parallel()
	p := serve(t)
	got := p.e.Get("/projects/" + p.e.Project.ID + "/waiting")
	if got.Status != 200 || got.Component != "Conversations" || got.URL != p.at {
		t.Errorf("%d %q at %q", got.Status, got.Component, got.URL)
	}
}
