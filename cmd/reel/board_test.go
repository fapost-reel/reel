package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
)

// fakeBoard stands for a team's board behind the project's server.
type fakeBoard struct {
	mu     sync.Mutex
	column string
	swept  bool
	opened int
}

func (b *fakeBoard) Sweep(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.swept = true
	return nil
}

func (b *fakeBoard) Open(context.Context, external.Setup, []string) (external.Cards, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened++
	return b, nil
}

func (b *fakeBoard) Column(context.Context, string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.column, nil
}

func (b *fakeBoard) Move(_ context.Context, _, column string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.column = column
	return nil
}

func (b *fakeBoard) Close(context.Context) error { return nil }

func (b *fakeBoard) is(column string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.column == column
}

// The board of the default branch reaches the page, a yes there reaches the loop, and the card follows the
// run of its issue as far as the pull request.
func TestACardFollowsItsRunThroughTheDaemon(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), "task.issue_pattern: '[A-Z]+-[0-9]+'\n")
	put(t, filepath.Join(repo.path, ".reel", "process.yaml"), `schema: 1
board:
  server: {command: [tracker-mcp]}
  columns: [Open, In Progress, In Review]
  policy: forward
  moves: {started: In Progress, opened: In Review}
  read: {tool: get_issue, arguments: {id: "{issue}"}, column: state}
  move: {tool: update_issue, arguments: {id: "{issue}", state: "{column}"}}
`)
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, nil, "commit", "-qm", "a board")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	board := &fakeBoard{column: "Open"}
	agent := newAgent(t, repo)
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, board: board, poll: 20 * time.Millisecond, watchPoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "SRD-12-word")
	var shown struct {
		Error string
		Board *struct {
			Problem, Digest string
			Allowed         bool
		}
	}
	res, err := v.client.Get(v.origin + at + "/settings/board")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(&shown); err != nil || shown.Board == nil || shown.Board.Digest == "" || shown.Board.Allowed {
		t.Fatalf("%+v %v", shown, err)
	}
	v.post(at+"/settings", at+"/settings/board/allow", map[string]string{"digest": shown.Board.Digest})
	runAt := v.post(at, at+"/runs", map[string]string{"task": "SRD-12-word"}).url
	comes(t, "the card does not move at the start", func() bool { return board.is("In Progress") })
	v.seeAndSend(runAt)
	comes(t, "the card does not move with the pull request", func() bool { return board.is("In Review") })
	var run struct {
		Card *struct{ Issue, Column string }
	}
	comes(t, "the page does not say where the card is", func() bool {
		if err := json.Unmarshal(v.get(runAt).Props["run"], &run); err != nil {
			t.Fatal(err)
		}
		return run.Card != nil && run.Card.Issue == "SRD-12" && run.Card.Column == "In Review"
	})
	if board.mu.Lock(); !board.swept {
		t.Error("nothing swept what an earlier Reel left")
	}
	board.mu.Unlock()
}
