package githubprojects

import (
	"context"
	"encoding/json"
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

	"github.com/fapost-reel/reel/adapters/board/githubprojects/githubprojectstest"
	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	olena = "gho_olena0123456789"
	taras = "gho_taras0123456789"
)

var (
	ctx = context.Background()
	// asked is the GitHub of the running test.
	asked atomic.Pointer[githubprojectstest.Service]
)

// TestMain leads api.github.com to a server of the tests, over TLS as it really is, and no request anywhere else.
func TestMain(m *testing.M) {
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Load().ServeHTTP(w, r) }))
	real := http.DefaultTransport.(*http.Transport)
	real.TLSClientConfig, real.Proxy = front.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), nil
	// The certificate of a test server is of example.com.
	real.TLSClientConfig.ServerName = "example.com"
	real.DialContext = func(ctx context.Context, network, to string) (net.Conn, error) {
		if to != "api.github.com:443" {
			return nil, errors.New("a test reaches no other host than its own: " + to)
		}
		return new(net.Dialer).DialContext(ctx, network, front.Listener.Addr().String())
	}
	code := m.Run()
	front.CloseClientConnections()
	os.Exit(code)
}

// serving is a GitHub where Olena may do all, and Taras only look at projects.
func serving(t *testing.T, projects ...*githubprojectstest.Project) *githubprojectstest.Service {
	t.Helper()
	s := &githubprojectstest.Service{Owner: "acme", Repository: "shop", Issues: []string{"12", "13"}, Projects: projects,
		Users: map[string]githubprojectstest.User{olena: {Login: "olena", Scopes: "gist, project, repo", Creates: true}, taras: {Login: "taras", Scopes: "read:project, repo"}}}
	asked.Store(s)
	return s
}

func by(token string) external.TrackerAt {
	return external.TrackerAt{Address: "https://api.github.com", Owner: "acme", Repository: "shop", Token: []byte(token)}
}

// asks is a connector whose first request waits for nothing.
func asks() external.Connector { return &Connector{HTTP: &httpapi.Board{}} }

func trackerError(t *testing.T, err error) *external.TrackerError {
	t.Helper()
	var e *external.TrackerError
	if !errors.As(err, &e) {
		t.Fatalf("no TrackerError: %v", err)
	}
	return e
}

