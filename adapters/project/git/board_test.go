package git

import (
	"context"
	"errors"
	"maps"
	"slices"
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

const boardOverHTTP = `board:
  http:
    address: https://team.youtrack.cloud
    auth: {header: Authorization, prefix: "Bearer "}
    who: {get: "/api/users/me?fields=login", name: login}
  ids: {Open: 0123, In Progress: b, In Review: c, QA: d, Done: e}
  columns: [Open, In Progress, In Review, QA, Done]
  policy: forward
  moves: {started: In Progress}
  read:
    get: /api/issues/{issue}?fields=customFields(name,value(name))
    column: customFields[name=State].value.name
  move:
    post: /api/issues/{issue}
    body:
      customFields:
        - {name: State, $type: StateIssueCustomField, value: {name: "{column}", id: "{column_id}"}}
`

// AC-01: the requests of a board stand in the same section as a server would.
func TestABoardOverHTTPComesFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + boardOverHTTP})
	got, found, err := Source{}.Board(ctx, r.root, commit)
	if err != nil || !found {
		t.Fatalf("%v %v", found, err)
	}
	if move, err := got.MoveRequest("FP-1", external.Standing{}, "Open"); err != nil || move.Method != "POST" || move.URL != "https://team.youtrack.cloud/api/issues/FP-1" ||
		string(move.Body) != `{"customFields":[{"$type":"StateIssueCustomField","name":"State","value":{"id":"0123","name":"Open"}}]}` {
		t.Errorf("%+v %s %v", move, move.Body, err)
	}
	for name, c := range map[string]struct{ from, to, says string }{
		"a mark without quotes":   {`name: "{column}"`, "name: {column}", `"{column}" in quotes`},
		"an unknown field":        {"    who:", "    timeout: 5\n    who:", "timeout"},
		"an unknown field inside": {"name: login}", "name: login, id: x}", "id"},
		"a null":                  {"  ids: {Open: 0123, In Progress: b, In Review: c, QA: d, Done: e}", "  ids:", "board.ids is null"},
		"a server too":            {"  http:", "  server: {command: [tracker-mcp]}\n  http:", "server or http"},
	} {
		content := strings.Replace(stageOutside+boardOverHTTP, c.from, c.to, 1)
		if content == stageOutside+boardOverHTTP {
			t.Fatalf("%s: nothing is changed", name)
		}
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": content})
		if _, _, err := (Source{}).Board(ctx, r.root, commit); !errors.Is(err, external.ErrBoard) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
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

// drawn is a board as a setup draws it, with names that YAML would read as something else without quotes.
func drawn() external.DeclaredBoard {
	const field = `Стан "x": y # z`
	return external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: "https://team.youtrack.cloud", Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/api/users/me?fields=login"}, Name: "login"}},
		Columns: []string{"В роботі", "yes", "0123", "a: b # c", "- x", "*y", "~", "O'Neil \"&\"", "2026-12-29", strings.Repeat("long name ", 9) + "end", "✅ Done"},
		Policy:  external.Forward,
		Moves:   external.BoardMoves{Started: "yes", Merged: "0123", Stages: map[string]external.StageMoves{"qa": {Waiting: "~"}}},
		Read:    external.Reading{Call: external.Call{Get: "/api/issues/{issue}?fields=customFields(name,value(name))"}, Column: "customFields[name=" + field + "].value.name"},
		Move: external.Call{Post: "/api/issues/{issue}", Body: map[string]any{"customFields": []any{
			map[string]any{"$type": "StateIssueCustomField", "name": field, "value": map[string]any{"name": "{column}"}}}}},
	}
}

