package runs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// talked stands for the conversations of the leader.
type talked struct {
	mu             sync.Mutex
	why, note      string
	continues      bool
	endErr         error
	ended, adopted []string
}

func (t *talked) CanDiscuss(context.Context, string, string) string { return t.why }
func (t *talked) TalkNote(string) string                            { return t.note }
func (t *talked) Continues(context.Context, string, string) bool    { return t.continues }

func (t *talked) EndTalk(_ context.Context, run, name string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ended = append(t.ended, run+" "+name)
	return t.endErr
}

func (t *talked) Adopt(_ context.Context, project, task, talk string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.adopted = append(t.adopted, task+" "+talk)
}

type shownTalk struct {
	Name, Node, Stage, Started, Ended, How, Before, Note string
	Live, Holds                                          bool
	Draft                                                *struct{ Digest, Text, Node, Stage string }
}

type shownDiscuss struct {
	No, Ask          string
	Stops, Continues bool
	Then             []string
	Cost             *float64
	Talks            int
}

type heldRun struct {
	Need  string
	Strip []string
	Pause *struct{ By string }
}

func discussed(e *reeltest.Env, address string) (talk *shownTalk, run heldRun, node shownDiscuss) {
	e.Helper()
	page := e.Get(address)
	page.Prop(e, "talk", &talk)
	page.Prop(e, "run", &run)
	var n struct{ Discuss *shownDiscuss }
	page.Prop(e, "node", &n)
	if n.Discuss == nil {
		e.Fatal("the node says nothing of discussing it")
	}
	return talk, run, *n.Discuss
}

// analysed is a manual T1 run whose analysis is done, with implement not begun.
func analysed(t *testing.T) (*reeltest.Env, *machine, *talked, nodes.Run, nodes.Node) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Talking = func(string) bool { return false }
	r := e.Start("a")
	analyze := e.Node(r.ID)
	done(e, r.ID, "")
	return e, &machine{e: e}, &talked{}, r, analyze
}

func serveTalks(e *reeltest.Env, m *machine, talks *talked) {
	e.Helper()
	d := e.Deps()
	d.Machine, d.Talks = m, talks
	e.Serve(d)
}

// talk has a whole conversation about the node, as the leader journals it.
func talk(e *reeltest.Env, run, node, name string, how nodes.TalkEnd, draft string) {
	e.Helper()
	e.Must(e.Engine.TalkStarted(e.Ctx, run, node, name))
	var content []byte
	if draft != "" {
		content = []byte(draft)
	}
	e.Must(e.Engine.TalkEnded(e.Ctx, run, name, how, content))
}

func TestADiscussedRunWaitsForYou(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		how   nodes.TalkEnd
		draft string
	}{"broken off": {nodes.TalkBroke, ""}, "held": {nodes.TalkHeld, ""}, "with a draft": {nodes.TalkDrafted, "Keep it short."}} {
		t.Run(name, func(t *testing.T) {
			e, m, talks, r, analyze := analysed(t)
			talk(e, r.ID, analyze.ID, "dialog-one", c.how, c.draft)
			serveTalks(e, m, talks)

			how := string(c.how)
			if c.how == nodes.TalkHeld {
				how = "ended"
			}
			got, run, _ := discussed(e, path(e, r))
			if run.Need != "discussed" || !slices.Contains(run.Strip, "waiting") || run.Pause != nil {
				t.Errorf("run %+v", run)
			}
			if got == nil || !got.Holds || got.Live || got.How != how || got.Before != "implement" ||
				got.Stage != "analyze" || got.Node != analyze.ID || got.Started == "" || got.Ended == "" || (got.Draft != nil) != (c.draft != "") {
				t.Fatalf("talk %+v", got)
			}
			var listed []struct{ Need string }
			e.Get(path(e, r)).Prop(e, "runs", &listed)
			if len(listed) != 1 || listed[0].Need != "discussed" {
				t.Errorf("the list shows %+v", listed)
			}
		})
	}
}

