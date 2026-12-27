package git

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
)

const boardSection = `board:
  server:
    command: [tracker-mcp, --login, ~/.config/tracker/board.json]
    hosts: [tracker.example.com]
    reads: [~/.config/tracker/board.json]
  columns: [Open, In Progress, In Review, QA, Done]
  policy: forward
  moves:
    started: In Progress
    opened: In Review
    merged: Done
    stages:
      qa: {waiting: QA}
  read:
    tool: get_issue
    arguments: {issueId: "{issue}", limit: 5}
    column: customFields[name=State].value.name
  move:
    tool: update_issue
    arguments: {issueId: "{issue}", customFields: {State: "{column}"}}
`

const stageOutside = "schema: 1\nstages:\n  qa: {signal: person}\n"

func TestTheBoardComesFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + boardSection})
	r.write(".reel/process.yaml", "schema: 1\n")
	got, found, err := Source{}.Board(ctx, r.root, commit)
	if err != nil || !found || got.Digest == "" || len(got.Columns) != 5 || got.Policy != external.Forward || got.Moves.Stages["qa"].Waiting != "QA" {
		t.Fatalf("%+v %v %v", got, found, err)
	}
	if args := got.MoveArguments("FP-1", "QA"); args["issueId"] != "FP-1" || args["customFields"].(map[string]any)["State"] != "QA" || got.ReadArguments("FP-1")["limit"] != 5 {
		t.Errorf("%+v", args)
	}
	for name, files := range map[string]map[string]string{"no file": {"a": "a\n"}, "no section": {".reel/process.yaml": stageOutside}} {
		bare, commit := newRepo(t, files)
		if _, found, err := (Source{}).Board(ctx, bare.root, commit); err != nil || found {
			t.Errorf("%s: %v, %v", name, found, err)
		}
	}
}

// A fault in what the section says stops no run and changes no version of a route: only the settings tell
// of it.
func TestAFaultOfTheBoardStopsNoRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	versions := func(content string) map[process.Class]string {
		t.Helper()
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": content})
		p, err := Source{}.Process(ctx, r.root, commit)
		if err != nil {
			t.Fatalf("a run is stopped: %v", err)
		}
		out := map[process.Class]string{}
		for class, route := range p.Routes {
			out[class] = route.Version
		}
		return out
	}
	want := versions(stageOutside)
	if got := versions(stageOutside + boardSection); !maps.Equal(got, want) {
		t.Errorf("the board changes the version of a route: %v, not %v", got, want)
	}
	for name, c := range map[string]struct{ from, to, says string }{
		"an unknown field":        {"policy: forward", "policy: forward\n  colour: red", "colour"},
		"an unknown field inside": {"tool: get_issue", "tool: get_issue\n    retries: 3", "retries"},
		"a null":                  {"hosts: [tracker.example.com]", "hosts:", "board.server.hosts is null"},
		"an issue without quotes": {`{issueId: "{issue}", limit: 5}`, "{issueId: {issue}}", `"{issue}" in quotes`},
		"another kind":            {"columns: [Open, In Progress, In Review, QA, Done]", "columns: Open", "board"},
		"a column past the list":  {"opened: In Review", "opened: Review", "Review"},
		"a stage of no process":   {"qa: {waiting: QA}", "uat: {waiting: QA}", "uat"},
		"a date":                  {"limit: 5", "limit: 2026-12-27", "limit"},
		"no text at all":          {boardSection, "board:\n", "board is null"},
	} {
		content := strings.Replace(stageOutside+boardSection, c.from, c.to, 1)
		if content == stageOutside+boardSection {
			t.Fatalf("%s: nothing is changed", name)
		}
		if got := versions(content); !maps.Equal(got, want) {
			t.Errorf("%s: the version of a route is another", name)
		}
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": content})
		if _, _, err := (Source{}).Board(ctx, r.root, commit); !errors.Is(err, external.ErrBoard) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// YAML that cannot be read at all stops runs, as anywhere in the file.
	broken, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + "board: [\n"})
	if _, err := (Source{}).Process(ctx, broken.root, commit); !errors.Is(err, process.ErrInvalid) {
		t.Errorf("%v", err)
	}
	if _, _, err := (Source{}).Board(ctx, broken.root, commit); err == nil {
		t.Error("the board of a file that cannot be read is given")
	}
}
