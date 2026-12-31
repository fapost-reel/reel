package gitlabboards

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	yaml "go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/adapters/board/gitlabboards/gitlabboardstest"
	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	ada   = "glpat-ada0123456789"
	taras = "glpat-taras0123456789"
	site  = "https://gitlab.example.com:8443"
)

var (
	ctx = context.Background()
	// asked is the GitLab of the running test.
	asked atomic.Pointer[gitlabboardstest.Service]
)

// TestMain leads a GitLab of a company to a server of the tests, over TLS as it really is, and no request anywhere else.
func TestMain(m *testing.M) {
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Load().ServeHTTP(w, r) }))
	real := http.DefaultTransport.(*http.Transport)
	real.TLSClientConfig, real.Proxy = front.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), nil
	// The certificate of a test server is of example.com.
	real.TLSClientConfig.ServerName = "example.com"
	real.DialContext = func(ctx context.Context, network, to string) (net.Conn, error) {
		if to != "gitlab.example.com:8443" {
			return nil, errors.New("a test reaches no other host than its own: " + to)
		}
		return new(net.Dialer).DialContext(ctx, network, front.Listener.Addr().String())
	}
	code := m.Run()
	front.CloseClientConnections()
	os.Exit(code)
}

// serving is a GitLab where Ada may do all, and the token of Taras only reads.
func serving(t *testing.T, boards ...*gitlabboardstest.Board) *gitlabboardstest.Service {
	t.Helper()
	s := &gitlabboardstest.Service{Site: site, Path: "acme/web/shop", Boards: boards, Issues: map[string]*gitlabboardstest.Issue{"7": {}, "8": {Labels: []string{"Doing"}}},
		Users: map[string]gitlabboardstest.User{ada: {Login: "ada", Scopes: []string{"api", "write_repository"}}, taras: {Login: "taras", Scopes: []string{"read_api"}}}}
	asked.Store(s)
	return s
}

func by(token string) external.TrackerAt {
	return external.TrackerAt{Address: site, Owner: "acme/web", Repository: "shop", Token: []byte(token)}
}

// asks is a connector whose first request waits for nothing. Those that follow keep their distance, so a test of
// several requests asks for a new one each time.
func asks() external.Connector { return &Connector{HTTP: &httpapi.Board{}} }

func trackerError(t *testing.T, err error) *external.TrackerError {
	t.Helper()
	var e *external.TrackerError
	if !errors.As(err, &e) {
		t.Fatalf("no TrackerError: %v", err)
	}
	if strings.Contains(e.Why, "WORD") {
		t.Errorf("a word of GitLab is told: %v", err)
	}
	return e
}

// chosen is what a person chose of a board with the lists Doing and Review.
func chosen() external.SectionDraft {
	return external.SectionDraft{Address: site, Owner: "acme/web", Repository: "shop", Place: "12", Page: "https://elsewhere.example.com/", Field: "lists",
		Columns: []string{"Open", "Doing", "Review", "Closed"}, IDs: map[string]string{"Open": "121", "Doing": "123", "Review": "124", "Closed": "122"},
		Policy: external.Forward, Moves: external.BoardMoves{Started: "Doing", Opened: "Review", Merged: "Closed"}}
}

func built(t *testing.T, draft external.SectionDraft) external.Setup {
	t.Helper()
	board, err := asks().Section(draft)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := external.BuildBoard(board, nil)
	if err != nil {
		t.Fatal(err)
	}
	return setup
}