// chosen is what a person chose of a project as GitHub makes it.
func chosen() external.SectionDraft {
	return external.SectionDraft{Address: "https://api.github.com", Owner: "acme", Repository: "shop", Place: "PVT_kwDO3", Page: "https://github.com/orgs/acme/projects/3",
		Field: "PVTSSF_s3", Columns: []string{"Todo", "In Progress", "Done"}, IDs: map[string]string{"Todo": "f75ad846", "In Progress": "47e90164", "Done": "98236657"},
		Policy: external.Forward, Moves: external.BoardMoves{Started: "In Progress", Merged: "Done"}}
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

// AC-03: the right that is missing is told before anything is chosen, with the command that adds it.
func TestATokenWithoutTheRightToProjectsIsToldAtOnce(t *testing.T) {
	s := serving(t)
	if who, err := asks().Who(ctx, by(olena)); err != nil || who != (external.Asker{ID: "olena", Login: "olena"}) {
		t.Errorf("%+v %v", who, err)
	}
	for _, scopes := range []string{"", "repo", "read:project, repo", "projects"} {
		s.Users[taras] = githubprojectstest.User{Login: "taras", Scopes: scopes}
		_, err := asks().Who(ctx, by(taras))
		if e := trackerError(t, err); !e.Right || !strings.Contains(e.Why, "taras") || !strings.Contains(e.Why, "gh auth refresh --hostname github.com --scopes project") ||
			!strings.Contains(e.Why, "gh auth login --hostname github.com --scopes project") || strings.Contains(e.Why, "auth switch") {
			t.Errorf("%q: %v", scopes, err)
		}
	}
	// A token of another kind lists no rights: Reel does not guess, and the first refusal says the same.
	s.Users[taras] = githubprojectstest.User{Login: "taras", Silent: true}
	if who, err := asks().Who(ctx, by(taras)); err != nil || who.Login != "taras" {
		t.Errorf("a token that lists nothing: %+v %v", who, err)
	}
	if _, _, err := asks().Places(ctx, by(taras), ""); !trackerError(t, err).Right || !strings.Contains(err.Error(), "gh auth refresh") {
		t.Errorf("its first refusal: %v", err)
	}
}

func names(places []external.TrackerPlace) (out []string) {
	for _, p := range places {
		out = append(out, p.Name)
	}
	return out
}

// AC-05
func TestThePlacesAreTheOpenProjectsAPersonMayChange(t *testing.T) {
	made := func(n int, title string, change func(*githubprojectstest.Project)) *githubprojectstest.Project {
		p := githubprojectstest.Made(n, title, "olena")
		change(p)
		return p
	}
	as := func(*githubprojectstest.Project) {}
	s := serving(t, made(1, "Roadmap", func(p *githubprojectstest.Project) { p.Linked = false }), made(2, "Closed", func(p *githubprojectstest.Project) { p.Closed = true }),
		made(3, "Shop", as), made(4, "Template", func(p *githubprojectstest.Project) { p.Template = true }), made(5, "Another's", func(p *githubprojectstest.Project) { p.Locked = true }))
	places, more, err := asks().Places(ctx, by(taras), "")
	if err != nil || more || !slices.Equal(names(places), []string{"Shop", "Roadmap"}) {
		t.Fatalf("%v %v %v", places, more, err)
	}
	if places[0] != (external.TrackerPlace{ID: "PVT_kwDO3", Name: "Shop", Page: "https://github.com/orgs/acme/projects/3"}) {
		t.Errorf("%+v", places[0])
	}
	if places, _, err := asks().Places(ctx, by(taras), `road" }`); err != nil || len(places) != 0 {
		t.Errorf("a search is a text and no part of the request: %v %v", places, err)
	}
	if places, _, _ := asks().Places(ctx, by(taras), "road"); !slices.Equal(names(places), []string{"Roadmap"}) {
		t.Errorf("a search: %v", places)
	}
	for n := range 60 {
		s.Projects = append(s.Projects, made(10+n, fmt.Sprint("Other ", n), func(p *githubprojectstest.Project) { p.Linked = false }))
	}
	if places, more, _ := asks().Places(ctx, by(taras), ""); !more || places[0].Name != "Shop" {
		t.Errorf("there are others: %v %v", places, more)
	}
	elsewhere := by(taras)
	elsewhere.Repository = "gone"
	if _, _, err := asks().Places(ctx, elsewhere, ""); trackerError(t, err).Status != 404 {
		t.Errorf("a repository that is not there: %v", err)
	}
}

// AC-07: a field of the issues, and one that holds no single choice, is no field of columns.
func TestTheColumnsAreTheOptionsOfTheProjectsOwnFields(t *testing.T) {
	p := githubprojectstest.Made(3, "Shop", "olena")
	p.Fields = append(p.Fields, githubprojectstest.Field{ID: "PVTSSF_i", Name: "Priority", Issue: true, Options: []githubprojectstest.Option{{ID: "1", Name: "High"}, {ID: "2", Name: "Low"}}},
		githubprojectstest.Field{ID: "PVTSSF_z", Name: "Size", Options: []githubprojectstest.Option{{ID: "a", Name: "S"}, {ID: "b", Name: "L "}, {ID: "c", Name: "S"}, {ID: "d", Name: "M\u202e"}}})
	serving(t, p)
	fields, err := asks().Fields(ctx, by(taras), "PVT_kwDO3")
	if err != nil || len(fields) != 2 {
		t.Fatalf("%+v %v", fields, err)
	}
	if f := fields[0]; f.ID != "PVTSSF_s3" || f.Name != "Status" || !slices.Equal(f.Columns, []external.StateColumn{{ID: "f75ad846", Name: "Todo"}, {ID: "47e90164", Name: "In Progress"}, {ID: "98236657", Name: "Done"}}) {
		t.Errorf("%+v", f)
	}
	if f := fields[1]; len(f.Columns) != 1 || len(f.Unfit) != 3 {
		t.Errorf("names that are none: %+v", f)
	}
	for _, id := range []string{"", `x"){`, "PVT_x]"} {
		if _, err := asks().Fields(ctx, by(taras), id); trackerError(t, err).Left {
			t.Errorf("%q was asked for: %v", id, err)
		}
	}
}

// AC-06
func TestAProjectIsMadeByOneRequest(t *testing.T) {
	s := serving(t)
	draft := external.PlaceDraft{Name: `Shop "2" {`, Leader: "olena"}
	made, err := asks().Create(ctx, by(olena), draft)
	if err != nil || made.ID != "PVT_kwDO100" || made.Page != "https://github.com/orgs/acme/projects/100" || len(s.Got("mutation")) != 1 || len(s.Got("")) != 2 {
		t.Fatalf("%+v %v %v", made, err, s.Got(""))
	}
	if s.Projects[0].Title != draft.Name {
		t.Errorf("the title is another: %q", s.Projects[0].Title)
	}
	for _, name := range []string{"", " Shop", "Shop\n", strings.Repeat("x", 101)} {
		if asks().Check(external.PlaceDraft{Name: name}) == nil {
			t.Errorf("%q is a name", name)
		}
		if _, err := asks().Create(ctx, by(olena), external.PlaceDraft{Name: name}); trackerError(t, err).Left {
			t.Errorf("%q was asked for: %v", name, err)
		}
	}
	if _, err := asks().Create(ctx, by(taras), draft); trackerError(t, err).Status != 403 || !trackerError(t, err).Right {
		t.Errorf("without the right: %v", err)
	}
	s.Users[olena] = githubprojectstest.User{Login: "olena", Scopes: "project"}
	if _, err := asks().Create(ctx, by(olena), draft); trackerError(t, err).Status != 403 || !strings.Contains(err.Error(), "acme") {
		t.Errorf("the owner forbids it: %v", err)
	}
	// What failed before the request that makes is no request for a project.
	s.Before = func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(502); return true }
	if _, err := asks().Create(ctx, by(olena), draft); trackerError(t, err).Left {
		t.Errorf("the ids could not be read: %v", err)
	}
	// One Reel does not know, on the request that makes, leaves open whether it did.
	n := 0
	s.Before = func(w http.ResponseWriter, _ *http.Request) bool {
		if n++; n == 2 {
			fmt.Fprint(w, `{"data":{"createProjectV2":null},"errors":[{"type":"SOMETHING_NEW","message":"GITHUBS WORD"}]}`)
		}
		return n == 2
	}
	if _, err := asks().Create(ctx, by(olena), draft); !trackerError(t, err).Left || trackerError(t, err).Status != 200 || strings.Contains(err.Error(), "WORD") {
		t.Errorf("an error of a new type: %v", err)
	}
}

