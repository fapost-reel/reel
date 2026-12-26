package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
)

// fakeIssues stands for the runtime's step that reads an issue.
type fakeIssues struct {
	// hold keeps a reading going until its context ends, and ending is how long it takes to end then.
	hold   bool
	ending time.Duration
	// after is how many readings are answered at once before one is held.
	after int

	mu             sync.Mutex
	readings       int
	asked, ended   bool
	swept, closing bool
}

func (f *fakeIssues) ReadIssue(ctx context.Context, req tracker.Request) (tracker.Reading, error) {
	f.mu.Lock()
	f.readings++
	held := f.hold && f.readings > f.after
	f.asked = f.asked || f.readings > f.after
	f.mu.Unlock()
	if !held {
		return tracker.Reading{Outcome: tracker.Found, Issue: tracker.Issue{Number: req.Number, Title: "Fix the login"}}, nil
	}
	<-ctx.Done()
	time.Sleep(f.ending)
	f.mu.Lock()
	f.ended = true
	f.mu.Unlock()
	return tracker.Reading{Outcome: tracker.Stopped}, nil
}

func (f *fakeIssues) SweepIssues(context.Context) error { f.note(&f.swept); return nil }

func (f *fakeIssues) CloseIssues() { f.note(&f.closing) }

func (f *fakeIssues) note(what *bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	*what = true
}

func (f *fakeIssues) is(what *bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *what
}

// readingDaemon serves a project with a tracker that the person allowed, and gives the address to ask
// for an issue at.
func readingDaemon(t *testing.T, reader *fakeIssues) (s *server, data string, ask func(context.Context) (string, error)) {
	t.Helper()
	data = sandbox(t)
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, ".reel", "tracker.md"), "---\ncommand: [tracker-mcp]\ntools: [get_issue]\n---\nRead it.\n")
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), "task.issue_pattern: '[A-Z]+-[0-9]+'\n")
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, nil, "commit", "-qm", "a tracker")
	agent := newAgent(t, repo)
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, issues: reader,
		}
	})
	s = start(t, data, "--no-open")
	v := visit(t, data)
	at := strings.TrimSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")
	var shown struct{ State, Digest string }
	if err := json.Unmarshal(v.get(at + "/tasks/new").Props["tracker"], &shown); err != nil || shown.State != "consent" {
		t.Fatalf("%+v %v", shown, err)
	}
	v.post(at+"/tasks/new", at+"/tracker", map[string]string{"digest": shown.Digest})
	token := v.get(at + "/tasks/new").token
	return s, data, func(ctx context.Context) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.origin+at+"/tasks/issue", strings.NewReader(`{"issue":"SRD-12"}`))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Origin", v.origin)
		req.Header.Set("X-CSRF-TOKEN", token)
		res, err := v.client.Do(req)
		if err != nil {
			return "", err
		}
		defer func() { _ = res.Body.Close() }()
		said, err := io.ReadAll(res.Body)
		return string(said), err
	}
}

func TestAnIssueIsReadThroughTheDaemon(t *testing.T) {
	t.Parallel()
	reader := &fakeIssues{}
	_, _, ask := readingDaemon(t, reader)
	said, err := ask(context.Background())
	if err != nil || !strings.Contains(said, `"state":"found"`) {
		t.Fatalf("%s %v", said, err)
	}
	comes(t, "nothing swept what an earlier reading left", func() bool { return reader.is(&reader.swept) })
}

// The daemon's stop ends a reading and closes the database only after its end is written, also when
// that takes longer than a request is given.
func TestStoppingTheDaemonWaitsForAReading(t *testing.T) {
	t.Parallel()
	reader := &fakeIssues{hold: true, ending: 6 * time.Second}
	s, data, ask := readingDaemon(t, reader)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = ask(context.Background())
	}()
	comes(t, "no reading", func() bool { return reader.is(&reader.asked) })
	s.stop()
	<-done
	if !reader.is(&reader.ended) || !reader.is(&reader.closing) {
		t.Errorf("ended %t, closed %t", reader.ended, reader.closing)
	}
	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var said []string
	if err := store.Read(context.Background(), func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for _, e := range events {
			said = append(said, e.Type+" "+e.Reason)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(said, "issue.read stopped") {
		t.Errorf("%q", said)
	}
}

// The daemon's stop ends a check of a task's issue as it ends a reading of the form.
func TestStoppingTheDaemonWaitsForACheck(t *testing.T) {
	t.Parallel()
	reader := &fakeIssues{hold: true, after: 1, ending: 6 * time.Second}
	s, data, ask := readingDaemon(t, reader)
	said, err := ask(context.Background())
	var read struct{ Card string }
	if err != nil || json.Unmarshal([]byte(said), &read) != nil || read.Card == "" {
		t.Fatalf("%s %v", said, err)
	}
	v := visit(t, data)
	var projects []struct{ ID string }
	if err := json.Unmarshal(v.get("/").Props["projects"], &projects); err != nil || len(projects) != 1 {
		t.Fatalf("%v %v", projects, err)
	}
	at := "/projects/" + projects[0].ID
	v.post(at+"/tasks/new", at+"/tasks", map[string]any{
		"id": "SRD-12-login", "title": "Fix the login", "goal": "It changes.", "priority": 4, "card": read.Card,
	})
	token := v.get(at + "/tasks/new").token
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, err := http.NewRequest(http.MethodPost, v.origin+at+"/tasks/SRD-12-login/issue", nil)
		if err != nil {
			return
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Origin", v.origin)
		req.Header.Set("X-CSRF-TOKEN", token)
		if res, err := v.client.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	comes(t, "no check", func() bool { return reader.is(&reader.asked) })
	s.stop()
	<-done
	if !reader.is(&reader.ended) {
		t.Error("the check goes on after the daemon")
	}
	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var stopped int
	if err := store.Read(context.Background(), func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for _, e := range events {
			if e.Type == "issue.read" && e.Reason == "stopped" {
				stopped++
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if stopped != 1 {
		t.Errorf("%d ends of the check", stopped)
	}
}

func TestAPageThatLeavesEndsItsReading(t *testing.T) {
	t.Parallel()
	reader := &fakeIssues{hold: true}
	_, _, ask := readingDaemon(t, reader)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = ask(ctx)
	}()
	comes(t, "no reading", func() bool { return reader.is(&reader.asked) })
	leave()
	<-done
	comes(t, "the reading goes on", func() bool { return reader.is(&reader.ended) })
}

func comes(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}