// AC-03: the right that is missing is told before anything is chosen, with the command that adds it. Where GitLab does
// not say what a token may, Reel does not guess.
func TestATokenWithoutTheScopeApiIsToldAtOnce(t *testing.T) {
	const (
		command = " lacks the scope api. Run `glab auth login --hostname gitlab.example.com:8443` with a personal token of the scopes api and write_repository, then look again"
		lacks   = "The token glab holds for ada on gitlab.example.com:8443" + command
		// GitLab tells the owner of a token only to one that may read the owner.
		mute = "GitLab does not let the token glab holds for gitlab.example.com:8443 say whose it is (HTTP 403), so it most likely" + command
	)
	s := serving(t)
	cases := map[string]struct {
		user gitlabboardstest.User
		says string
	}{
		"all of it":                   {gitlabboardstest.User{Scopes: []string{"api"}}, ""},
		"with others":                 {gitlabboardstest.User{Scopes: []string{"write_repository", "api"}}, ""},
		"it only reads":               {gitlabboardstest.User{Scopes: []string{"read_api", "write_repository"}}, lacks},
		"it only knows its owner":     {gitlabboardstest.User{Scopes: []string{"read_user"}}, lacks},
		"it only pushes":              {gitlabboardstest.User{Scopes: []string{"read_repository", "write_repository"}}, mute},
		"of chosen rights":            {gitlabboardstest.User{Scopes: []string{"granular"}}, ""},
		"a server of an older GitLab": {gitlabboardstest.User{Scopes: []string{"api"}, Rights: 404}, ""},
		"it may not ask":              {gitlabboardstest.User{Scopes: []string{"api"}, Rights: 403}, ""},
		"no personal token":           {gitlabboardstest.User{Scopes: []string{"api"}, Rights: 400}, ""},
		"asked too often":             {gitlabboardstest.User{Scopes: []string{"api"}, Rights: 429}, "too often"},
		"the server is broken":        {gitlabboardstest.User{Scopes: []string{"api"}, Rights: 502}, "did not do"},
	}
	token := func(name string) string { return "glpat-" + strings.ReplaceAll(name, " ", "-") }
	for name, c := range cases {
		c.user.Login = "ada"
		s.Users[token(name)] = c.user
	}
	// Each asks twice at a distance, with a client of its own, so they ask at the same time.
	t.Run("of", func(t *testing.T) {
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				who, err := asks().Who(ctx, by(token(name)))
				switch {
				case c.says == "":
					if err != nil || who != (external.Asker{ID: "ada", Login: "ada"}) {
						t.Errorf("%+v %v", who, err)
					}
				case err == nil:
					t.Error("nothing is said")
				default:
					if e := trackerError(t, err); !strings.Contains(e.Why, c.says) || e.Right != strings.HasSuffix(c.says, command) || e.Right && e.Why != c.says {
						t.Errorf("%+v", e)
					}
				}
			})
		}
	})
	if _, err := asks().Who(ctx, by("glpat-nobody0123456789")); trackerError(t, err).Status != 401 {
		t.Errorf("a token GitLab does not know: %v", err)
	}
	s.Users[ada] = gitlabboardstest.User{Login: " ", Scopes: []string{"api"}}
	if _, err := asks().Who(ctx, by(ada)); err == nil {
		t.Error("a token of nobody is taken")
	}
	if login, err := Whose(ctx, new(httpapi.Board), site, []byte(taras)); err != nil || login != "taras" {
		t.Errorf("%q %v", login, err)
	}
}

// AC-04
func TestThePlacesAreTheBoardsOfTheProject(t *testing.T) {
	s := serving(t, gitlabboardstest.Made(12, "Development"), gitlabboardstest.Made(13, "Releases\u202e"))
	places, more, err := asks().Places(ctx, by(taras), "")
	if err != nil || more || len(places) != 2 {
		t.Fatalf("%+v %v %v", places, more, err)
	}
	if places[0] != (external.TrackerPlace{ID: "12", Name: "Development", Page: site + "/acme/web/shop/-/boards/12"}) || places[1].Name != "Releases " {
		t.Errorf("%+v", places)
	}
	if places, _, err := asks().Places(ctx, by(taras), "DEV"); err != nil || len(places) != 1 || places[0].ID != "12" {
		t.Errorf("a search: %+v %v", places, err)
	}
	s.Boards = nil
	if places, _, err := asks().Places(ctx, by(taras), ""); err != nil || len(places) != 0 {
		t.Errorf("a project without a board: %+v %v", places, err)
	}
}