// AC-06: GitHub answers to the old name of a repository with the one it is now, whose owner is another than the page named.
func TestARepositoryThatWasRenamedIsNotFollowed(t *testing.T) {
	s := serving(t)
	s.Was = "octocat/shop"
	old := by(olena)
	old.Owner = "octocat"
	if _, _, err := asks().Places(ctx, old, ""); trackerError(t, err).Status != 404 {
		t.Errorf("its projects: %v", err)
	}
	if _, err := asks().Create(ctx, old, external.PlaceDraft{Name: "Shop", Leader: "olena"}); trackerError(t, err).Status != 404 || trackerError(t, err).Left {
		t.Errorf("a new one: %v", err)
	}
	if len(s.Got("mutation")) != 0 || len(s.Projects) != 0 {
		t.Errorf("a project was made for another owner: %v", s.Got("mutation"))
	}
}

// AC-06: a title is no name of its own, so another's project of that title is not the one asked for.
func TestAProjectIsFoundByItsTitleAndItsMaker(t *testing.T) {
	ours, theirs, older := githubprojectstest.Made(7, "Shop", "olena"), githubprojectstest.Made(8, "Shop", "taras"), githubprojectstest.Made(6, "Shop", "olena")
	nobodys := githubprojectstest.Made(9, "Shop", "")
	draft := external.PlaceDraft{Name: "Shop", Leader: "olena"}
	for name, c := range map[string]struct {
		there  []*githubprojectstest.Project
		draft  external.PlaceDraft
		id, by string
	}{
		"none":                         {nil, draft, "", ""},
		"another's":                    {[]*githubprojectstest.Project{theirs}, draft, "", ""},
		"ours before another's":        {[]*githubprojectstest.Project{ours, theirs}, draft, "PVT_kwDO7", "olena"},
		"the newest of ours":           {[]*githubprojectstest.Project{older, ours}, draft, "PVT_kwDO7", "olena"},
		"ours before a nameless one":   {[]*githubprojectstest.Project{ours, nobodys}, draft, "PVT_kwDO7", "olena"},
		"whose maker is not said":      {[]*githubprojectstest.Project{nobodys, theirs}, draft, "PVT_kwDO9", ""},
		"a title that only looks so":   {[]*githubprojectstest.Project{githubprojectstest.Made(5, "Shop 2", "olena"), githubprojectstest.Made(4, "shop", "olena")}, draft, "", ""},
		"anybody's, before it is made": {[]*githubprojectstest.Project{theirs}, external.PlaceDraft{Name: "Shop"}, "PVT_kwDO8", "taras"},
	} {
		s := serving(t, c.there...)
		found, ok, err := asks().Find(ctx, by(olena), c.draft)
		if err != nil || ok != (c.id != "") || found.ID != c.id || found.By != c.by || len(s.Got("")) != 1 {
			t.Errorf("%s: %+v %v %v", name, found, ok, err)
		}
	}
	s := serving(t)
	gone := by(olena)
	gone.Owner = "nobody"
	if _, _, err := asks().Find(ctx, gone, draft); err == nil {
		t.Error("an owner that is not shown is read as one without the project")
	}
	s.Before = func(w http.ResponseWriter, _ *http.Request) bool { fmt.Fprint(w, `{"data":{}}`); return true }
	if _, _, err := asks().Find(ctx, by(olena), draft); err == nil {
		t.Error("an answer of another form is read as no project")
	}
}

