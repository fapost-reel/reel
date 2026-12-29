package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/secrets"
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

// describe commits a board to the default branch of the forge.
func (r repository) describe(t *testing.T, section string) {
	t.Helper()
	put(t, filepath.Join(r.path, ".ai", "config.yaml"), "task.issue_pattern: '[A-Z]+-[0-9]+'\n")
	put(t, filepath.Join(r.path, ".reel", "process.yaml"), "schema: 1\nboard:\n"+section)
	gitOut(t, r.path, nil, "add", "-A")
	gitOut(t, r.path, nil, "commit", "-qm", "a board")
	gitOut(t, r.path, nil, "push", "-q", r.bare, "main")
}

type boardOnPage struct {
	Problem, Digest string
	Allowed         bool
}

// boardOf is the board as the settings of the project at show it.
func boardOf(t *testing.T, v *visitor, at string) boardOnPage {
	t.Helper()
	var shown struct {
		Error string
		Board *boardOnPage
	}
	res, err := v.client.Get(v.origin + at + "/settings/board")
	must(t, err)
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(&shown); err != nil || shown.Board == nil || shown.Board.Digest == "" || shown.Board.Allowed {
		t.Fatalf("%+v %v", shown, err)
	}
	return *shown.Board
}

// followed starts a run of SRD-12 and takes it as far as the pull request: the card goes along, and the page says so.
func followed(t *testing.T, v *visitor, at string, is func(column string) bool) {
	t.Helper()
	runAt := v.post(at, at+"/runs", map[string]string{"task": "SRD-12-word"}).url
	comes(t, "the card does not move at the start", func() bool { return is("In Progress") })
	v.seeAndSend(runAt)
	comes(t, "the card does not move with the pull request", func() bool { return is("In Review") })
	var run struct {
		Card *struct{ Issue, Column string }
	}
	comes(t, "the page does not say where the card is", func() bool {
		must(t, json.Unmarshal(v.get(runAt).Props["run"], &run))
		return run.Card != nil && run.Card.Issue == "SRD-12" && run.Card.Column == "In Review"
	})
}

// The board of the default branch reaches the page, a yes there reaches the loop, and the card follows the
// run of its issue as far as the pull request.
func TestACardFollowsItsRunThroughTheDaemon(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	repo.describe(t, `  server: {command: [tracker-mcp]}
  columns: [Open, In Progress, In Review]
  policy: forward
  moves: {started: In Progress, opened: In Review}
  read: {tool: get_issue, arguments: {id: "{issue}"}, column: state}
  move: {tool: update_issue, arguments: {id: "{issue}", state: "{column}"}}
`)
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
	v.post(at+"/settings", at+"/settings/board/allow", map[string]string{"digest": boardOf(t, v, at).Digest})
	followed(t, v, at, board.is)
	if board.mu.Lock(); !board.swept {
		t.Error("nothing swept what an earlier Reel left")
	}
	board.mu.Unlock()
}

// Two trackers as their services describe them: one takes the name of a column, the other its id in a query.
const (
	trackerByName = `  http:
    address: https://example.com
    auth: {header: Authorization, prefix: "Bearer "}
    who: {get: "/api/users/me?fields=login", name: login}
  columns: [Open, In Progress, In Review]
  policy: forward
  moves: {started: In Progress, opened: In Review}
  read:
    get: /api/issues/{issue}?fields=customFields(name,value(name))
    column: customFields[name=State].value.name
  move:
    post: /api/issues/{issue}
    body:
      customFields:
        - {name: State, $type: StateIssueCustomField, value: {name: "{column}"}}
`
	trackerByID = `  http:
    address: https://example.com
    auth: {header: Authorization}
    who: {post: /graphql, body: {query: "{ viewer { name } }"}, name: data.viewer.name}
  columns: [Open, In Progress, In Review]
  ids: {Open: id-1, In Progress: id-2, In Review: id-3}
  policy: forward
  moves: {started: In Progress, opened: In Review}
  read:
    post: /graphql
    body: {query: "query($i: String!) { issue(id: $i) { state { name } } }", variables: {i: "{issue}"}}
    column: data.issue.state.name
  move:
    post: /graphql
    body: {query: "mutation($i: String!, $s: String!) { issueUpdate(id: $i, input: {stateId: $s}) { success } }", variables: {i: "{issue}", s: "{column_id}"}}
`
)

// onExample are the trackers of the tests at https://example.com, by the token each takes.
var onExample sync.Map

// It leads that one address to a server of the tests, over TLS as it really is. It is set once, before any test
// runs, for every client of this program shares the transport.
func init() {
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		give, known := onExample.Load(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if !known {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		give.(http.HandlerFunc)(w, r)
	}))
	shared := http.DefaultTransport.(*http.Transport)
	real := shared.DialContext
	shared.TLSClientConfig = front.Client().Transport.(*http.Transport).TLSClientConfig
	shared.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "example.com:443" {
			address = front.Listener.Addr().String()
		}
		return real(ctx, network, address)
	}
}

