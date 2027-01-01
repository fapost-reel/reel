package runs_test

import (
	"context"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// A discovery or a design that asks for another class is shown with the class and the reason.
func TestADesignThatAsksForAnotherClassSaysWhichAndWhy(t *testing.T) {
	t.Parallel()
	const asks = "---\nclass: T2\nclass_reason: one file\n---\n# Found\n"
	for _, c := range []struct {
		kind    artifacts.Kind
		content string
	}{
		{artifacts.Discovery, asks},
		{artifacts.Design, asks + "\n## Gate questions\n\nNone.\n"},
	} {
		e := reeltest.New(t)
		e.Engine.Source = &processtest.Source{Proc: processtest.Gated()}
		task(e, "big", process.T3)
		r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "big", "abc")
		e.Must(err)
		if c.kind == artifacts.Design {
			e.Finish(e.Claim(r.ID).ID, artifacts.Discovery, []byte("# Found\n"))
		}
		e.Finish(e.Claim(r.ID).ID, c.kind, []byte(c.content))
		e.Serve(e.Deps())
		w := shownWaiting(e, e.Get(path(e, r)))
		if w == nil || w.Need != "class" || w.Raised != "T2" || w.Why != "one file" || !w.Higher {
			t.Errorf("%s: %+v", c.kind, w)
		}
	}
}

const designed = "# Design\n\nThe shape.\n\n## Storage\n\nA table.\n\n## Gate questions\n\n### Which store?\nBoth work.\n- sqlite\n- files\n" +
	"Recommended: sqlite, it is there already\n\n### A page?\nRecommended: yes\n"

type gateShown struct {
	Need, Stage, Node, Error string
	Stop                     int64
	Gate                     *struct {
		Digest    string
		Documents []struct {
			Kind, Text string
			Changes    *struct {
				Changed    []struct{ Title, Text string }
				Same, Gone []string
			}
		}
		Questions []struct {
			Text, Context, Recommended string
			Options                    []string
		}
	}
}

type approval struct{ By, At string }

func gateOf(e *reeltest.Env, r nodes.Run) (w *gateShown, by *approval) {
	e.Helper()
	page := e.Get(path(e, r))
	page.Prop(e, "waiting", &w)
	var run struct{ Approved *approval }
	page.Prop(e, "run", &run)
	return w, run.Approved
}

// toTheGate leads a T3 run along the gated route until its design waits.
func toTheGate(t *testing.T, design string) (*reeltest.Env, nodes.Run) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Gated()}
	task(e, "big", process.T3)
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "big", "abc")
	e.Must(err)
	done(e, r.ID, "")
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(design))
	done(e, r.ID, "findings: 0")
	return e, r
}

func named(w *gateShown, more map[string]any) string {
	out := map[string]any{"node": w.Node, "stop": w.Stop}
	for k, v := range more {
		out[k] = v
	}
	return body(out)
}

// The gate shows the whole text, however long, with its questions, and nothing changed the first time.
func TestTheGateShowsTheWholeDesign(t *testing.T) {
	t.Parallel()
	long := strings.Replace(designed, "A table.", "A table.\n\n"+strings.Repeat("<b>a long line</b> of the design\n", 8000), 1)
	e, r := toTheGate(t, long)
	e.Serve(e.Deps())
	w, by := gateOf(e, r)
	if w == nil || w.Need != "gate" || w.Stage != "" || w.Gate == nil || w.Error != "" || by != nil {
		t.Fatalf("%+v %+v", w, by)
	}
	g := w.Gate
	if len(g.Documents) != 1 || g.Documents[0].Kind != "design" {
		t.Fatalf("%d documents", len(g.Documents))
	}
	d := g.Documents[0]
	if !strings.HasPrefix(d.Text, long) || g.Digest != artifacts.Digest([]byte(d.Text)) || d.Changes != nil {
		t.Errorf("%d bytes of %d, %+v", len(d.Text), len(long), d.Changes)
	}
	q := g.Questions
	if len(q) != 2 || q[0].Text != "Which store?" || q[0].Context != "Both work." || !slices.Equal(q[0].Options, []string{"sqlite", "files"}) ||
		q[0].Recommended != "sqlite, it is there already" || q[1].Options == nil || len(q[1].Options) != 0 {
		t.Errorf("%+v", q)
	}
}

