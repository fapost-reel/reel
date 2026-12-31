package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/board/githubprojects"
	"github.com/fapost-reel/reel/adapters/board/githubprojects/githubprojectstest"
	"github.com/fapost-reel/reel/adapters/board/gitlabboards"
	"github.com/fapost-reel/reel/adapters/board/gitlabboards/gitlabboardstest"
	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/adapters/board/youtrack"
	"github.com/fapost-reel/reel/adapters/board/youtrack/youtracktest"
	forges "github.com/fapost-reel/reel/adapters/forge"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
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

// followed starts the run of an issue's task and takes it as far as the pull request: the card goes along, and the page
// says so. It is where the run is shown.
func followed(t *testing.T, v *visitor, at, issue string, is func(column string) bool) (runAt string) {
	t.Helper()
	runAt = v.post(at, at+"/runs", map[string]string{"task": issue + "-word"}).url
	comes(t, "the card does not move at the start", func() bool { return is("In Progress") })
	v.seeAndSend(runAt)
	comes(t, "the card does not move with the pull request", func() bool { return is("In Review") })
	var run struct {
		Card *struct{ Issue, Column string }
	}
	comes(t, "the page does not say where the card is", func() bool {
		must(t, json.Unmarshal(v.get(runAt).Props["run"], &run))
		return run.Card != nil && run.Card.Issue == issue && run.Card.Column == "In Review"
	})
	return runAt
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
	followed(t, v, at, "SRD-12", board.is)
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

// onExample are the trackers of the tests at https://example.com, the GitHub at its own address and the GitLab of
// gitlab.example, by the token each takes.
var onExample sync.Map

// It leads those addresses to a server of the tests, over TLS as it really is. It is set once, before any test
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
	// The certificate of a test server is of this name alone.
	shared.TLSClientConfig.ServerName = "example.com"
	shared.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "example.com:443" || address == "api.github.com:443" || address == "gitlab.example:443" {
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
			followed(t, v, at, issue, func(want string) bool {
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

// step asks for a step of a setup as the page does, and decodes the answer. Without a body it reads.
func (v *visitor) step(at, path string, body, answer any) {
	v.t.Helper()
	req, err := http.NewRequest(http.MethodGet, v.origin+at+"/settings/board/setup"+path, nil)
	if body != nil {
		raw, _ := json.Marshal(body)
		req = v.request(at+"/settings", at+"/settings/board/setup"+path, string(raw))
	}
	must(v.t, err)
	req.Header.Set("Accept", "application/json")
	res, err := v.client.Do(req)
	must(v.t, err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	must(v.t, err)
	var failed struct{ Error string }
	if err := json.Unmarshal(raw, &failed); err != nil || failed.Error != "" || res.StatusCode != http.StatusOK {
		v.t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
	}
	must(v.t, json.Unmarshal(raw, answer))
}

// merges tries the section of the form on its issue, whose card is in the column, and sends it. It is the text that was
// shown, once the default branch has it, and no second yes is asked for.
func merges(t *testing.T, v *visitor, repo repository, at, kind, column string, form map[string]any) string {
	t.Helper()
	var tried struct{ Column string }
	if v.step(at, "/try?kind="+kind, form, &tried); tried.Column != column {
		t.Errorf("the issue is in %q", tried.Column)
	}
	var seen struct {
		Preview *struct{ Old, New, Digest string }
	}
	if v.step(at, "/preview?kind="+kind, form, &seen); seen.Preview == nil || seen.Preview.Old != "" {
		t.Fatalf("%+v", seen.Preview)
	}
	form["digest"] = seen.Preview.Digest
	v.post(at+"/settings", at+"/settings/board/setup?kind="+kind, form)
	comes(t, "the section is not merged", func() bool {
		var change shownChange
		must(t, json.Unmarshal(v.look(at+"/settings", "boardChange").Props["boardChange"], &change))
		if change.State != "merged" && !change.UnderWay {
			t.Fatalf("%+v", change)
		}
		return change.State == "merged"
	})
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:.reel/process.yaml"); sent != seen.Preview.New {
		t.Errorf("sent\n%s\nshown\n%s", sent, seen.Preview.New)
	}
	var now struct {
		Board struct{ Found, Allowed bool }
	}
	res, err := v.client.Get(v.origin + at + "/settings/board")
	must(t, err)
	defer func() { _ = res.Body.Close() }()
	if must(t, json.NewDecoder(res.Body).Decode(&now)); !now.Board.Found || !now.Board.Allowed {
		t.Fatalf("%+v", now)
	}
	return seen.Preview.New
}

// numbers commits the pattern of the issues to the default branch of the forge.
func (r repository) numbers(t *testing.T, pattern string) {
	t.Helper()
	put(t, filepath.Join(r.path, ".ai", "config.yaml"), "profiles: [go]\ntask.issue_pattern: '"+pattern+"'\n")
	gitOut(t, r.path, nil, "add", "-A")
	gitOut(t, r.path, nil, "commit", "-qm", "the numbers of issues")
	gitOut(t, r.path, nil, "push", "-q", r.bare, "main")
}

// AC-01: a person who has a YouTrack and a token goes from nothing to a card that follows its run: the project is made
// there, the section reaches the default branch, and their one yes allows it.
func TestABoardOfYouTrackIsSetUpFromThePage(t *testing.T) {
	t.Parallel()
	const token, issue = "perm-aB3xyz-of-the-setup", "SRD-12"
	service := &youtracktest.Service{Users: map[string]youtracktest.User{token: {ID: "1-7", Login: "olena", Creates: true, Administers: true}}}
	onExample.Store(token, http.HandlerFunc(service.ServeHTTP))
	data := sandbox(t)
	repo := newRepository(t)
	repo.numbers(t, "[A-Z]+-[0-9]+")
	keys, forge := &chained{}, &fakeForge{address: repo.bare}
	trackers := &httpapi.Board{Keys: keys}
	agent := &started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: merging{forge, t},
			tracker: trackers, boardSetup: []external.Connector{&youtrack.Connector{HTTP: trackers}}, secrets: keys, keeper: keys,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, watchPoll: 20 * time.Millisecond, mergeNoChecks: 200 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "SRD-12-word")

	var begun struct{ Reason, Level string }
	v.step(at, "", nil, &begun)
	if begun.Reason != "" || begun.Level != "merge" {
		t.Fatalf("%+v", begun)
	}
	const address = "https://example.com"
	v.post(at+"/settings", at+"/settings/board/setup/token?kind=youtrack", map[string]string{"address": address, "password": token})
	var end struct {
		Place *struct{ State, ID, Short string }
	}
	v.step(at, "/create?kind=youtrack", map[string]string{"address": address, "name": "Bookshelf", "short": "SRD", "template": "scrum"}, &end)
	if end.Place == nil || end.Place.State != "made" || end.Place.Short != "SRD" {
		t.Fatalf("%+v", end.Place)
	}
	// The team gives a column a name of its own, and files the issue.
	service.Under(func(s *youtracktest.Service) {
		s.Projects[0].Fields = slices.Clone(s.Projects[0].Fields)
		values := slices.Clone(s.Projects[0].Fields[0].Values)
		values[2].Name = "In Review"
		s.Projects[0].Fields[0].Values = values
		s.Projects[0].Cards[issue] = map[string]string{"State": "Open"}
	})
	var listed struct {
		Fields []struct {
			Name    string
			Columns []struct{ Name string }
		}
	}
	v.step(at, "/fields?"+url.Values{"kind": {"youtrack"}, "address": {address}, "place": {end.Place.ID}}.Encode(), nil, &listed)
	if len(listed.Fields) != 1 || listed.Fields[0].Name != "State" || len(listed.Fields[0].Columns) != 5 || listed.Fields[0].Columns[2].Name != "In Review" {
		t.Fatalf("%+v", listed)
	}
	form := map[string]any{
		"address": address, "field": "State", "columns": []string{"Open", "In Progress", "In Review", "Done"}, "policy": "forward", "issue": issue,
		"moves": []map[string]string{{"event": "started", "column": "In Progress"}, {"event": "opened", "column": "In Review"}, {"event": "merged", "column": "Done"}},
	}
	if text := merges(t, v, repo, at, "youtrack", "Open", form); strings.Contains(text, token) {
		t.Error("the token is in the file")
	}
	followed(t, v, at, issue, func(want string) (is bool) {
		service.Under(func(s *youtracktest.Service) { is = s.Projects[0].Cards[issue]["State"] == want })
		return is
	})
	if made := service.Got("POST /api/admin/projects"); len(made) != 1 {
		t.Errorf("%d projects were asked for", len(made))
	}
	if moved := service.Got("POST /api/issues/" + issue); len(moved) != 2 {
		t.Errorf("%d moves", len(moved))
	}
}

// AC-01, AC-14: a person whose gh has the right to projects goes from nothing to a card that follows its run: nothing is
// typed but the name of the project, an issue without a value counts as one in the first column, and the pull request
// says whose cards they are.
func TestABoardOfGitHubIsSetUpFromThePage(t *testing.T) {
	t.Parallel()
	const token, issue = "gho_aB3xyz-of-the-setup", "12"
	service := &githubprojectstest.Service{Owner: "owner", Repository: "name", Issues: []string{issue},
		Users: map[string]githubprojectstest.User{token: {Login: "ada", Scopes: "project, repo", Creates: true}}}
	onExample.Store(token, http.HandlerFunc(service.ServeHTTP))
	data := sandbox(t)
	repo := newRepository(t)
	repo.numbers(t, "[0-9]+")
	keys, forge := &chained{}, &fakeForge{address: repo.bare}
	trackers := &httpapi.Board{Keys: keys, Programs: map[string]httpapi.Program{githubprojects.Program: {
		Token: func(context.Context, string, string) ([]byte, error) { return []byte(token), nil }, Takes: githubprojects.Takes,
	}}}
	agent := &started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: merging{forge, t},
			tracker: trackers, boardSetup: []external.Connector{&youtrack.Connector{HTTP: trackers}, &githubprojects.Connector{HTTP: trackers}}, secrets: keys, keeper: keys,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, watchPoll: 20 * time.Millisecond, mergeNoChecks: 200 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, issue+"-word")

	var begun struct {
		Reason   string
		Trackers []struct{ Kind, Address string }
	}
	if v.step(at, "", nil, &begun); begun.Reason != "" || len(begun.Trackers) != 2 || begun.Trackers[1].Kind != "github" {
		t.Fatalf("%+v", begun)
	}
	var account struct{ As string }
	if v.step(at, "/account?kind=github", nil, &account); account.As != "ada" {
		t.Errorf("as %q", account.As)
	}
	address := begun.Trackers[1].Address
	var end struct {
		Place *struct{ State, ID, Named, Page string }
	}
	if v.step(at, "/create?kind=github", map[string]string{"address": address, "name": "Shop"}, &end); end.Place == nil || end.Place.State != "made" || end.Place.Named != "Shop" || end.Place.Page == "" {
		t.Fatalf("%+v", end.Place)
	}
	// The team adds a column, and Auto-add puts the issue on the board.
	service.Under(func(s *githubprojectstest.Service) {
		status := &s.Projects[0].Fields[1]
		status.Options = slices.Insert(slices.Clone(status.Options), 2, githubprojectstest.Option{ID: "61e4505c", Name: "In Review"})
		s.Projects[0].Cards[issue] = &githubprojectstest.Card{ID: "PVTI_12", Values: map[string]string{}}
	})
	var listed struct {
		Fields []struct {
			ID      string
			Columns []struct{ ID, Name string }
		}
	}
	v.step(at, "/fields?"+url.Values{"kind": {"github"}, "place": {end.Place.ID}}.Encode(), nil, &listed)
	if len(listed.Fields) != 1 {
		t.Fatalf("%+v", listed)
	}
	names, ids := []string{}, map[string]string{}
	for _, c := range listed.Fields[0].Columns {
		names, ids[c.Name] = append(names, c.Name), c.ID
	}
	text := merges(t, v, repo, at, "github", "Todo", map[string]any{
		"address": address, "place": end.Place.ID, "page": end.Place.Page, "field": listed.Fields[0].ID, "columns": names, "ids": ids, "policy": "forward", "issue": issue,
		"moves": []map[string]string{{"event": "started", "column": "In Progress"}, {"event": "opened", "column": "In Review"}, {"event": "merged", "column": "Done"}},
	})
	if strings.Contains(text, token) {
		t.Error("the token is in the file")
	}
	if sent := forge.pulls(); len(sent) != 1 || !strings.Contains(sent[0].Body, end.Place.Page) {
		t.Errorf("the pull request does not say whose cards move: %+v", sent)
	}
	followed(t, v, at, issue, func(want string) (is bool) {
		service.Under(func(s *githubprojectstest.Service) {
			is = s.Projects[0].Cards[issue].Values[s.Projects[0].Fields[1].ID] == want
		})
		return is
	})
	if made, moved := service.Got("createProjectV2"), service.Got("updateProjectV2ItemFieldValue"); len(made) != 1 || len(moved) != 2 {
		t.Errorf("%d projects were asked for, %d moves", len(made), len(moved))
	}
	keys.kept.Range(func(name, _ any) bool { t.Errorf("%v is kept", name); return true })
}

// landing is a GitLab whose checks pass at once and whose merge moves the default branch: the stand-in runs none, and
// leaves the branch where it was.
type landing struct {
	forge.Forge
	server *gitlabtest.Server
	bare   string
	t      *testing.T
}

func (f landing) Open(ctx context.Context, r forge.Repository, account string, p forge.NewPullRequest) (forge.PullRequest, error) {
	opened, err := f.Forge.Open(ctx, r, account, p)
	if err == nil {
		f.server.Lock()
		defer f.server.Unlock()
		m := f.server.Merges[len(f.server.Merges)-1]
		f.server.AddPipeline(gitlabtest.Pipeline{SHA: m.SHA, Ref: m.Source, Source: "push", Status: "success", Jobs: []gitlabtest.Job{{Status: "success"}}})
	}
	return opened, err
}

func (f landing) MergeUnchecked(ctx context.Context, r forge.Repository, account string, number int, commit string) error {
	err := f.Forge.MergeUnchecked(ctx, r, account, number, commit)
	if err == nil {
		gitOut(f.t, f.bare, nil, "update-ref", "refs/heads/main", commit)
	}
	return err
}

// AC-01, AC-07, AC-14: a person whose glab has the scope api goes from a board of their project to a card that is in
// Closed once the work is merged. The adapter of the forge and the program are the real ones, so the tracker is offered
// for the server of origin, and its token is the one glab holds there.
func TestABoardOfGitLabIsSetUpFromThePage(t *testing.T) {
	t.Parallel()
	const issue = "12"
	if gitlabboards.Kind != gitlab.Kind {
		t.Fatal("the module does not know the repositories of the forge")
	}
	service := &gitlabboardstest.Service{Site: "https://gitlab.example", Path: "g/s/p", Open: "Відкриті", Issues: map[string]*gitlabboardstest.Issue{issue: {Labels: []string{"bug"}}},
		Users: map[string]gitlabboardstest.User{gitlabtest.Token: {Login: "ada", Scopes: []string{"api", "write_repository"}}}}
	onExample.Store(gitlabtest.Token, http.HandlerFunc(service.ServeHTTP))
	data := sandbox(t)
	repo := newRepository(t)
	server := gitlabtest.New(t, "gitlab.example", "g/s/p")
	server.Repositories = t.TempDir()
	there := filepath.Join(server.Repositories, "g", "s", "p.git")
	gitOut(t, server.Repositories, nil, "clone", "-q", "--bare", repo.bare, there)
	gitOut(t, repo.path, nil, "remote", "set-url", "origin", "https://gitlab.example/g/s/p.git")
	repo.bare = there
	repo.numbers(t, "[0-9]+")
	glab := gitlabtest.NewGlab(t, "gitlab.example", "ada")
	keys, gl := &chained{}, &gitlab.Forge{BaseURL: server.URL, Glab: glab.Program, SSH: "/nonexistent/ssh"}
	trackers := &httpapi.Board{Keys: keys, Programs: map[string]httpapi.Program{gitlabboards.Program: {Token: gl.BoardToken, Whose: gitlabboards.Whose, Takes: gitlabboards.Takes}}}
	agent := &started{fakeAgent: newAgent(t, repo), forge: repo.bare, base: map[string]string{}, word: map[string]string{}}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge:   landing{forges.Forges{GitHub: &github.Forge{GH: "/nonexistent/gh", SSH: "/nonexistent/ssh"}, GitLab: gl}, server, there, t},
			tracker: trackers, boardSetup: []external.Connector{&youtrack.Connector{HTTP: trackers}, &githubprojects.Connector{HTTP: trackers}, &gitlabboards.Connector{HTTP: trackers}}, secrets: keys, keeper: keys,
			// Each look at a merge request starts glab three times.
			poll: 20 * time.Millisecond, mergePoll: 200 * time.Millisecond, watchPoll: 20 * time.Millisecond, mergeNoChecks: 200 * time.Millisecond,
		}
	})
	daemon := start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, issue+"-word")

	var begun struct {
		Reason   string
		Trackers []struct{ Kind, Address, Site, Where string }
	}
	if v.step(at, "", nil, &begun); begun.Reason != "" || len(begun.Trackers) != 2 || begun.Trackers[1].Kind != "gitlab" || begun.Trackers[1].Address != "https://gitlab.example" ||
		begun.Trackers[1].Site != "https://gitlab.example/g/s/p/-/boards" || begun.Trackers[1].Where != "" {
		t.Fatalf("%+v", begun)
	}
	var account struct{ As string }
	if v.step(at, "/account?kind=gitlab", nil, &account); account.As != "ada" {
		t.Errorf("as %q", account.As)
	}
	address := begun.Trackers[1].Address
	var places struct {
		Places []struct{ ID, Name, Page string }
	}
	listed := func() {
		t.Helper()
		v.step(at, "/places?"+url.Values{"kind": {"gitlab"}, "address": {address}}.Encode(), nil, &places)
	}
	if listed(); len(places.Places) != 0 {
		t.Fatalf("%+v", places)
	}
	// The person makes the board in GitLab, and reads the list again.
	service.Under(func(s *gitlabboardstest.Service) {
		s.Boards = []*gitlabboardstest.Board{gitlabboardstest.Made(3, "Development", "In Progress", "In Review")}
	})
	if listed(); len(places.Places) != 1 {
		t.Fatalf("%+v", places)
	}
	board := places.Places[0]
	var read struct {
		Fields []struct {
			ID      string
			Columns []struct {
				ID, Name string
				Resolved bool
			}
		}
	}
	v.step(at, "/fields?"+url.Values{"kind": {"gitlab"}, "address": {address}, "place": {board.ID}}.Encode(), nil, &read)
	if len(read.Fields) != 1 {
		t.Fatalf("%+v", read)
	}
	names, ids := []string{}, map[string]string{}
	for _, c := range read.Fields[0].Columns {
		if names, ids[c.Name] = append(names, c.Name), c.ID; c.Resolved {
			t.Errorf("the page begins without %s", c.Name)
		}
	}
	text := merges(t, v, repo, at, "gitlab", "Open", map[string]any{
		"address": address, "place": board.ID, "page": board.Page, "field": read.Fields[0].ID, "columns": names, "ids": ids, "policy": "forward", "issue": issue,
		"moves": []map[string]string{{"event": "started", "column": "In Progress"}, {"event": "opened", "column": "In Review"}, {"event": "merged", "column": "Closed"}},
	})
	server.Lock()
	sent := server.Merges
	server.Unlock()
	if len(sent) != 1 || !strings.Contains(sent[0].Description, board.Page) {
		t.Errorf("the merge request does not say whose cards move: %+v", sent)
	}
	is := func(want string) (is bool) {
		service.Under(func(s *gitlabboardstest.Service) {
			card := s.Issues[issue]
			is = card.Closed == (want == "Closed") && slices.Contains(card.Labels, "bug") && (want == "Closed" || slices.Contains(card.Labels, want)) && len(card.Labels) <= 2
		})
		return is
	}
	runAt := followed(t, v, at, issue, is)
	_, run := v.until(runAt, "a question about the merge", func(r shownRun) bool {
		if r.Asked == nil && r.Merge != nil {
			t.Fatalf("the merge was left: %+v", *r.Merge)
		}
		return r.Asked != nil
	})
	v.post(runAt, runAt+"/merge", map[string]any{"commit": run.Asked.Commit, "merge": true})
	comes(t, "the card does not move with the merge", func() bool { return is("Closed") })
	if moved := service.Got("issueMoveList"); len(moved) != 3 {
		t.Errorf("%d moves", len(moved))
	}
	keys.kept.Range(func(name, _ any) bool { t.Errorf("%v is kept", name); return true })
	if said := text + daemon.out.String() + daemon.errs.String() + glab.Seen(); strings.Contains(said, gitlabtest.Token) {
		t.Error("the token is in the file, or was printed")
	}
}