// Going on from a conversation asks where the checkout stands, as going on from a pause does.
func TestGoingOnFromAConversation(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"leave", "drop", "confirm"} {
		t.Run(action, func(t *testing.T) {
			e, m, talks, r, analyze := analysed(t)
			how, draft := nodes.TalkBroke, ""
			if action != "leave" {
				how, draft = nodes.TalkDrafted, "Keep it short."
			}
			talk(e, r.ID, analyze.ID, "dialog-one", how, draft)
			serveTalks(e, m, talks)
			got, _, _ := discussed(e, path(e, r))
			sent := "{}"
			if got.Draft != nil {
				sent = body(map[string]string{"draft": got.Draft.Digest, "text": "Keep it shorter."})
			}
			at := path(e, r)
			m.noStand = fmt.Errorf("%w: the checkout is at another commit", nodes.ErrRefused)
			page := e.Post(at, at+"/talk/"+action, sent)
			if said := refusal(e, page, "action"); !strings.Contains(said, "another commit") {
				t.Errorf("refused with %q", said)
			}
			if e.Node(r.ID).ID == analyze.ID {
				t.Fatal("control")
			}
			if _, run, _ := discussed(e, at); run.Need != "discussed" {
				t.Fatalf("went on: %+v", run)
			}
			m.noStand = nil
			if said := refusal(e, e.Post(at, at+"/talk/"+action, sent), "action"); said != "" {
				t.Fatal(said)
			}
			if _, run, _ := discussed(e, at); run.Need == "discussed" {
				t.Errorf("still held: %+v", run)
			}
		})
	}
}

// The session that carries a refusal is a cookie: a long text flashed into it would take the reason
// with it, and the page would drop what the person wrote.
func TestALongAgreementIsRefusedAloud(t *testing.T) {
	t.Parallel()
	e, m, talks, r, analyze := analysed(t)
	talk(e, r.ID, analyze.ID, "dialog-one", nodes.TalkDrafted, "Keep it short.")
	serveTalks(e, m, talks)
	e.CookiesFit()
	at := path(e, r)
	got, _, _ := discussed(e, at)
	text := strings.Repeat("я", 3000) + " ghp_" + strings.Repeat("a1B2", 9)
	page := e.Post(at, at+"/talk/confirm", body(map[string]string{"draft": got.Draft.Digest, "text": text}))
	if said := refusal(e, page, "action"); !strings.Contains(said, "looks like a secret") {
		t.Errorf("refused with %q", said)
	}
	if now, _, _ := discussed(e, at); now.Draft == nil {
		t.Error("the draft is gone")
	}
}

func TestADraftOutlivesThePage(t *testing.T) {
	t.Parallel()
	e, m, talks, r, analyze := analysed(t)
	talk(e, r.ID, analyze.ID, "dialog-one", nodes.TalkDrafted, "Keep it short.")
	serveTalks(e, m, talks)
	at := path(e, r)
	first, _, _ := discussed(e, at)
	e.Browser()
	again, _, _ := discussed(e, at)
	if first.Draft == nil || again.Draft == nil || again.Draft.Text != "Keep it short." || again.Draft.Digest != first.Draft.Digest ||
		again.Draft.Node != analyze.ID || again.Draft.Stage != "analyze" {
		t.Fatalf("%+v then %+v", first.Draft, again.Draft)
	}
	sent := body(map[string]string{"draft": again.Draft.Digest, "text": "Keep it in one file."})
	if said := refusal(e, e.Post(at, at+"/talk/confirm", sent), "action"); said != "" {
		t.Fatal(said)
	}
	if n := e.Node(r.ID); n.Stage != "analyze" || n.ID == analyze.ID {
		t.Fatalf("the stage does not run again: %+v", n)
	}
	got, _, _ := discussed(e, at)
	if got.Draft != nil || got.Holds {
		t.Errorf("%+v", got)
	}
	// A second press, or an old page, confirms nothing.
	if said := refusal(e, e.Post(at, at+"/talk/confirm", sent), "action"); said == "" {
		t.Error("confirmed twice")
	}
}