// A second press, a second tab, a page from before a rework and another digest approve nothing.
func TestAStalePageApprovesNothing(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, designed)
	url := e.Serve(e.Deps())
	w, _ := gateOf(e, r)
	from := path(e, r)
	refused := func(route, sent, why string) {
		t.Helper()
		if got := refusal(e, e.Post(from, from+route, sent), "action"); !strings.Contains(got, why) {
			t.Errorf("%s %s: %q", route, sent, got)
		}
	}
	refused("/approve", named(w, map[string]any{"digest": strings.Repeat("0", 64)}), "changed since it was shown")
	refused("/design-answer", named(w, map[string]any{"digest": strings.Repeat("0", 64), "remark": "no", "cause": "other"}), "changed since it was shown")
	if decisions(e, r.ID, "gate") != 0 {
		t.Fatal("a refusal wrote a decision")
	}

	// The page is from before the answer and the design written after it.
	stale := named(w, map[string]any{"digest": w.Gate.Digest})
	e.Post(from, from+"/design-answer", named(w, map[string]any{"digest": w.Gate.Digest, "remark": "say more", "cause": "other"}))
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(strings.Replace(designed, "A table.", "Two tables.", 1)))
	refused("/approve", stale, "moved on")
	w, _ = gateOf(e, r)

	sent := named(w, map[string]any{"digest": w.Gate.Digest})
	first := press(e, url, from, from+"/approve", sent)
	second := press(e, url, from, from+"/approve", sent)
	var wg sync.WaitGroup
	for _, p := range []func() (int, string, error){first, second} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := p(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	e.Browser()
	refused("/approve", sent, "moved on")
	// The answer of before and one approval.
	if got := decisions(e, r.ID, "gate"); got != 2 {
		t.Errorf("%d decisions at the gate", got)
	}
	if _, by := gateOf(e, r); by == nil || by.By != "person" || by.At == "" {
		t.Errorf("%+v", by)
	}
}

// An answer is never a yes: an empty or too long one is refused, and the next gate shows what changed.
func TestAnAnswerAtTheGateSendsTheDesignBack(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, designed)
	e.Serve(e.Deps())
	w, _ := gateOf(e, r)
	from := path(e, r)
	answer := func(more map[string]any) string {
		t.Helper()
		more["digest"] = w.Gate.Digest
		if _, named := more["cause"]; !named {
			more["cause"] = "wrong_result"
		}
		return refusal(e, e.Post(from, from+"/design-answer", named(w, more)), "action")
	}
	choice := func(id, c string) []map[string]string { return []map[string]string{{"id": id, "choice": c}} }
	for why, more := range map[string]map[string]any{
		"Change a choice or write a remark": {"choices": []any{}, "remark": "  "},
		"every question an answer":          {"choices": choice("Which store?", " ")},
		"4000 characters":                   {"remark": strings.Repeat("ю", 4001)},
		"Shorten each answer":               {"choices": choice("Which store?", strings.Repeat("a", 4001))},
		"has no question":                   {"choices": choice("Which colour?", "red")},
		"why it is sent back":               {"remark": "no", "cause": ""},
	} {
		if got := answer(more); !strings.Contains(got, why) {
			t.Errorf("%q: %q", why, got)
		}
	}
	if decisions(e, r.ID, "gate") != 0 {
		t.Fatal("a refusal wrote a decision")
	}
	if got := answer(map[string]any{"choices": choice("Which store?", "files"), "remark": strings.Repeat("ю", 4000)}); got != "" {
		t.Fatal(got)
	}
	if stage := e.Node(r.ID).Stage; stage != "design" {
		t.Fatalf("the run is at %s", stage)
	}
	again := strings.Replace(designed, "A table.", "Files in a folder.", 1)
	again = strings.Replace(again, "# Design\n\nThe shape.\n\n", "# Design\n\nThe shape.\n\n## Cost\n\nSmall.\n\n", 1)
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(again))
	w, by := gateOf(e, r)
	if w == nil || w.Gate == nil || w.Gate.Documents[0].Changes == nil || by != nil {
		t.Fatalf("%+v", w)
	}
	c := w.Gate.Documents[0].Changes
	var changed []string
	for _, s := range c.Changed {
		changed = append(changed, s.Title)
	}
	if !slices.Equal(changed, []string{"Cost", "Storage"}) || !strings.Contains(c.Changed[1].Text, "Files in a folder.") ||
		!slices.Equal(c.Same, []string{"the opening", "Gate questions", "Design check"}) || c.Gone == nil || len(c.Gone) != 0 {
		t.Errorf("%+v", c)
	}
}

// Without stops Reel says yes, and the run says that it was Reel.
func TestARunWithoutStopsSaysThatReelApproved(t *testing.T) {
	t.Parallel()
	for _, findings := range []string{"0", "1"} {
		reelApproves(t, findings)
	}
}