// chained is a Keychain in memory.
type chained struct{ kept sync.Map }

func (c *chained) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	value, there := c.kept.Load(name)
	if !there {
		return nil, secrets.ErrMissing
	}
	return slices.Clone(value.([]byte)), nil
}

func (c *chained) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	_, err := c.Read(ctx, name)
	return time.Now(), err
}

func (c *chained) Save(_ context.Context, name secrets.Name, value []byte) error {
	c.kept.Store(name, slices.Clone(value))
	return nil
}

func (c *chained) Remove(_ context.Context, name secrets.Name) error {
	c.kept.Delete(name)
	return nil
}

// AC-03: a card goes from the first column to the last over HTTP, by the names of the columns and by their ids, with
// the token a person typed on the page.
func TestACardFollowsItsRunOverHTTP(t *testing.T) {
	t.Parallel()
	const issue = "SRD-12"
	for name, c := range map[string]struct {
		section, token string
		// serve answers as the service does, for the card in the column.
		serve func(r *http.Request, body string, column *string) string
	}{
		"by name": {trackerByName, "aB3xyz-by-name-0123", func(r *http.Request, body string, column *string) string {
			switch {
			case r.Method == "GET" && r.RequestURI == "/api/users/me?fields=login":
				return `{"login":"olena"}`
			case r.Method == "GET" && r.RequestURI == "/api/issues/"+issue+"?fields=customFields(name,value(name))":
				return `{"customFields":[{"name":"Priority","value":{"name":"Major"}},{"name":"State","value":{"name":"` + *column + `"}}]}`
			case r.Method == "POST" && r.RequestURI == "/api/issues/"+issue:
				var sent struct {
					CustomFields []struct {
						Type  string `json:"$type"`
						Value struct{ Name string }
					}
				}
				if json.Unmarshal([]byte(body), &sent) == nil && len(sent.CustomFields) == 1 && sent.CustomFields[0].Type == "StateIssueCustomField" {
					*column = sent.CustomFields[0].Value.Name
					return `{}`
				}
			}
			return ""
		}},
		"by id": {trackerByID, "aB3xyz-by-id-012345", func(r *http.Request, body string, column *string) string {
			var sent struct {
				Query     string
				Variables struct{ I, S string }
			}
			if r.Method != "POST" || r.RequestURI != "/graphql" || json.Unmarshal([]byte(body), &sent) != nil {
				return ""
			}
			switch {
			case strings.Contains(sent.Query, "viewer"):
				return `{"data":{"viewer":{"name":"olena"}}}`
			case strings.HasPrefix(sent.Query, "query") && sent.Variables.I == issue:
				return `{"data":{"issue":{"state":{"name":"` + *column + `"}}}}`
			case strings.HasPrefix(sent.Query, "mutation") && sent.Variables.I == issue:
				*column = map[string]string{"id-1": "Open", "id-2": "In Progress", "id-3": "In Review"}[sent.Variables.S]
				return `{"data":{"issueUpdate":{"success":true}}}`
			}
			return ""
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			column, moves := "Open", 0
			onExample.Store(c.token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				defer mu.Unlock()
				was := column
				answer := c.serve(r, string(body), &column)
				if column != was {
					moves++
				}
				if answer == "" {
					t.Errorf("no such request: %s %s %s", r.Method, r.RequestURI, body)
					w.WriteHeader(http.StatusBadRequest)
				}
				_, _ = io.WriteString(w, answer)
			}))
			data := sandbox(t)
			repo := newRepository(t)
			repo.describe(t, c.section)
			keys, agent := &chained{}, newAgent(t, repo)
			machines(t, data, func(string) *machine {
				return &machine{
					runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: &fakeForge{address: repo.bare},
					tracker: &httpapi.Board{Keys: keys}, secrets: keys, keeper: keys, poll: 20 * time.Millisecond, watchPoll: 20 * time.Millisecond,
				}
			})
			start(t, data, "--no-open")
			v := visit(t, data)
			at := addProject(t, v, repo, "SRD-12-word")
			digest := boardOf(t, v, at).Digest
			v.post(at+"/settings", at+"/settings/board/allow", map[string]string{"digest": digest})
			if _, refused := v.submit(at+"/settings", at+"/settings/board/token", map[string]string{"digest": digest, "password": "aB3xyz-of-nobody-01"}); !strings.Contains(refused["tracker_token"], "HTTP 401") {
				t.Errorf("a token the tracker does not know: %v", refused)
			}
			v.post(at+"/settings", at+"/settings/board/token", map[string]string{"digest": digest, "password": c.token})
			followed(t, v, at, func(want string) bool {
				mu.Lock()
				defer mu.Unlock()
				return column == want
			})
			if mu.Lock(); moves != 2 {
				t.Errorf("%d moves", moves)
			}
			mu.Unlock()
		})
	}
}