// AC-02: a section that Reel wrote is read back from the commit as the same board, with the same digest, and what the
// file said before stands there still, to the byte.
func TestASectionIsReadBackAsItWasWritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, before := range map[string]string{
		"a file":               stageOutside,
		"a comment at its end": stageOutside + "# ours, keep",
		"no end of its line":   strings.TrimSuffix(stageOutside, "\n"),
		"lines of Windows":     strings.ReplaceAll(stageOutside, "\n", "\r\n"),
		"empty lines":          stageOutside + "\n\n",
	} {
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": before})
		file, err := Source{}.BoardFile(ctx, r.root, commit)
		if err != nil || !file.Had || string(file.Content) != before || !slices.Equal(file.Outside, []string{"qa"}) {
			t.Fatalf("%s: %+v %v", name, file, err)
		}
		want, err := external.BuildBoard(drawn(), file.Outside)
		if err != nil {
			t.Fatal(err)
		}
		after, setup, err := Source{}.WithBoard(file, drawn())
		if err != nil || setup.Digest != want.Digest || !strings.HasPrefix(string(after), before) {
			t.Fatalf("%s: %v\n%s", name, err, after)
		}
		if strings.Contains(before, "\r\n") != strings.Contains(string(after), "\r\n") || strings.Contains(before, "\r\n") && strings.Count(string(after), "\n") != strings.Count(string(after), "\r\n") {
			t.Errorf("%s: the ends of the lines are mixed: %q", name, after)
		}
		was, err := Source{}.Process(ctx, r.root, commit)
		if err != nil {
			t.Fatal(err)
		}
		sent, commit := newRepo(t, map[string]string{".reel/process.yaml": string(after)})
		got, found, err := Source{}.Board(ctx, sent.root, commit)
		if err != nil || !found || got.Digest != want.Digest || !slices.Equal(got.Columns, drawn().Columns) {
			t.Errorf("%s: %+v %v %v", name, got, found, err)
		}
		is, err := Source{}.Process(ctx, sent.root, commit)
		if err != nil {
			t.Fatal(err)
		}
		for class, route := range was.Routes {
			if is.Routes[class].Version != route.Version {
				t.Errorf("%s: the route %s changed", name, class)
			}
		}
	}

	bare, commit := newRepo(t, map[string]string{"a": "a\n"})
	file, err := Source{}.BoardFile(ctx, bare.root, commit)
	if err != nil || file.Had || file.Outside != nil {
		t.Fatalf("%+v %v", file, err)
	}
	board := drawn()
	board.Moves.Stages = nil
	after, _, err := Source{}.WithBoard(file, board)
	if err != nil || !strings.HasPrefix(string(after), "schema: 1\n") {
		t.Fatalf("%v\n%s", err, after)
	}
	sent, commit := newRepo(t, map[string]string{".reel/process.yaml": string(after)})
	if _, found, err := (Source{}).Board(ctx, sent.root, commit); err != nil || !found {
		t.Errorf("a new file: %v %v", found, err)
	}
	if _, err := (Source{}).Process(ctx, sent.root, commit); err != nil {
		t.Errorf("a run is stopped: %v", err)
	}
}

// Where a section at the end would not be read back, or would change what the rest says, nothing is given but the
// section itself, for a person to put in.
func TestASectionIsNotAddedWhereItWouldChangeTheRest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	board := drawn()
	board.Moves.Stages = nil
	for name, before := range map[string]string{
		"a file in braces":          "{schema: 1}\n",
		"the end of a document":     "schema: 1\n...\n",
		"a file that is moved in":   "  schema: 1\n",
		"a text that keeps its end": "schema: 1\nstages:\n  qa:\n    output: |+\n      notes\n",
	} {
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": before})
		file, err := Source{}.BoardFile(ctx, r.root, commit)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		after, _, err := Source{}.WithBoard(file, board)
		var by *external.UnwrittenError
		if !errors.As(err, &by) || after != nil {
			t.Fatalf("%s: %v\n%s", name, err, after)
		}
		if read, found, err := decodeBoard([]byte("schema: 1\n" + by.Section)); err != nil || !found || !slices.Equal(read.Columns, board.Columns) {
			t.Errorf("%s: the section to put in: %v %v\n%s", name, found, err, by.Section)
		}
	}
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + boardSection})
	file, err := Source{}.BoardFile(ctx, r.root, commit)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := (Source{}).WithBoard(file, board); !errors.Is(err, external.ErrBoard) || !strings.Contains(err.Error(), "already") {
		t.Errorf("a second board: %v", err)
	}
	broken, commit := newRepo(t, map[string]string{".reel/process.yaml": "schema: 1\nstags: {}\n"})
	if _, err := (Source{}).BoardFile(ctx, broken.root, commit); !errors.Is(err, process.ErrInvalid) {
		t.Errorf("a file that stops the runs: %v", err)
	}
	board.Policy = "sometimes"
	if _, _, err := (Source{}).WithBoard(external.BoardFile{}, board); !errors.Is(err, external.ErrBoard) || !strings.Contains(err.Error(), "policy") {
		t.Errorf("a board that cannot be used: %v", err)
	}
}
