package runs_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/process"
)

type firstProp struct {
	Queue json.RawMessage
	Why   string
}

type firstQueue struct {
	Error, Next string
	Items       []struct{ ID string }
}

// queued files a task and puts it into the queue at a priority.
func queued(e *reeltest.Env, id string, class process.Class, priority int) {
	e.Helper()
	task(e, id, class)
	e.Must(e.Engine.Enqueue(e.Ctx, e.Project.ID, id, priority))
}

func first(e *reeltest.Env) (got firstProp, queue firstQueue) {
	e.Helper()
	page := e.Get("/projects/" + e.Project.ID)
	if page.Status != 200 || page.Component != "Project" {
		e.Fatalf("%d %q", page.Status, page.Component)
	}
	page.Prop(e, "first", &got)
	e.Must(json.Unmarshal(got.Queue, &queue))
	return got, queue
}

func lay(e *reeltest.Env, path, text string) {
	e.Helper()
	full := filepath.Join(e.Project.Path, filepath.FromSlash(path))
	e.Must(os.MkdirAll(filepath.Dir(full), 0o755))
	e.Must(os.WriteFile(full, []byte(text), 0o644))
}

func whyOf(e *reeltest.Env) map[string]string {
	e.Helper()
	var list listed
	getJSON(e, e.URL()+"/projects/"+e.Project.ID+"/tasks", &list)
	out := map[string]string{}
	for _, t := range list.Tasks {
		out[t.ID] = t.Why
	}
	return out
}

// AC-01, AC-02: the queue of a project without runs is the queue page's, and its next task is not
// one Jig or a session holds.
func TestAProjectWithoutRunsShowsItsQueue(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	queued(e, "started", process.T1, 0)
	queued(e, "held", process.T1, 1)
	queued(e, "free", process.T1, 3)
	state := filepath.Join(e.Project.Path, ".ai", "workspace", "tasks", "started", "state")
	b, err := os.ReadFile(state)
	e.Must(err)
	e.Must(os.WriteFile(state, append(b, "branch: task/started\nbase_commit: abc\n"...), 0o644))
	lay(e, ".ai/runtime/taken/held/s1", "command: verify\n")
	serveWith(e, &machine{e: e})

	got, queue := first(e)
	page := e.Get("/projects/" + e.Project.ID + "/queue")
	if string(got.Queue) != string(page.Props["queue"]) {
		t.Errorf("the queue of the page\n%s\nand of the project\n%s", page.Props["queue"], got.Queue)
	}
	if queue.Next != "free" || got.Why != "" || len(queue.Items) != 3 {
		t.Errorf("next %q, why %q, %d items", queue.Next, got.Why, len(queue.Items))
	}
	why := whyOf(e)
	for id, says := range map[string]string{"started": "task/started", "held": "session of Jig"} {
		if !strings.Contains(why[id], says) {
			t.Errorf("the list on %s: %q", id, why[id])
		}
		if err := e.Engine.Tasks.MayStart(e.Project.Path, id); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("a start of %s: %v", id, err)
		}
	}
}

// AC-02: the next task that cannot be started by hand says why, as the list of tasks does.
func TestTheNextTaskSaysWhyItCannotBeRun(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		class   process.Class
		machine *machine
		says    string
	}{
		"no route":   {class: process.T3, machine: &machine{}, says: "No route for class T3"},
		"no commit":  {class: process.T1, machine: &machine{noHead: errors.New("unborn")}, says: "no commit"},
		"no machine": {class: process.T1, says: "This Reel starts no runs."},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			queued(e, "next", c.class, 3)
			d := e.Deps()
			if c.machine != nil {
				c.machine.e = e
				d.Machine = c.machine
			}
			e.Serve(d)
			got, queue := first(e)
			if queue.Next != "next" || !strings.Contains(got.Why, c.says) {
				t.Fatalf("next %q, why %q", queue.Next, got.Why)
			}
			if c.machine != nil && got.Why != whyOf(e)["next"] {
				t.Errorf("why %q, the list %q", got.Why, whyOf(e)["next"])
			}
		})
	}
}

// AC-03: a queue that cannot be read is words on a page that works.
func TestAProjectWithoutRunsAndAQueueThatCannotBeRead(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	queued(e, "a", process.T1, 3)
	lay(e, ".ai/runtime/queue", "# jig queue 2\n")
	serveWith(e, &machine{e: e})
	got, queue := first(e)
	if !strings.Contains(queue.Error, "cannot be read") || queue.Next != "" || got.Why != "" {
		t.Errorf("%+v, why %q", queue, got.Why)
	}
}

// AC-04: a project with a run has no such prop.
func TestAProjectWithARunHasNoQueueOnItsPage(t *testing.T) {
	t.Parallel()
	e := reeltest.New(t)
	run := e.Start("busy")
	serveWith(e, &machine{e: e})
	for _, path := range []string{"", "/runs/" + run.ID} {
		page := e.Get("/projects/" + e.Project.ID + path)
		if _, ok := page.Props["first"]; ok || page.Props["run"] == nil {
			t.Errorf("%q: %s", path, page.Props["first"])
		}
	}
	// A page that had no run asks for both: it is led to the run's page.
	version := e.Get("/projects/" + e.Project.ID).Version
	page := e.Get("/projects/"+e.Project.ID, "X-Inertia: true", "X-Inertia-Version: "+version,
		"X-Inertia-Partial-Component: Project", "X-Inertia-Partial-Data: first,run")
	if _, ok := page.Props["first"]; ok || page.Status != 200 || page.Props["run"] == nil || !strings.HasSuffix(page.URL, "/runs/"+run.ID) {
		t.Errorf("%d %q %v", page.Status, page.URL, page.Props)
	}
}