func reelApproves(t *testing.T, findings string) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Gated()}
	task(e, "big", process.T3)
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "big", "abc", t.TempDir())
	e.Must(err)
	done(e, r.ID, "")
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(designed))
	done(e, r.ID, "findings: "+findings)
	if findings != "0" {
		e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(designed+"\n## Design check\n\n- 1 | rejected | it cannot happen\n"))
	}
	e.Serve(e.Deps())
	if w, by := gateOf(e, r); w != nil || by == nil || by.By != "reel" {
		t.Errorf("%+v %+v", w, by)
	}
	// The run's own list of what was decided says it in words, not with the digest of the text.
	if findings != "0" {
		return
	}
	var run struct {
		History []struct{ Kind, Choice, Reason string }
	}
	e.Get(path(e, r)).Prop(e, "run", &run)
	decided := run.History
	at := slices.IndexFunc(decided, func(d struct{ Kind, Choice, Reason string }) bool { return d.Kind == "gate" })
	if at < 0 || decided[at].Choice != "approved" || !strings.HasPrefix(decided[at].Reason, "2 recommendations taken") {
		t.Errorf("%+v", decided)
	}
}

type lostContent struct{ nodes.Content }

func (lostContent) Get(context.Context, string) ([]byte, error) { return nil, fs.ErrNotExist }

// What cannot be read says so and cannot be approved: there is no digest to send.
func TestADesignThatCannotBeReadCannotBeApproved(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, designed)
	d := e.Deps()
	d.Content = lostContent{e.Content}
	e.Serve(d)
	w, _ := gateOf(e, r)
	if w == nil || w.Gate != nil || !strings.HasPrefix(w.Error, "The design cannot be read") {
		t.Fatalf("%+v", w)
	}
}

// A route that cannot start is as none, and says why; a gated one shows its gate as a step.
func TestARouteThatCannotStartIsNoRoute(t *testing.T) {
	t.Parallel()
	for _, gated := range []bool{false, true} {
		e := reeltest.New(t)
		proc := processtest.Classes()
		if gated {
			proc = processtest.Gated()
		}
		e.Engine.Source = &processtest.Source{Proc: proc}
		task(e, "big", process.T3)
		d := e.Deps()
		d.Machine = &machine{e: e}
		url := e.Serve(d)
		var got listed
		getJSON(e, url+"/projects/"+e.Project.ID+"/tasks", &got)
		if len(got.Tasks) != 1 || gated != (got.Tasks[0].Why == "") ||
			!gated && !strings.HasPrefix(got.Tasks[0].Why, "The route of T3 writes a change") {
			t.Errorf("gated %v: %+v", gated, got.Tasks)
		}
		var routes struct {
			Classes []struct {
				Class, Why string
				Stages     []struct {
					Name     string
					Executor struct{ Runtime string }
				}
				Lean []struct{ Name string }
			}
		}
		e.Get("/projects/"+e.Project.ID+"/tasks/new").Prop(e, "routes", &routes)
		found := false
		for _, c := range routes.Classes {
			if c.Class != "T3" {
				continue
			}
			found = true
			var names []string
			for _, s := range c.Stages {
				names = append(names, s.Name)
				if (s.Name == "gate") != (s.Executor.Runtime == "person") {
					t.Errorf("%+v", s)
				}
			}
			at := slices.Index(names, "gate")
			switch {
			case gated && (c.Why != "" || at < 0 || names[at+1] != "implement"):
				t.Errorf("%q %q", names, c.Why)
			case !gated && (len(names) != 0 || len(c.Lean) != 0 || !strings.Contains(c.Why, "no design before it")):
				t.Errorf("%q %q", names, c.Why)
			}
		}
		if !found {
			t.Errorf("gated %v: no route of T3 in %+v", gated, routes.Classes)
		}
	}
}

// A higher class whose route cannot start is not offered, and the reason is said.
func TestAHigherClassThatCannotStartIsNotOffered(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Classes()}
	task(e, "small", process.T2)
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "small", "abc")
	e.Must(err)
	done(e, r.ID, "class: T3\nclass_reason: a new boundary")
	e.Serve(e.Deps())
	page := e.Get(path(e, r))
	var w struct {
		Higher bool
		Error  string
	}
	page.Prop(e, "waiting", &w)
	if w.Higher || !strings.HasPrefix(w.Error, "No run of T3 can start: the route of T3 writes a change") {
		t.Errorf("%+v", w)
	}
}

// The route of T3 has no specification: its design states the criteria.
func TestTheCriteriaOfADesignAreShown(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, strings.Replace(designed, "## Gate questions", "## Acceptance\n\n| | Criterion | Check |\n|---|---|---|\n| AC-01 | An order is found by its note | a test |\n\n## Gate questions", 1))
	e.Serve(e.Deps())
	run, _, _ := judgedPage(e, path(e, r))
	if run.Criteria.Source != "design" || !slices.Equal(run.Criteria.Items, []string{"AC-01: An order is found by its note"}) {
		t.Errorf("%+v", run.Criteria)
	}
}
