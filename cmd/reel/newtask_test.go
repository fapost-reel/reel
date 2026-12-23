package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/executors"
)

// AC-02 and AC-03 through the real door: a task from the form becomes a manual run in the main
// checkout, and while that run is unfinished the next one waits in the queue at its priority.
func TestANewTaskFromThePage(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	agent := newAgent(t, repo)
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	// Adding leads to the project's settings.
	at := strings.TrimSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")

	form := func(id, title string) map[string]any {
		return map[string]any{
			"id": id, "title": title, "goal": "The word is another.", "priority": 2, "start": true,
		}
	}
	first := v.post(at+"/tasks/new", at+"/tasks", form("change-word", "Change the word"))
	if !strings.HasPrefix(first.url, at+"/runs/") {
		t.Fatalf("leads to %s", first.url)
	}
	var runs []struct{ Task, Mode, Status string }
	if err := json.Unmarshal(v.get(first.url).Props["runs"], &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Task != "change-word" || runs[0].Mode != "manual" {
		t.Fatalf("%+v", runs)
	}
	// It is led, in the person's checkout, until it asks for the word on the class it judged.
	v.until(first.url, "waiting", func(r shownRun) bool { return r.Status == "waiting" && r.Need == "class" })
	if got, err := os.ReadFile(filepath.Join(repo.path, "code.txt")); err != nil || string(got) != "before\n" {
		t.Errorf("work began before the class was agreed: %q %v", got, err)
	}
	// "Go on as T1".
	var stop struct {
		Node, Raised string
		Stop         int64
	}
	if err := json.Unmarshal(v.get(first.url).Props["waiting"], &stop); err != nil || stop.Raised != "T1" {
		t.Fatalf("%+v %v", stop, err)
	}
	next := v.post(first.url, first.url+"/class", map[string]any{"node": stop.Node, "stop": stop.Stop, "class": stop.Raised})
	if !strings.HasPrefix(next.url, at+"/runs/") || next.url == first.url {
		t.Fatalf("leads to %s", next.url)
	}
	// It is led, in the person's checkout, until it asks before it sends.
	v.until(next.url, "waiting", func(r shownRun) bool { return r.Status == "waiting" && r.Need != "class" })
	if got, err := os.ReadFile(filepath.Join(repo.path, "code.txt")); err != nil || string(got) == "before\n" {
		t.Errorf("the checkout was not worked in: %q %v", got, err)
	}

	second := v.post(at+"/tasks/new", at+"/tasks", form("change-again", "Change it again"))
	var queued struct {
		ID    string
		Taken bool
	}
	if err := json.Unmarshal(second.Props["queued"], &queued); err != nil {
		t.Fatal(err)
	}
	if second.url != at+"/tasks/new" || queued.ID != "change-again" || !queued.Taken {
		t.Errorf("%s %+v", second.url, queued)
	}

	// What Jig reads.
	folder := filepath.Join(repo.path, ".ai", "workspace", "tasks", "change-again")
	brief, err := os.ReadFile(filepath.Join(folder, "task.md"))
	if want := "# Change it again\n\n## Goal\n\nThe word is another.\n"; err != nil || string(brief) != want {
		t.Errorf("task.md: %q %v", brief, err)
	}
	state, err := os.ReadFile(filepath.Join(folder, "state"))
	for _, line := range []string{"task_id: change-again\n", "status: active\n", "knowledge_consolidated: false\n",
		"route_evidence: required\n", "red_first: required\n", "context_guard: required\n"} {
		if err != nil || !strings.Contains(string(state), line) {
			t.Errorf("state has no %q: %q %v", line, state, err)
		}
	}
	if strings.Contains(string(state), "class") {
		t.Errorf("a class nobody judged: %q", state)
	}
	file, err := os.ReadFile(filepath.Join(repo.path, ".ai", "runtime", "queue"))
	if err != nil || !regexp.MustCompile(`(?m)^item\ttask:change-again\t-\t\d+\t2$`).Match(file) || strings.Contains(string(file), "task:change-word") {
		t.Errorf("the queue: %q %v", file, err)
	}
	queue, err := jig.Tasks{Now: time.Now}.Queue(repo.path)
	if err != nil || len(queue.Items) != 1 || queue.Items[0].ID != "change-again" || queue.Items[0].Why != "" || queue.Items[0].Class != "" {
		t.Errorf("the queue as it is advised: %+v %v", queue, err)
	}
}