func TestATalkIsCountedApart(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Talking = func(string) bool { return false }
	r := e.Start("a")
	analyze := e.Node(r.ID)
	cost := 1.0
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte("# Spec\n"),
		journal.Measurement{Metric: "cost", Value: &cost, Unit: "usd", Source: "result", Availability: journal.Estimated, MethodVersion: "1"})
	for name, usd := range map[string]float64{"dialog-one": 0.5, "dialog-two": 0} {
		talk(e, r.ID, analyze.ID, name, nodes.TalkDone, "")
		e.Must(e.Engine.TalkCost(e.Ctx, r.ID, analyze.ID, name, usd, usd > 0))
	}
	serveTalks(e, &machine{e: e}, &talked{})
	at := path(e, r)
	_, _, node := discussed(e, at+"?node="+analyze.ID)
	if node.Cost == nil || *node.Cost != 0.5 || node.Talks != 2 {
		t.Errorf("the node %+v", node)
	}
	var shown struct {
		Sums []struct {
			Metric string
			Value  *float64
		}
	}
	// The sums of the run and of the step hold the stage's own cost, and nothing of the two talks.
	for _, prop := range []string{"run", "node"} {
		e.Get(at+"?node="+analyze.ID).Prop(e, prop, &shown)
		found := false
		for _, s := range shown.Sums {
			if s.Metric == "cost" && s.Value != nil {
				found = *s.Value == 1
			}
		}
		if !found {
			t.Errorf("the %s sums %+v", prop, shown.Sums)
		}
		shown.Sums = nil
	}
	// The step nobody talked about has no figure, which is not zero.
	if _, _, node := discussed(e, at); node.Cost != nil || node.Talks != 0 {
		t.Errorf("the other node %+v", node)
	}
}

func TestWhyAStepCanOrCannotBeTalkedAbout(t *testing.T) {
	t.Parallel()
	e, m, talks, r, analyze := analysed(t)
	talks.continues, talks.note = true, "What was said was not kept."
	talk(e, r.ID, analyze.ID, "dialog-one", nodes.TalkDone, "")
	serveTalks(e, m, talks)
	at := path(e, r)
	got, _, node := discussed(e, at+"?node="+analyze.ID)
	if node.No != "" || node.Ask != "" || node.Stops || !node.Continues || got.Note != talks.note {
		t.Errorf("%+v %+v", node, got)
	}
	talks.why = "The runtime cannot talk."
	if _, _, node := discussed(e, at); node.No != talks.why {
		t.Errorf("%+v", node)
	}
	talks.why = ""
	full := e.Deps()
	full.Machine, full.Talks = m, talks
	full.Talk = func(context.Context, terminal.What) (executors.Conversation, error) { return nil, errors.New("no") }
	e.Serve(full)
	for range 4 {
		e.Post(at, at+"/talk", `{"node":"`+analyze.ID+`"}`)
	}
	if _, _, node := discussed(e, at); !strings.Contains(node.No, "4 terminals") {
		t.Errorf("with every terminal taken: %+v", node)
	}
	// A run that is over is only asked about.
	e.Must(e.Engine.Cancel(e.Ctx, r.ID, ""))
	if _, _, node := discussed(e, at); node.Ask == "" {
		t.Errorf("%+v", node)
	}

	// A demo holds no conversation, and says why.
	demo := reeltest.New(t)
	run := demo.Start("a")
	d := demo.Deps()
	d.NoRuns = "This data directory shows a demo."
	demo.Serve(d)
	var n struct{ Discuss shownDiscuss }
	demo.Get(path(demo, run)).Prop(demo, "node", &n)
	if n.Discuss.No != d.NoRuns {
		t.Errorf("%+v", n.Discuss)
	}
}

