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

const (
	critSpec = "# Specification\n\n## Behaviour\n\n<b>An account</b> is deleted on request.\n\n## Acceptance\n\n| ID | Criterion |\n|---|---|\n| AC-01 | It is gone |\n"
	critAlts = "# Alternatives\n\n## Delete\n\nRemoves the row.\n\n## Recommendation\n\nDelete.\n"
)

type threeShown struct {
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
		Questions []struct{ Text string }
	}
}

// criticalAtTheGate leads a T4 run along its route until its three texts wait.
func criticalAtTheGate(t *testing.T) (*reeltest.Env, nodes.Run) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: processtest.Critical()}
	task(e, "big", process.T4)
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "big", "abc")
	e.Must(err)
	done(e, r.ID, "")
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte(critSpec))
	e.Finish(e.Claim(r.ID).ID, artifacts.Alternatives, []byte(critAlts))
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(designed))
	done(e, r.ID, "findings: 0")
	return e, r
}

func threeOf(e *reeltest.Env, r nodes.Run) (w *threeShown) {
	e.Helper()
	e.Get(path(e, r)).Prop(e, "waiting", &w)
	return w
}

func sentOn(w *threeShown, more map[string]any) string {
	out := map[string]any{"node": w.Node, "stop": w.Stop, "digest": w.Gate.Digest}
	for k, v := range more {
		out[k] = v
	}
	return body(out)
}

type lostOne struct {
	nodes.Content
	digest string
}

func (l lostOne) Get(ctx context.Context, digest string) ([]byte, error) {
	if digest == l.digest {
		return nil, fs.ErrNotExist
	}
	return l.Content.Get(ctx, digest)
}

// AC-08: the page shows all three texts whole, and only a yes to what it shows approves.
func TestThePageShowsTheThreeTexts(t *testing.T) {
	t.Parallel()
	e, r := criticalAtTheGate(t)
	url := e.Serve(e.Deps())
	from := path(e, r)
	w := threeOf(e, r)
	if w == nil || w.Gate == nil || w.Error != "" || len(w.Gate.Documents) != 3 || len(w.Gate.Questions) != 2 {
		t.Fatalf("%+v", w)
	}
	docs := w.Gate.Documents
	for i, kind := range []string{"specification", "alternatives", "design"} {
		if docs[i].Kind != kind || docs[i].Changes != nil {
			t.Errorf("%d: %s %+v", i, docs[i].Kind, docs[i].Changes)
		}
	}
	if docs[0].Text != critSpec || docs[1].Text != critAlts || !strings.HasPrefix(docs[2].Text, designed) {
		t.Errorf("%q", []string{docs[0].Text, docs[1].Text, docs[2].Text})
	}
	record := artifacts.GateTexts{Specification: []byte(docs[0].Text), Alternatives: []byte(docs[1].Text), Design: []byte(docs[2].Text)}
	if w.Gate.Digest != artifacts.Digest(record.Encode()) {
		t.Errorf("the digest does not name what is shown")
	}

	refused := func(route, sent, why string) {
		t.Helper()
		if got := refusal(e, e.Post(from, from+route, sent), "action"); !strings.Contains(got, why) {
			t.Errorf("%s %s: %q", route, sent, got)
		}
	}
	for _, digest := range []string{strings.Repeat("0", 64), artifacts.Digest([]byte(docs[2].Text))} {
		refused("/approve", sentOn(w, map[string]any{"digest": digest}), "documents have changed since they were shown")
	}
	refused("/design-answer", sentOn(w, map[string]any{"remark": "no", "about": "plan", "cause": "other"}), "the specification, the alternatives or the design")
	refused("/design-answer", sentOn(w, map[string]any{"cause": "other", "about": "specification", "choices": []map[string]string{{"id": "Which store?", "choice": "files"}}}), "Say what is to change in the specification")
	if decisions(e, r.ID, "gate") != 0 {
		t.Fatal("a refusal wrote a decision")
	}

	stale := sentOn(w, nil)
	e.Post(from, from+"/design-answer", sentOn(w, map[string]any{"remark": "say who may ask", "about": "specification", "cause": "other"}))
	if stage := e.Node(r.ID).Stage; stage != "specify" {
		t.Fatalf("the run is at %s", stage)
	}
	e.Finish(e.Claim(r.ID).ID, artifacts.Specification, []byte(strings.Replace(critSpec, "on request", "on request of its owner", 1)))
	e.Finish(e.Claim(r.ID).ID, artifacts.Alternatives, []byte(critAlts))
	e.Finish(e.Claim(r.ID).ID, artifacts.Design, []byte(strings.Replace(designed, "A table.", "Two tables.", 1)))
	refused("/approve", stale, "moved on")
	w = threeOf(e, r)
	if w == nil || w.Gate == nil || len(w.Gate.Documents) != 3 {
		t.Fatalf("%+v", w)
	}
	for i, want := range [][]string{{"Behaviour"}, {}, {"Storage"}} {
		c := w.Gate.Documents[i].Changes
		if c == nil || c.Changed == nil || c.Gone == nil || c.Same == nil {
			t.Fatalf("%d: %+v", i, c)
		}
		titles := []string{}
		for _, s := range c.Changed {
			titles = append(titles, s.Title)
		}
		if !slices.Equal(titles, want) || len(c.Gone) != 0 {
			t.Errorf("%d: changed %q, gone %q", i, titles, c.Gone)
		}
	}

	sent := sentOn(w, nil)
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
	if got := decisions(e, r.ID, "gate"); got != 2 {
		t.Errorf("%d decisions at the gate", got)
	}
}

// A gate of T3 shows the design alone, so an answer cannot be about another text.
func TestAnAnswerIsOnATextTheGateShows(t *testing.T) {
	t.Parallel()
	e, r := toTheGate(t, designed)
	e.Serve(e.Deps())
	w := threeOf(e, r)
	if w == nil || w.Gate == nil || len(w.Gate.Documents) != 1 || w.Gate.Documents[0].Kind != "design" {
		t.Fatalf("%+v", w)
	}
	from := path(e, r)
	for _, about := range []string{"specification", "alternatives"} {
		got := refusal(e, e.Post(from, from+"/design-answer", sentOn(w, map[string]any{"remark": "no", "about": about, "cause": "other"})), "action")
		if !strings.Contains(got, "shows no "+about) {
			t.Errorf("%s: %q", about, got)
		}
	}
	if got := refusal(e, e.Post(from, from+"/approve", sentOn(w, map[string]any{"digest": strings.Repeat("0", 64)})), "action"); !strings.Contains(got, "The design has changed since it was shown") {
		t.Errorf("%q", got)
	}
	if decisions(e, r.ID, "gate") != 0 {
		t.Fatal("a refusal wrote a decision")
	}
}

// One text of the three that cannot be read leaves nothing to approve.
func TestAMissingTextOfThreeGivesNoGate(t *testing.T) {
	t.Parallel()
	for _, lost := range []string{critSpec, critAlts, designed} {
		e, r := criticalAtTheGate(t)
		d := e.Deps()
		d.Content = lostOne{e.Content, artifacts.Digest([]byte(lost))}
		e.Serve(d)
		if w := threeOf(e, r); w == nil || w.Gate != nil || !strings.HasPrefix(w.Error, "The documents cannot be read") {
			t.Errorf("%.20q: %+v", lost, w)
		}
	}
}
