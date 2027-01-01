package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// rivalAgent has two tasks rewrite the same line, each in its own way, and keeps both lines where Reel
// tells it that the resolution lost one.
type rivalAgent struct {
	*fakeAgent
	// One attempt at a time: they share the shadow repository.
	mu *sync.Mutex
}

func (a rivalAgent) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// The base of a resolving run is a commit the shadow has not seen.
	gitOut(a.t, a.shadow, nil, "fetch", "-q", req.Tree, "HEAD")
	res := executors.Result{Status: executors.Completed, Kind: req.Output, Model: "fake", RuntimeVersion: "test", TreeHash: "tree"}
	code := filepath.Join(req.Tree, "code.txt")
	switch req.Stage {
	case "implement":
		merged, err := os.ReadFile(code)
		if err != nil {
			a.t.Error(err)
		}
		if slices.ContainsFunc(req.Inputs, func(in executors.Input) bool { return in.Kind == artifacts.Conflict }) {
			// The first resolution keeps its own line alone, and only Reel says so; the repair keeps both.
			kept := "alpha\nbeta\n"
			if strings.Contains(string(merged), "<<<<<<< ") {
				kept = req.Run.Task + "\n"
			}
			put(a.t, code, kept)
			res.Artifact = a.change(req, "Resolved.\n\n## Conflicts\n- code.txt | the line of the task merged first | the line of this one\n")
			break
		}
		put(a.t, code, req.Run.Task+"\n")
		res.Artifact = a.change(req, "The line is rewritten.")
	case "consolidate":
		// The run that resolves the conflict has the document already, and what it makes of it nobody reads.
		doc, summary := filepath.Join(req.Tree, ".ai", "knowledge", req.Run.Task+".md"), "The line"
		if _, err := os.Stat(doc); err == nil {
			summary = "Written after the reading"
		}
		put(a.t, doc, knowledgeDoc(req.Run.Task, "summary: "+summary+".\n"))
		res.Artifact = a.change(req, "Written down.")
	case "re-review":
		said := "---\nresult: passed\nfindings: 0\n---\n# Review\n## Findings\nNone\n"
		for _, in := range req.Inputs {
			if in.Kind != artifacts.Findings {
				continue
			}
			list, err := artifacts.ParseFindings(in.Content)
			if err != nil {
				a.t.Error(err)
			}
			for _, f := range list {
				if f.Status == "fixed" {
					said += "\n## Each repaired finding\n- " + f.ID + " | repaired | both lines stand\n"
				}
			}
		}
		res.Artifact = []byte(said)
	default:
		return a.fakeAgent.Start(ctx, req)
	}
	return done{res}, nil
}

// rivalForge merges for real in the bare repository, so that the second of two pull requests over one
// line conflicts. No check ends before both are open.
type rivalForge struct{ *fakeForge }

func (f rivalForge) git(args ...string) (string, error) {
	out, err := tryGit(f.address, []string{"GIT_AUTHOR_NAME=f", "GIT_AUTHOR_EMAIL=f@example.invalid",
		"GIT_COMMITTER_NAME=f", "GIT_COMMITTER_EMAIL=f@example.invalid"}, args...)
	return strings.TrimSpace(out), err
}

func (f rivalForge) Find(_ context.Context, _ forge.Repository, _, branch string) (forge.PullRequest, bool, error) {
	for i, p := range f.pulls() {
		if p.Head == branch {
			return forge.PullRequest{URL: "https://github.com/owner/name/pull/" + strconv.Itoa(i+1), Number: i + 1}, true, nil
		}
	}
	return forge.PullRequest{}, false, nil
}

func (f rivalForge) State(ctx context.Context, r forge.Repository, account string, number int, required []string) (forge.State, error) {
	s, err := f.fakeForge.State(ctx, r, account, number, required)
	if err != nil || s.Merged {
		return s, err
	}
	if len(f.pulls()) < 2 {
		s.Passed, s.Pending = 0, 1
	}
	_, clash := f.git("merge-tree", "--write-tree", "main", s.Head)
	s.Conflict, s.Base = clash != nil, "main"
	return s, nil
}

func (f rivalForge) Merge(ctx context.Context, r forge.Repository, account string, number int, commit string, _ []string) error {
	tree, err := f.git("merge-tree", "--write-tree", "main", commit)
	if err != nil {
		return forge.ErrConflict
	}
	merge, err := f.git("commit-tree", tree, "-p", "main", "-p", commit, "-m", "Merge a pull request")
	if err == nil {
		_, err = f.git("update-ref", "refs/heads/main", merge)
	}
	if err != nil {
		return err
	}
	return f.MergeUnchecked(ctx, r, account, number, commit)
}