func TestEndingAConversation(t *testing.T) {
	t.Parallel()
	e, m, talks, r, _ := analysed(t)
	serveTalks(e, m, talks)
	at := path(e, r)
	if said := refusal(e, e.Post(at, at+"/talk/end", `{"talk":"dialog-one"}`), "action"); said != "" {
		t.Error(said)
	}
	talks.endErr = fmt.Errorf("%w: the run stays held: the checkout is at another commit", nodes.ErrRefused)
	if said := refusal(e, e.Post(at, at+"/talk/end", `{"talk":"dialog-one"}`), "action"); !strings.Contains(said, "stays held") {
		t.Errorf("%q", said)
	}
	if want := []string{r.ID + " dialog-one", r.ID + " dialog-one"}; !slices.Equal(talks.ended, want) {
		t.Errorf("ended %q", talks.ended)
	}
	// A run of another project is not ended from here.
	other := e.AddProject("other")
	if page := e.Post(at, "/projects/"+other.ID+"/runs/"+r.ID+"/talk/end", `{"talk":"dialog-one"}`); page.Status != 404 || len(talks.ended) != 2 {
		t.Errorf("%d, ended %q", page.Status, talks.ended)
	}
	talks.endErr = errors.New("the disk")
	if page := e.Post(at, at+"/talk/end", `{"talk":"dialog-one"}`); page.Status != 500 {
		t.Errorf("%d", page.Status)
	}
}

// The agreement of a conversation at the gate travels with the answer that sends the design back.
func TestSendingTheDesignBackSettlesTheDraft(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, designed)
	e.Engine.Talking = func(string) bool { return false }
	m := &machine{e: e}
	design := nodes.Node{}
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(r.ID)
		for _, n := range list {
			if n.Stage == "design" {
				design = n
			}
		}
		return err
	}))
	talk(e, r.ID, design.ID, "dialog-one", nodes.TalkDrafted, "Use files.")
	serveTalks(e, m, &talked{})
	at := path(e, r)
	w, _ := gateOf(e, r)
	got, _, _ := discussed(e, at)
	if got == nil || got.Draft == nil || w.Gate == nil {
		t.Fatalf("%+v %+v", got, w)
	}
	var shown struct {
		Gate struct{ Documents []struct{ Kind, Node string } }
	}
	e.Get(at).Prop(e, "waiting", &shown)
	if len(shown.Gate.Documents) != 1 || shown.Gate.Documents[0].Node != design.ID {
		t.Errorf("the document names no step: %+v", shown.Gate.Documents)
	}
	answer := named(w, map[string]any{"digest": w.Gate.Digest, "remark": "Use files.", "draft": got.Draft.Digest, "choices": []any{}, "cause": "other"})
	if said := refusal(e, e.Post(at, at+"/design-answer", answer), "action"); said != "" {
		t.Fatal(said)
	}
	if got, _, _ := discussed(e, at); got.Draft != nil || got.Holds {
		t.Errorf("%+v", got)
	}
	if n := decisions(e, r.ID, "agreement"); n != 1 {
		t.Errorf("%d agreements", n)
	}
}

// A task created from the form takes over what was said about it, whether it is started or filed.
func TestATaskTakesTheTalkOfItsDialog(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]bool{"started": true, "filed": false} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			talks := &talked{}
			serveTalks(e, &machine{e: e}, talks)
			at := "/projects/" + e.Project.ID
			sent := map[string]any{"id": "a", "title": "T", "goal": "G", "priority": 2, "start": start, "talk": "dialog-one"}
			e.Post(at+"/tasks/new", at+"/tasks", body(sent))
			if !slices.Equal(talks.adopted, []string{"a dialog-one"}) {
				t.Errorf("adopted %q", talks.adopted)
			}
		})
	}
}
