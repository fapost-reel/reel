package runs_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

type judgedRun struct {
	ID, Class, Previous, Next string
	Judged                    *struct{ Class, Reason, By string }
	Criteria                  struct {
		Items         []string
		Source, Error string
	}
	Stages []struct {
		Name  string
		Nodes []struct{ From string }
	}
}

type classWaiting struct {
	Need, Raised, Why, Node, Error string
	Stop                           int64
	Higher                         bool
	Classes                        []string
}

func judgedPage(e *reeltest.Env, url string) (run judgedRun, w *classWaiting, list []string) {
	e.Helper()
	page := e.Get(url)
	page.Prop(e, "run", &run)
	page.Prop(e, "waiting", &w)
	var runs []struct{ ID string }
	page.Prop(e, "runs", &runs)
	for _, r := range runs {
		list = append(list, r.ID)
	}
	return run, w, list
}

// unclassed starts a manual run of a task with no class and lets the agent judge it.
func unclassed(t *testing.T, proc process.Process, class string) (*reeltest.Env, nodes.Run) {
	t.Helper()
	e := reeltest.New(t)
	e.Engine.Source = &processtest.Source{Proc: proc}
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A change", Goal: "It changes."}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "a", "abc")
	e.Must(err)
	done(e, r.ID, "class: "+class+"\nclass_reason: it crosses components")
	return e, r
}

func chooseBody(w *classWaiting, class string) string {
	return `{"node":"` + w.Node + `","stop":` + strconv.FormatInt(w.Stop, 10) + `,"class":"` + class + `"}`
}

// AC-03: the class a person chooses before any code picks the route.
func TestAPersonChoosesTheClass(t *testing.T) {
	t.Parallel()
	e, r := unclassed(t, processtest.Gated(), "T1")
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID

	run, w, _ := judgedPage(e, path(e, r))
	if w == nil || w.Need != "class" || w.Raised != "T1" || w.Why != "it crosses components" || !w.Higher {
		t.Fatalf("%+v", w)
	}
	if !slices.Equal(w.Classes, []string{"T0", "T1", "T2", "T3"}) {
		t.Errorf("classes with a route: %q", w.Classes)
	}
	if run.Judged != nil || run.Next != "" || run.Previous != "" || len(run.Criteria.Items) != 0 || run.Criteria.Source != "" {
		t.Errorf("%+v", run)
	}

	page := e.Post(path(e, r), path(e, r)+"/class", chooseBody(w, "T2"))
	if said := refusal(e, page, "action"); said != "" {
		t.Fatal(said)
	}
	runs := allRuns(e)
	if len(runs) != 2 {
		t.Fatalf("%d runs", len(runs))
	}
	next := runs[1]
	if page.URL != at+"/runs/"+next.ID || next.Class != process.T2 {
		t.Fatalf("%s %s %q", page.URL, next.ID, next.Class)
	}
	run, _, list := judgedPage(e, path(e, next))
	if run.Judged == nil || run.Judged.Class != "T2" || run.Judged.By != "person" || run.Judged.Reason != "a person chose it; the agent judged T1: it crosses components" {
		t.Errorf("%+v", run.Judged)
	}
	if run.Previous != r.ID || run.Next != "" || len(run.Stages) < 2 || run.Stages[1].Name != "plan" {
		t.Fatalf("%+v", run)
	}
	// The first stage of the route is made for the first time, not again.
	if len(run.Stages[0].Nodes) != 1 || run.Stages[0].Nodes[0].From != "" {
		t.Errorf("%+v", run.Stages[0])
	}
	// The run that judged is reached by the link and is not a second line of the list.
	if !slices.Equal(list, []string{next.ID}) {
		t.Errorf("the list: %q", list)
	}
	old, _, list := judgedPage(e, path(e, r))
	if old.ID != r.ID || old.Next != next.ID || old.Judged == nil || !slices.Equal(list, []string{next.ID}) {
		t.Errorf("%+v %q", old, list)
	}
}

func TestAChoiceThatIsRefused(t *testing.T) {
	t.Parallel()
	e, r := unclassed(t, processtest.Process(process.T1), "T3")
	e.Serve(e.Deps())
	_, w, _ := judgedPage(e, path(e, r))
	if w == nil || w.Raised != "T3" || w.Higher || !slices.Equal(w.Classes, []string{"T1"}) {
		t.Fatalf("%+v", w)
	}
	for class, want := range map[string]string{"T3": "no route for the class T3", "T9": "is no class"} {
		page := e.Post(path(e, r), path(e, r)+"/class", chooseBody(w, class))
		if said := refusal(e, page, "action"); !strings.Contains(said, want) {
			t.Errorf("%s: %q", class, said)
		}
	}
	stale := *w
	stale.Stop++
	page := e.Post(path(e, r), path(e, r)+"/class", chooseBody(&stale, "T1"))
	if said := refusal(e, page, "action"); !strings.Contains(said, "has moved on") {
		t.Errorf("%q", said)
	}
	if len(allRuns(e)) != 1 {
		t.Errorf("%d runs", len(allRuns(e)))
	}
}

const specified = "# Spec\n\n## Acceptance\n\n| ID | Criterion |\n|---|---|\n| AC-01 | The sum is shown |\n| AC-02 | It is <b>rounded</b> |\n"

func TestTheCriteriaOfARun(t *testing.T) {
	t.Parallel()
	e, r := unclassed(t, processtest.Classes(), "T1")
	e.Serve(e.Deps())
	_, w, _ := judgedPage(e, path(e, r))
	e.Post(path(e, r), path(e, r)+"/class", chooseBody(w, "T1"))
	next := allRuns(e)[1]
	run, _, _ := judgedPage(e, path(e, next))
	if run.Judged == nil || run.Judged.By != "agent" || run.Criteria.Source != "" || len(run.Criteria.Items) != 0 {
		t.Errorf("%+v", run)
	}
	e.Finish(e.Claim(next.ID).ID, artifacts.Specification, []byte(specified))
	run, _, _ = judgedPage(e, path(e, next))
	want := []string{"AC-01: The sum is shown", "AC-02: It is <b>rounded</b>"}
	if run.Criteria.Source != "specification" || !slices.Equal(run.Criteria.Items, want) || run.Criteria.Error != "" {
		t.Errorf("%+v", run.Criteria)
	}

	d := e.Deps()
	d.Content = lost{}
	e.Serve(d)
	run, _, _ = judgedPage(e, path(e, next))
	if run.Criteria.Error == "" || len(run.Criteria.Items) != 0 || run.Criteria.Source != "specification" {
		t.Errorf("%+v", run.Criteria)
	}
}

// A task written before the criteria left the form keeps the ones of its brief, and came with its
// class, so nothing is said of who judged it.
func TestTheCriteriaOfAnOldBrief(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{
		ID: "old", Title: "An old one", Class: process.T1,
		Goal: "It changes.\n\n## Acceptance criteria\n\n- The total is right\n- The export has it",
	}))
	r, err := e.Engine.StartManual(e.Ctx, e.Project.ID, "old", "abc")
	e.Must(err)
	e.Serve(e.Deps())
	run, _, _ := judgedPage(e, path(e, r))
	if run.Judged != nil || run.Criteria.Source != "brief" || !slices.Equal(run.Criteria.Items, []string{"The total is right", "The export has it"}) {
		t.Errorf("%+v", run)
	}
}

type lost struct{}

func (lost) Put(context.Context, []byte) (string, error) { return "", errors.New("lost") }
func (lost) Get(context.Context, string) ([]byte, error) { return nil, errors.New("lost") }