// AC-04: GitLab answers with nothing and no error for a project that the account may not see.
func TestAProjectThatIsNotShownIsNoEmptyList(t *testing.T) {
	s := serving(t, gitlabboardstest.Made(12, "Development"))
	s.Private = true
	places, _, err := asks().Places(ctx, by(ada), "")
	if err == nil {
		t.Fatalf("it is a project without a board: %+v", places)
	}
	if e := trackerError(t, err); !strings.Contains(e.Why, "does not show") {
		t.Errorf("%v", err)
	}
	if fields, err := asks().Fields(ctx, by(ada), "12"); err == nil {
		t.Errorf("it is a board without a list: %+v", fields)
	}
	s.Private = false
	if fields, err := asks().Fields(ctx, by(ada), "13"); err == nil {
		t.Errorf("a board that is not there is one without a list: %+v", fields)
	}
}

// AC-05, AC-06: Closed is a step of the way, and Open and Closed are called so whatever GitLab calls them.
func TestTheListsAreTheColumns(t *testing.T) {
	s := serving(t, gitlabboardstest.Made(12, "Development", "Doing", "Review", "Closed", "Open", " odd", "R\u202e"))
	s.Open = "Відкриті"
	fields, err := asks().Fields(ctx, by(taras), "12")
	if err != nil || len(fields) != 1 {
		t.Fatalf("%+v %v", fields, err)
	}
	f := fields[0]
	if want := []external.StateColumn{{ID: "121", Name: "Open"}, {ID: "123", Name: "Doing"}, {ID: "124", Name: "Review"}, {ID: "122", Name: "Closed"}}; f.ID == "" || !slices.Equal(f.Columns, want) {
		t.Errorf("%+v", f)
	}
	if !slices.Equal(f.Unfit, []string{"Closed", "Open", " odd", "R "}) {
		t.Errorf("%q", f.Unfit)
	}
	s.Boards[0].HidesOpen = true
	if fields, err := asks().Fields(ctx, by(taras), "12"); err != nil || fields[0].Columns[0].Name != "Doing" {
		t.Errorf("a list that is taken off the board: %+v %v", fields, err)
	}
	for _, id := range []string{"", "0", "gid://gitlab/Board/12", `12"){`} {
		if _, err := asks().Fields(ctx, by(taras), id); trackerError(t, err).Left {
			t.Errorf("%q was asked for: %v", id, err)
		}
	}
}

