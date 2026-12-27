package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// boardBranch is a default branch that describes a board, or does not.
type boardBranch struct {
	mainBranch
	setup external.Setup
	none  bool
	err   error
}

func (b *boardBranch) Board(context.Context, string, string) (external.Setup, bool, error) {
	return b.setup, !b.none, b.err
}

func boardOf(t *testing.T, policy external.Policy) external.Setup {
	t.Helper()
	d := external.DeclaredBoard{
		Server:  external.BoardServer{Command: []string{"tracker-mcp", "--login", "~/.config/tracker/board.json"}, Hosts: []string{"tracker.example.com"}, Reads: []string{"~/.config/tracker/board.json"}},
		Columns: []string{"Open", "In Progress", "Done"}, Policy: policy,
		Moves: external.BoardMoves{Started: "In Progress", Merged: "Done", Stages: map[string]external.StageMoves{"qa": {Waiting: "In Progress", Ended: "Done"}}},
	}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get_issue", map[string]any{"issueId": "{issue}", "fields": "<a&b>"}, "state"
	d.Move.Tool, d.Move.Arguments = "update_issue", map[string]any{"issueId": "{issue}", "State": "{column}"}
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type boardAnswer struct {
	Error    string
	Standing bool
	Board    *struct {
		Found, Allowed          bool
		Problem, Digest, Policy string
		AllowedAt               *string
		Command, Hosts, Reads   []string
		Columns                 []string
		Moves                   []struct{ Event, Stage, Column string }
		Read, Move              struct{ Tool, Arguments, Column string }
	}
}

// All that the yes covers is on the page, and the yes names the digest of what was shown.
func TestABoardIsAllowedAsItWasShown(t *testing.T) {
	e := reeltest.New(t)
	branch := &boardBranch{setup: boardOf(t, external.Forward)}
	d := e.Deps()
	d.Boards = &lead.Leader{Engine: e.Engine, Bases: branch, BoardSource: branch}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	read := func() (out boardAnswer) {
		t.Helper()
		response, err := e.Client().Get(url + at + "/board")
		e.Must(err)
		defer response.Body.Close()
		e.Must(json.NewDecoder(response.Body).Decode(&out))
		return out
	}
	allowed := func() (digest string) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
			p, err := tx.Project(e.Project.ID)
			digest = p.BoardDigest
			return err
		}))
		return digest
	}

	shown := read().Board
	if shown == nil || !shown.Found || shown.Allowed || shown.Policy != "forward" || len(shown.Command) != 3 || len(shown.Hosts) != 1 ||
		len(shown.Reads) != 1 || len(shown.Columns) != 3 || shown.Read.Column != "state" || shown.Read.Tool != "get_issue" || shown.Move.Tool != "update_issue" {
		t.Fatalf("%+v", shown)
	}
	if !strings.Contains(shown.Read.Arguments, `"fields": "<a&b>"`) || !strings.Contains(shown.Move.Arguments, `"State": "{column}"`) {
		t.Errorf("the calls are not word for word: %s, %s", shown.Read.Arguments, shown.Move.Arguments)
	}
	var moves []string
	for _, m := range shown.Moves {
		moves = append(moves, fmt.Sprintf("%s %s %s", m.Event, m.Stage, m.Column))
	}
	if !slices.Equal(moves, []string{"started  In Progress", "waiting qa In Progress", "ended qa Done", "merged  Done"}) {
		t.Errorf("%q", moves)
	}

	branch.setup = boardOf(t, external.Free)
	page := e.Post(at, at+"/board/allow", `{"digest":"`+shown.Digest+`"}`)
	if got := refusal(e, page, "action"); got == "" || allowed() != "" {
		t.Errorf("the old text was allowed: %q, %q", got, allowed())
	}
	now := read().Board
	e.Post(at, at+"/board/allow", `{"digest":"`+now.Digest+`"}`)
	if got := read(); allowed() != now.Digest || !got.Standing || !got.Board.Allowed || got.Board.AllowedAt == nil || strings.HasPrefix(*got.Board.AllowedAt, "0001") {
		t.Fatalf("%q, %+v", allowed(), got)
	}

	// A yes to a text the branch does not hold any more can be taken back, also when it cannot be read.
	branch.setup, branch.err = external.Setup{}, fmt.Errorf("%w: policy: write forward, ask or free", external.ErrBoard)
	if got := read(); !got.Standing || got.Board.Allowed || !strings.Contains(got.Board.Problem, "write forward") {
		t.Errorf("%+v", got)
	}
	branch.err = errors.New("no such commit")
	if got := read(); !got.Standing || got.Board != nil || got.Error == "" {
		t.Errorf("%+v", got)
	}
	e.Post(at, at+"/board/off", `{}`)
	if allowed() != "" {
		t.Error("still allowed")
	}
	branch.err, branch.none = nil, true
	if got := read(); got.Standing || got.Board == nil || got.Board.Found || got.Board.Problem != "" {
		t.Errorf("%+v", got)
	}
}

func TestAReelThatMovesNoCardsSaysSo(t *testing.T) {
	e := reeltest.New(t)
	url := e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	response, err := e.Client().Get(url + at + "/board")
	e.Must(err)
	defer response.Body.Close()
	var out boardAnswer
	e.Must(json.NewDecoder(response.Body).Decode(&out))
	if out.Error == "" || out.Board != nil {
		t.Errorf("%+v", out)
	}
	if got := refusal(e, e.Post(at, at+"/board/allow", `{"digest":"x"}`), "action"); got == "" {
		t.Error("allowed all the same")
	}
}