// AC-08, AC-10: the field is known by its id, so that a new name of it makes no card one without a status.
func TestACardIsReadAsTheSectionReadsIt(t *testing.T) {
	p := githubprojectstest.Made(3, "Shop", "olena")
	other := githubprojectstest.Made(4, "Other", "olena")
	other.Cards["12"] = &githubprojectstest.Card{ID: "PVTI_other", Values: map[string]string{"PVTSSF_s4": "Todo"}}
	p.Cards["12"] = &githubprojectstest.Card{ID: "PVTI_12", Values: map[string]string{"PVTSSF_s3": "Done"}}
	s := serving(t, other, p)
	setup := built(t, chosen())
	read := func(says string) {
		t.Helper()
		column, err := asks().Try(ctx, by(taras), setup, "12")
		if says == "" && (err == nil || strings.Contains(err.Error(), "WORD")) || says != "" && (err != nil || column != says) {
			t.Errorf("%q and not %q: %v", column, says, err)
		}
	}
	read("Done")
	p.Fields[1].Name = "Stage"
	read("Done")
	p.Cards["12"].Values = nil
	read("Todo")
	p.Cards["12"].Archived = true
	read("")
	delete(p.Cards, "12")
	read("")
	s.Issues = nil
	read("")
	if _, err := asks().Try(ctx, by(taras), setup, ""); err == nil {
		t.Error("no number was read")
	}
}

// frozen is the section as this release writes it. It never changes: a board that was allowed keeps moving after Reel
// has learned to write another.
const frozen = `
http:
    address: https://api.github.com
    page: https://github.com/orgs/acme/projects/3
    auth:
        from: gh
        header: Authorization
        prefix: 'Bearer '
    who:
        get: /user
        name: login
columns: [Todo, In Progress, Done]
ids: {Todo: f75ad846, In Progress: "47e90164", Done: "98236657"}
policy: forward
moves: {started: In Progress, merged: Done}
read:
    post: /graphql
    body:
        query: 'query($url:URI!){resource(url:$url){... on Issue{projectItems(first:100,includeArchived:false){nodes{id project{id} fieldValues(first:100){nodes{... on ProjectV2ItemFieldSingleSelectValue{name field{... on ProjectV2SingleSelectField{id}}}}}}}}}}'
        variables: {url: 'https://github.com/acme/shop/issues/{issue}'}
    column: data.resource.projectItems.nodes[project.id=PVT_kwDO3].fieldValues.nodes[field.id=PVTSSF_s3].name
    item: data.resource.projectItems.nodes[project.id=PVT_kwDO3].id
    none: Todo
move:
    post: /graphql
    body:
        query: 'mutation($project:ID!,$item:ID!,$field:ID!,$option:String!){updateProjectV2ItemFieldValue(input:{projectId:$project,itemId:$item,fieldId:$field,value:{singleSelectOptionId:$option}}){projectV2Item{id}}}'
        variables: {project: PVT_kwDO3, item: '{item}', field: PVTSSF_s3, option: '{column_id}'}
`

