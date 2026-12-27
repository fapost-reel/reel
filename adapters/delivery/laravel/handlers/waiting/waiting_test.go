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
)

const questions = `{"questions":[{"id":"q1","text":"Which way?","options":["short","long"],"recommended":"short","reason":"less to break"}]}`

type proposal struct {
	ID                                   int64
	Kind, Task, Reason, Client, Position string
	Answers                              []struct{ ID, Choice string }
	Spec                                 *specShown
}

type specShown struct {
	ID, Commit string
	Files      []struct{ Path, Before, After string }
}

type page struct {
	e     *reeltest.Env
	at    string
	acts  *acts.Acts
	agent context.Context
}

func serve(t *testing.T) page {
	t.Helper()
	e := reeltest.New(t)
	deps := e.Deps()
	deps.Acts = acts.New(e.Engine, nil, "")
	e.Serve(deps)
	return page{e: e, at: "/projects/" + e.Project.ID, acts: deps.Acts,
		agent: nodes.As(e.Ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})}
}

// show are the proposals on a page of the project.
func (p page) show(path string) []proposal {
	p.e.Helper()
	return p.read(p.e.Get(p.at + path))
}

func (p page) read(got reeltest.Page) (list []proposal) {
	p.e.Helper()
	got.Prop(p.e, "proposals", &list)
	return list
}

// press posts as the page at the path does, and returns what that page then shows.
func (p page) press(path string, id int64, what, body string) ([]proposal, string) {
	p.e.Helper()
	got := p.e.Post(p.at+path, p.at+"/proposals/"+strconv.FormatInt(id, 10)+"/"+what, body)
	var errs map[string]string
	got.Prop(p.e, "errors", &errs)
	return p.read(got), errs["action"]
}

func (p page) propose(in acts.ProposeInput) nodes.Proposal {
	p.e.Helper()
	made, err := p.acts.Propose(p.agent, p.e.Project.ID, in)
	p.e.Must(err)
	return made
}

// ended is how a settled proposal is kept.
func (p page) ended(id int64) (got nodes.Proposal) {
	p.e.Helper()
	p.e.Must(p.e.Store.Read(p.e.Ctx, func(tx nodes.Tx) (err error) { got, err = tx.Proposal(id); return err }))
	return got
}