// Two tasks of the autopilot change one line. The second pull request conflicts once the first is
// merged, and Reel has it resolved, read and merged with both lines, with no word of a person.
func TestTheAutopilotResolvesAConflictBetweenTwoTasks(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	repo.checked(t)
	rivals := rivalForge{&fakeForge{address: repo.bare}}
	agent := rivalAgent{newAgent(t, repo), &sync.Mutex{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: rivals,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at, _ := strings.CutSuffix(v.add(repo.path).url, "/settings")
	tasks := jig.Tasks{Now: time.Now}
	for _, id := range []string{"alpha", "beta"} {
		if err := tasks.Create(repo.path, nodes.NewTask{ID: id, Title: id, Goal: "The line says " + id + ".", Class: process.T1}); err != nil {
			t.Fatal(err)
		}
		if err := tasks.Enqueue(repo.path, id, 1); err != nil {
			t.Fatal(err)
		}
	}
	v.post(at+"/settings", at+"/settings/parallel", map[string]string{"value": "2"})
	v.post(at, at+"/autopilot", map[string]string{"to": "free"})

	store, err := sqlite.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var runs []nodes.Run
	var events []journal.Event
	merged := 0
	for deadline := time.Now().Add(patience); merged < 2; time.Sleep(50 * time.Millisecond) {
		merged, events = 0, nil
		if err := store.Read(context.Background(), func(tx nodes.Tx) (err error) {
			if runs, err = tx.Runs(nodes.RunFilter{}); err != nil {
				return err
			}
			for _, r := range runs {
				of, err := tx.RunEvents(nodes.EventFilter{Run: r.ID})
				if err != nil {
					return err
				}
				events = append(events, of...)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Type == nodes.PullMerged {
				merged++
			}
		}
		if time.Now().After(deadline) {
			var said []string
			for _, r := range runs {
				said = append(said, r.Task+" "+string(r.Status)+" "+r.Reason)
			}
			for _, e := range events {
				if strings.HasPrefix(e.Type, "pull.") || strings.HasPrefix(e.Type, "run.") {
					said = append(said, e.Task+" "+e.Type+" "+e.Reason)
				}
			}
			t.Fatalf("not both merged:\n%s", strings.Join(said, "\n"))
		}
	}
	if code := gitOut(t, repo.bare, nil, "show", "main:code.txt"); code != "alpha\nbeta\n" {
		t.Errorf("main holds %q", code)
	}
	for _, id := range []string{"alpha", "beta"} {
		if doc := gitOut(t, repo.bare, nil, "show", "main:.ai/knowledge/"+id+".md"); !strings.Contains(doc, "summary: The line.") {
			t.Errorf("main holds %q", doc)
		}
	}
	if len(runs) != 3 || len(rivals.pulls()) != 2 {
		t.Fatalf("%d runs, %d pull requests: %+v", len(runs), len(rivals.pulls()), runs)
	}
	if lost := slices.DeleteFunc(slices.Clone(events), func(e journal.Event) bool { return e.Type != "conflict.edit_lost" }); len(lost) != 1 || !strings.Contains(lost[0].Reason, "code.txt") {
		t.Errorf("lost: %+v", lost)
	}
	// The last commit of main merged the resolved branch, whose head is itself a merge of two.
	if parents := strings.Fields(gitOut(t, repo.bare, nil, "log", "-1", "--format=%P", "main^2")); len(parents) != 2 {
		t.Errorf("the resolution has %d parents", len(parents))
	}
	for _, e := range events {
		if e.Actor == journal.Person {
			t.Errorf("a person was needed: %s %s", e.Type, e.Reason)
		}
	}
	// Each of the two runs of the request leads to the other on its page.
	last := runs[slices.IndexFunc(runs, func(r nodes.Run) bool { return r.Previous != "" })]
	for id, want := range map[string][2]string{last.ID: {last.Previous, ""}, last.Previous: {"", last.ID}} {
		var run struct {
			Resolves   string `json:"resolves"`
			ResolvedBy string `json:"resolved_by"`
		}
		if err := json.Unmarshal(v.get(at + "/runs/" + id).Props["run"], &run); err != nil || [2]string{run.Resolves, run.ResolvedBy} != want {
			t.Errorf("the page of %s: %+v %v", id, run, err)
		}
	}
}