// AC-05
func TestOnlyABoardOfLabelsIsTaken(t *testing.T) {
	for _, kind := range []string{"assignee", "milestone", "iteration", "status", "something_new"} {
		b := gitlabboardstest.Made(12, "Development", "Doing")
		b.Lists = append(b.Lists, &gitlabboardstest.List{ID: 129, Kind: kind})
		serving(t, b)
		fields, err := asks().Fields(ctx, by(taras), "12")
		if err == nil {
			t.Errorf("%s: %+v", kind, fields)
			continue
		}
		if e := trackerError(t, err); !strings.HasPrefix(e.Why, "This board has lists by person, milestone, iteration or status.") || !strings.HasSuffix(e.Why, "Choose a board whose lists are labels") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// AC-07, AC-08, AC-09: the requests are ones GitLab takes, and a move does what dragging the card does.
func TestACardIsReadAndMovedAsGitLabTakesIt(t *testing.T) {
	s := serving(t, gitlabboardstest.Made(12, "Development", "Doing", "Review"))
	s.Issues["7"].Labels = []string{"bug"}
	setup := built(t, chosen())
	// A new client for each request, so that none waits for the last one.
	ask := func(request external.Request, err error) (answer any) {
		t.Helper()
		if err == nil {
			_, err = new(httpapi.Board).Read(ctx, site, setup.HTTP.Auth, request, []byte(ada), &answer)
		}
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	at := func(want string) {
		t.Helper()
		if column, err := asks().Try(ctx, by(taras), setup, "7"); err != nil || column != want {
			t.Errorf("%q and not %q: %v", column, want, err)
		}
	}
	at("Open")
	for _, c := range []struct {
		to     string
		closed bool
		labels []string
	}{
		{"Doing", false, []string{"bug", "Doing"}},
		{"Review", false, []string{"bug", "Review"}},
		{"Closed", true, []string{"bug"}},
		{"Doing", false, []string{"bug", "Doing"}},
		{"Open", false, []string{"bug"}},
	} {
		card, err := setup.Card(ask(setup.ReadRequest("7")))
		if err != nil {
			t.Fatal(err)
		}
		ask(setup.MoveRequest("7", card, c.to))
		if got := s.Issues["7"]; got.Closed != c.closed || !slices.Equal(got.Labels, c.labels) {
			t.Errorf("to %s: %+v", c.to, got)
		}
		at(c.to)
	}
	s.Boards[0].Lists[1].Label, s.Issues["7"].Labels, s.Open = "In work", []string{"In work"}, "Відкриті"
	at("Doing")

	for name, c := range map[string]struct {
		says   string
		change func(*gitlabboardstest.Service)
	}{
		"in two lists":   {"several columns", func(s *gitlabboardstest.Service) { s.Issues["7"].Labels = []string{"Doing", "Review"} }},
		"not counted":    {"does not say of each column", func(s *gitlabboardstest.Service) { s.Boards[0].Lists[2].Uncounted = true }},
		"a list is gone": {"no column Open", func(s *gitlabboardstest.Service) { s.Boards[0].Lists = s.Boards[0].Lists[1:] }},
		"no such issue":  {"no card on this board", func(s *gitlabboardstest.Service) { delete(s.Issues, "7") }},
		"no such board":  {"nothing at", func(s *gitlabboardstest.Service) { s.Boards = nil }},
		"not shown":      {"nothing at", func(s *gitlabboardstest.Service) { s.Private = true }},
	} {
		s := serving(t, gitlabboardstest.Made(12, "Development", "Doing", "Review"))
		c.change(s)
		column, err := asks().Try(ctx, by(ada), setup, "7")
		if err == nil {
			t.Errorf("%s: it stands in %q", name, column)
			continue
		}
		if e := trackerError(t, err); !strings.HasPrefix(e.Why, "GitLab does not say where the card is: ") || !strings.Contains(e.Why, c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, issue := range []string{"", "07", "7\"", "SHOP-7"} {
		if _, err := asks().Try(ctx, by(ada), setup, issue); trackerError(t, err).Left {
			t.Errorf("%q was asked for: %v", issue, err)
		}
	}
}

// frozen is the section as this release writes it. It never changes: a board that was allowed keeps moving after Reel
// has learned to write another.
const frozen = `
http:
    address: https://gitlab.example.com:8443
    page: https://gitlab.example.com:8443/acme/web/shop/-/boards/12
    auth:
        from: glab
        header: Authorization
        prefix: 'Bearer '
    who:
        get: /api/v4/user
        name: username
columns: [Open, Doing, Review, Closed]
ids: {Open: "121", Doing: "123", Review: "124", Closed: "122"}
policy: forward
moves: {started: Doing, opened: Review, merged: Closed}
read:
    post: /api/graphql
    body:
        query: 'query($path:ID!,$board:BoardID!,$issue:String!){project(fullPath:$path){board(id:$board){lists(first:100,issueFilters:{iids:[$issue]}){nodes{id title issuesCount}}}}}'
        variables: {path: acme/web/shop, board: 'gid://gitlab/Board/12', issue: '{issue}'}
    column: data.project.board.lists.nodes[issuesCount=1].title
    column_id: data.project.board.lists.nodes[issuesCount=1].id
move:
    post: /api/graphql
    body:
        query: 'mutation($path:ID!,$board:BoardID!,$issue:String!,$from:ID!,$to:ID!){issueMoveList(input:{projectPath:$path,boardId:$board,iid:$issue,fromListId:$from,toListId:$to}){errors}}'
        variables: {path: acme/web/shop, board: 'gid://gitlab/Board/12', issue: '{issue}', from: '{from_id}', to: '{column_id}'}
`

func parsed(t *testing.T, text string) external.DeclaredBoard {
	t.Helper()
	var d external.DeclaredBoard
	if err := yaml.Load([]byte(text), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// AC-10, AC-14: the token of glab goes with what a release of Reel wrote, and with nothing that differs by a letter. The
// page a person is shown is that of the board the requests are about.
func TestTheTokenGoesOnlyWithTheRequestsOfTheSetup(t *testing.T) {
	setup := built(t, chosen())
	content, err := yaml.Dump(setup.DeclaredBoard)
	if err != nil {
		t.Fatal(err)
	}
	again, err := external.BuildBoard(parsed(t, string(content)), nil)
	if err != nil || again.Digest != setup.Digest || Takes(again) != nil {
		t.Fatalf("what the setup writes is not what it reads: %v %v\n%s", err, Takes(again), content)
	}
	old, err := external.BuildBoard(parsed(t, frozen), nil)
	if err != nil || Takes(old) != nil || old.Digest != setup.Digest {
		t.Fatalf("the section of this release: %v %v", err, Takes(old))
	}
	// The team's own part of the section is theirs, and so is the server: glab gives the token of that one alone.
	free := parsed(t, strings.ReplaceAll(frozen, site, "https://gitlab.com"))
	free.Columns, free.IDs, free.Policy = []string{"Closed", "Doing", "Review"}, map[string]string{"Closed": "122", "Doing": "123", "Review": "124"}, external.Ask
	if s, err := external.BuildBoard(free, nil); err != nil || Takes(s) != nil {
		t.Errorf("other columns on another server: %v %v", err, Takes(s))
	}
	for name, change := range map[string][2]string{
		"another address":         {"address: https://gitlab.example.com:8443", "address: https://gitlab.example.org"},
		"a path in the address":   {"address: https://gitlab.example.com:8443", "address: https://gitlab.example.com:8443/api"},
		"another path":            {"post: /api/graphql", "post: /api/graphql/"},
		"another header":          {"header: Authorization", "header: PRIVATE-TOKEN"},
		"another prefix":          {"'Bearer '", "'token '"},
		"another who":             {"get: /api/v4/user", "get: /api/v4/users"},
		"another name":            {"name: username", "name: name"},
		"the page of another":     {"/-/boards/12", "/-/boards/13"},
		"a page elsewhere":        {"page: https://gitlab.example.com:8443/", "page: https://gitlab.example.org/"},
		"no page":                 {"    page: https://gitlab.example.com:8443/acme/web/shop/-/boards/12\n", ""},
		"a reading of more":       {"nodes{id title issuesCount}", "nodes{id title issuesCount position}"},
		"a blank in a reading":    {"$issue:String!){project(", "$issue:String!) {project("},
		"another mutation":        {"issueMoveList(", "issueSetLocked("},
		"another project moved":   {"path: acme/web/shop, board: 'gid://gitlab/Board/12', issue: '{issue}', from", "path: acme/web/other, board: 'gid://gitlab/Board/12', issue: '{issue}', from"},
		"another board moved":     {"board: 'gid://gitlab/Board/12', issue: '{issue}', from", "board: 'gid://gitlab/Board/13', issue: '{issue}', from"},
		"another issue moved":     {"issue: '{issue}', from", "issue: '1{issue}', from"},
		"from another list":       {"from: '{from_id}'", "from: '{column_id}'"},
		"one variable more":       {"to: '{column_id}'}", "to: '{column_id}', more: x}"},
		"a list of its own":       {"to: '{column_id}'}", "to: '{column_id}1'}"},
		"a column by its label":   {"nodes[issuesCount=1].title", "nodes[issuesCount=1].label"},
		"a column with two in it": {"column_id: data.project.board.lists.nodes[issuesCount=1].id", "column_id: data.project.board.lists.nodes[issuesCount=2].id"},
	} {
		text := strings.ReplaceAll(frozen, change[0], change[1])
		s, err := external.BuildBoard(parsed(t, text), nil)
		if err != nil || text == frozen {
			t.Errorf("%s: no section to refuse: %v", name, err)
			continue
		}
		if err := Takes(s); err == nil {
			t.Errorf("%s: the token goes with it", name)
		} else if !strings.Contains(err.Error(), "glab") {
			t.Errorf("%s: %v", name, err)
		}
	}
	board := &httpapi.Board{Programs: map[string]httpapi.Program{Program: {Takes: Takes}}}
	if board.Takes(setup) != nil || setup.HTTP.Auth.From != Program {
		t.Error("the section names another program than the client knows")
	}
}

// What a person may type or a project may be called reaches the section as a text alone.
func TestASectionIsWrittenOnlyFromWhatGitLabGives(t *testing.T) {
	for name, change := range map[string]func(*external.SectionDraft){
		"no address":      func(d *external.SectionDraft) { d.Address = "" },
		"another form":    func(d *external.SectionDraft) { d.Address = "http://gitlab.example.com" },
		"no board":        func(d *external.SectionDraft) { d.Place = "" },
		"a board of /":    func(d *external.SectionDraft) { d.Place = "12/../13" },
		"no columns":      func(d *external.SectionDraft) { d.Columns = nil },
		"no project":      func(d *external.SectionDraft) { d.Repository = "" },
		"no group":        func(d *external.SectionDraft) { d.Owner = "" },
		"a project of ..": func(d *external.SectionDraft) { d.Owner = "acme/.." },
	} {
		draft := chosen()
		change(&draft)
		if board, err := asks().Section(draft); err == nil {
			t.Errorf("%s: %+v", name, board)
		}
	}
	// Ids of columns that were taken out are not written.
	draft := chosen()
	draft.Columns = draft.Columns[1:]
	if setup := built(t, draft); len(setup.IDs) != 3 {
		t.Errorf("%+v", setup.IDs)
	}
	sample := asks().Sample("acme/web", "shop")
	sample.Address = site
	built(t, sample)
}

// AC-01, AC-02
func TestTheWordsAreThoseOfTheServerOfTheProject(t *testing.T) {
	company := forge.Repository{Kind: "gitlab", Host: "gitlab.example.com:8443", Owner: "acme/web", Name: "shop"}
	w := asks().Words(company)
	if w.Kind != Kind || w.Program != Program || w.Host != company.Host || w.Address != site || w.Site != site+"/acme/web/shop/-/boards" || w.Noun != "board" || w.None == "" || w.Where != "" ||
		w.Templates == nil || !strings.Contains(w.Effect, "closes its issue") || w.Columns == "" {
		t.Errorf("%+v", w)
	}
	// A GitHub of a company is another server than any GitLab.
	for _, r := range []forge.Repository{{}, {Kind: "github", Host: "git.example.com", Owner: "acme", Name: "shop"}} {
		if w := asks().Words(r); w.Host != "gitlab.com" || w.Address != "https://gitlab.com" || w.Site != "" || w.Program != Program {
			t.Errorf("%+v: %+v", r, w)
		}
	}
	if n := asks().Numbers(""); n.Example != "1" || n.Pattern != "[0-9]+" {
		t.Errorf("%+v", n)
	}
}

// AC-04: Reel makes no board, whatever it is asked.
func TestNoBoardIsMade(t *testing.T) {
	s := serving(t)
	draft := external.PlaceDraft{Name: "Development"}
	if err := asks().Check(draft); err == nil {
		t.Error("a draft is taken")
	}
	if made, err := asks().Create(ctx, by(ada), draft); err == nil || trackerError(t, err).Left {
		t.Errorf("%+v %v", made, err)
	}
	if found, ok, err := asks().Find(ctx, by(ada), draft); err == nil || ok || trackerError(t, err).Left {
		t.Errorf("%+v %v %v", found, ok, err)
	}
	if got := s.Got(""); len(got) != 0 {
		t.Errorf("%s", fmt.Sprint(got))
	}
}