// asking is a run that waits for an answer, with an agent's draft of it.
func (p page) asking() (run string, draft nodes.Proposal) {
	p.e.Helper()
	run = p.e.Start("a").ID
	p.e.Finish(p.e.Claim(run).ID, artifacts.Questions, []byte(questions))
	var stop struct {
		Node string
		Stop int64
	}
	p.e.Get(p.at+"/runs/"+run).Prop(p.e, "waiting", &stop)
	return run, p.propose(acts.ProposeInput{Kind: nodes.ProposeAnswer, Run: run, Node: stop.Node, Stop: stop.Stop,
		Answers: []artifacts.Answer{{ID: "q1", Choice: "long"}}, Reason: "long is safer"})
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

// The draft stands on the page of its run, and what the person sends is what they edited.
func TestAnEditedDraftIsWhatIsSent(t *testing.T) {
	p := serve(t)
	run, draft := p.asking()
	at := "/runs/" + run
	got := p.show(at)
	if len(got) != 1 || got[0].ID != draft.ID || got[0].Reason != "long is safer" || got[0].Client != "Claude Code" || len(got[0].Answers) != 1 || got[0].Answers[0].Choice != "long" {
		t.Fatalf("%+v", got)
	}
	for _, path := range []string{"/queue", "/specs"} {
		if got := p.show(path); got == nil || len(got) != 0 {
			t.Errorf("%s: %+v", path, got)
		}
	}
	got, refusal := p.press(at, draft.ID, "take", `{"answers":[{"id":"q1","choice":"short, but tested"}]}`)
	if refusal != "" || len(got) != 0 || !slices.Equal(answered(p.e, run), []string{"person short, but tested"}) {
		t.Fatalf("%q %v %+v", refusal, answered(p.e, run), got)
	}
	if d := p.ended(draft.ID); d.State != nodes.ProposalTaken || d.Outcome != "edited" || d.SettledBy != journal.Person {
		t.Errorf("%+v", d)
	}
}

// One whose state has passed is not shown; a press on it from a page that still has it says so and does nothing.
func TestAStaleProposalIsNotShownAndDoesNothing(t *testing.T) {
	p := serve(t)
	run, draft := p.asking()
	at := "/runs/" + run
	p.e.Must(p.e.Engine.Answer(p.e.Ctx, run, []artifacts.Answer{{ID: "q1", Choice: "short"}}))
	if got := p.show(at); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	_, refusal := p.press(at, draft.ID, "take", `{}`)
	if !strings.Contains(refusal, "moved on since the agent proposed this") || !slices.Equal(answered(p.e, run), []string{"person short"}) {
		t.Errorf("%q %v", refusal, answered(p.e, run))
	}
	if d := p.ended(draft.ID); d.State != nodes.ProposalRefused || d.SettledBy != journal.Reel {
		t.Errorf("%+v", d)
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
	if got := p.e.Post(p.at, p.at+"/proposals/nope/take", `{}`); got.Status != 404 {
		t.Errorf("no number: %d", got.Status)
	}
	if got := p.show("/runs/" + run); len(got) != 1 || len(answered(p.e, run)) != 0 {
		t.Errorf("%+v", got)
	}
}

// A run shows what is about it and not what is about another; the switch's stands on the queue.
func TestEachProposalStandsOnThePageOfWhatItIsAbout(t *testing.T) {
	p := serve(t)
	// One run holds the folder at a time, so the other is over.
	two := p.e.Start("b").ID
	p.e.Must(p.e.Engine.Cancel(p.e.Ctx, two, ""))
	one := p.e.Start("a").ID
	stop := p.propose(acts.ProposeInput{Kind: nodes.ProposeCancel, Run: one, Reason: "no need"})
	on := p.propose(acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops, Reason: "the queue waits"})
	if got := p.show("/runs/" + one); len(got) != 1 || got[0].ID != stop.ID || got[0].Kind != "cancel_run" {
		t.Errorf("its run: %+v", got)
	}
	if got := p.show("/runs/" + two); len(got) != 0 {
		t.Errorf("another run: %+v", got)
	}
	if got := p.show("/queue"); len(got) != 1 || got[0].ID != on.ID || got[0].Position != "stops" {
		t.Errorf("the queue: %+v", got)
	}
	var rows []struct {
		ID       string
		Proposed bool
	}
	p.e.Get(p.at+"/queue").Prop(p.e, "runs", &rows)
	for _, r := range rows {
		if r.Proposed != (r.ID == one) {
			t.Errorf("the list marks %+v", r)
		}
	}
	got, refusal := p.press("/queue", on.ID, "decline", `{}`)
	if d := p.ended(on.ID); refusal != "" || len(got) != 0 || d.State != nodes.ProposalDeclined || d.SettledBy != journal.Person {
		t.Errorf("%q %+v %+v", refusal, got, d)
	}
}

// Every page of a project carries what waits on each of its pages. A draft with its question is one.
func TestEveryPageCountsWhatWaits(t *testing.T) {
	p := serve(t)
	p.asking()
	count := func() (c struct{ Runs, Queue, Specs int }) {
		p.e.Get(p.at+"/queue").Prop(p.e, "waitingCount", &c)
		return c
	}
	if c := count(); c.Runs != 1 || c.Queue != 0 || c.Specs != 0 {
		t.Errorf("%+v", c)
	}
	p.propose(acts.ProposeInput{Kind: nodes.ProposeAutopilot, Position: nodes.Stops, Reason: "it is calm"})
	if c := count(); c.Runs != 1 || c.Queue != 1 || c.Specs != 0 {
		t.Errorf("%+v", c)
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

// The page of the specifications carries the draft word for word and how it stands.
func TestTheDraftOfASpecIsCarriedToThePage(t *testing.T) {
	p := serve(t)
	d := &drafts{}
	p.acts.Specs = d
	draft := p.propose(acts.ProposeInput{Kind: nodes.ProposeSpec, Spec: "reel", Reason: "agreed",
		Edits: []nodes.SpecEdit{{File: "spec.md", Old: "old", New: "new"}}})
	list := p.show("/specs")
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	spec := list[0].Spec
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
	left, _ := p.press("/specs", draft.ID, "take", `{}`)
	if got := p.ended(draft.ID); len(left) != 0 || !strings.Contains(got.Outcome, "Nothing was sent") {
		t.Errorf("%+v %+v", left, got)
	}
}

// The page of its own is gone; its address, kept in an agent's words, leads to the runs.
func TestTheOldAddressLeadsToTheRuns(t *testing.T) {
	t.Parallel()
	p := serve(t)
	got := p.e.Get(p.at + "/waiting")
	if got.Status != 200 || got.Component != "Project" || got.URL != p.at {
		t.Errorf("%d %q at %q", got.Status, got.Component, got.URL)
	}
}