func parsed(t *testing.T, text string) external.DeclaredBoard {
	t.Helper()
	var d external.DeclaredBoard
	if err := yaml.Load([]byte(text), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// AC-04, AC-14: the token of gh goes with what a release of Reel wrote, and with nothing that differs by a letter.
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
	if err != nil || Takes(old) != nil {
		t.Fatalf("the section of this release: %v %v", err, Takes(old))
	}
	// The team's own part of the section is theirs.
	free := parsed(t, frozen)
	free.Columns, free.Policy, free.Read.None = []string{"Done", "Todo", "In Progress"}, external.Ask, "In Progress"
	if s, err := external.BuildBoard(free, nil); err != nil || Takes(s) != nil {
		t.Errorf("other columns: %v %v", err, Takes(s))
	}
	refused := 0
	for name, change := range map[string][2]string{
		"another address":       {"https://api.github.com", "https://api.github.example.com"},
		"another path":          {"post: /graphql", "post: /graphql/"},
		"another header":        {"header: Authorization", "header: X-Token"},
		"another prefix":        {"'Bearer '", "'token '"},
		"another who":           {"get: /user", "get: /users"},
		"another page":          {"https://github.com/orgs/acme/projects/3", "https://github.com/acme/shop"},
		"a page elsewhere":      {"https://github.com/orgs/acme/projects/3", "https://github.example.com/orgs/acme/projects/3"},
		"a reading of more":     {"nodes{id project{id}", "nodes{id project{id title}"},
		"a blank in a reading":  {"query($url:URI!){", "query($url:URI!) {"},
		"another mutation":      {"updateProjectV2ItemFieldValue(", "deleteProjectV2Item("},
		"another project moved": {"{project: PVT_kwDO3,", "{project: PVT_kwDO4,"},
		"another field read":    {"[field.id=PVTSSF_s3].name", "[field.id=PVTSSF_s4].name"},
		"another item":          {"[project.id=PVT_kwDO3].id", "[project.id=PVT_kwDO4].id"},
		"an issue elsewhere":    {"https://github.com/acme/shop/issues/{issue}", "https://github.com/acme/shop/pull/{issue}"},
		"a way up":              {"https://github.com/acme/shop/issues/{issue}", "https://github.com/acme/../issues/{issue}"},
		"one variable more":     {"option: '{column_id}'}", "option: '{column_id}', more: x}"},
		"a choice of its own":   {"option: '{column_id}'}", "option: '{column_id}!'}"},
	} {
		d := parsed(t, strings.ReplaceAll(frozen, change[0], change[1]))
		s, err := external.BuildBoard(d, nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if err := Takes(s); err == nil {
			t.Errorf("%s: the token goes with it", name)
		} else if refused++; !strings.Contains(err.Error(), "gh") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if refused == 0 {
		t.Error("nothing was refused")
	}
	board := &httpapi.Board{Programs: map[string]httpapi.Program{Program: {Takes: Takes}}}
	if board.Takes(setup) != nil || setup.HTTP.Auth.From != Program {
		t.Error("the section names another program than the client knows")
	}
}

// What a person may type or a repository may be called reaches the section as a text alone.
func TestASectionIsWrittenOnlyFromWhatGitHubGives(t *testing.T) {
	for name, change := range map[string]func(*external.SectionDraft){
		"another address": func(d *external.SectionDraft) { d.Address = "https://example.com" },
		"no project":      func(d *external.SectionDraft) { d.Place = "" },
		"a project of ]":  func(d *external.SectionDraft) { d.Place = "PVT_x].id" },
		"no field":        func(d *external.SectionDraft) { d.Field = "" },
		"no columns":      func(d *external.SectionDraft) { d.Columns = nil },
		"another page":    func(d *external.SectionDraft) { d.Page = "https://example.com/orgs/acme/projects/3" },
		"no repository":   func(d *external.SectionDraft) { d.Repository = "" },
		"a repository ..": func(d *external.SectionDraft) { d.Repository = ".." },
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
	if setup := built(t, draft); len(setup.IDs) != 2 || setup.Read.None != "In Progress" {
		t.Errorf("%+v", setup.IDs)
	}
}

func TestTheNumbersAreThoseOfTheRepository(t *testing.T) {
	if n := asks().Numbers(""); n.Example != "1" || n.Pattern != "[0-9]+" {
		t.Errorf("%+v", n)
	}
	w := asks().Words(forge.Repository{Host: "github.com", Owner: "acme", Name: "shop"})
	if content, _ := json.Marshal(w); w.Kind != Kind || w.Program != Program || w.Host != "github.com" || w.Short != "" || !strings.HasSuffix(w.Columns, "{field} in the order your cards go through them. GitHub does not say which of these end an issue.") || !strings.Contains(string(content), "acme/shop") || !strings.Contains(w.Issues, "Auto-add") {
		t.Errorf("%+v", w)
	}
}
