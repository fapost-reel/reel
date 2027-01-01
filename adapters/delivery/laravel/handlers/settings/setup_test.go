package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	delivery "github.com/fapost-reel/reel/adapters/delivery/laravel"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/secrets"
)

// steps stands for the leader in a setup. It keeps what it is asked, and answers err to everything where that is set.
type steps struct {
	settings.Boards
	asked []string
	// at are the places the steps were asked for, one for each step that takes one.
	at    []lead.BoardAt
	err   error
	end   lead.PlaceEnd
	setup external.Setup
}

func (s *steps) ask(format string, with ...any) error {
	s.asked = append(s.asked, fmt.Sprintf(format, with...))
	return s.err
}

func (s *steps) KeepsTrackers() error { return nil }

func (s *steps) SaveSetupTracker(_ context.Context, at lead.BoardAt, address string, _ []byte) error {
	s.at = append(s.at, at)
	return s.ask("token %s", address)
}

func (s *steps) StartBoard(_ context.Context, at lead.BoardAt) (lead.BoardStart, error) {
	s.at = append(s.at, at)
	return lead.BoardStart{Stages: []string{"qa"}, Level: reach.PullRequest, Trackers: []external.TrackerWords{{Kind: "k1", Title: "k2", Name: "k3", Host: "k4",
		Address: "k5", Example: "k6", Program: "k7", Rights: "k8", Noun: "k18", None: "k19", Site: "k20", Short: "k13", ShortForm: "k14", ShortSays: "k15",
		Templates: []external.PlaceTemplate{{Value: "k16", Name: "k17"}}, Templated: "k9", Where: "k10", Issues: "k11", Fieldless: "k12", Columns: "k21", Effect: "k22"}}}, s.ask("start")
}

func (s *steps) SetupAccount(_ context.Context, at lead.BoardAt) (string, error) {
	s.at = append(s.at, at)
	return "octocat", s.ask("account")
}

func (s *steps) BoardPlaces(_ context.Context, at lead.BoardAt, address, search string) ([]external.TrackerPlace, bool, error) {
	s.at = append(s.at, at)
	return []external.TrackerPlace{{ID: "0-7", Name: "<b>Bookshelf</b>", Short: "BOOK", Page: "https://it.example.com/3", By: "1-7"}}, true, s.ask("places %s %s", address, search)
}

func (s *steps) BoardFields(_ context.Context, at lead.BoardAt, address, place string) ([]external.StateField, error) {
	s.at = append(s.at, at)
	return []external.StateField{{ID: "f1", Name: "Stage", Columns: []external.StateColumn{{ID: "o1", Name: "Backlog"}, {Name: "Done", Resolved: true}}, Unfit: []string{"{odd}"}}},
		s.ask("fields %s %s", address, place)
}

func (s *steps) NumbersFit(_ context.Context, at lead.BoardAt, short string) (string, error) {
	s.at = append(s.at, at)
	return "no card of " + short + " would move", s.ask("numbers %s", short)
}

func (s *steps) CreatePlace(_ context.Context, at lead.BoardAt, address string, d external.PlaceDraft) (lead.PlaceEnd, error) {
	s.at = append(s.at, at)
	return s.end, s.ask("create %s %s %s %s", address, d.Name, d.Short, d.Template)
}

func (s *steps) SettlePlace(_ context.Context, at lead.BoardAt, named string, word lead.PlaceWord) (lead.PlaceEnd, error) {
	s.at = append(s.at, at)
	return s.end, s.ask("settle %s %s", named, word)
}

func (s *steps) TryBoard(_ context.Context, at lead.BoardAt, d external.SectionDraft, issue string) (string, error) {
	s.at = append(s.at, at)
	return "In Progress", s.ask("try %s %+v", issue, d)
}

func (s *steps) PreviewBoard(_ context.Context, at lead.BoardAt, d external.SectionDraft) (lead.BoardPreview, error) {
	s.at = append(s.at, at)
	return lead.BoardPreview{Old: "a", New: "b", Created: true, Digest: "d1", Setup: s.setup, Level: reach.Merge}, s.ask("preview %+v", d)
}

func (s *steps) BoardEffect(what external.Setup) string { return "closes by " + what.Digest }

func (s *steps) SendBoard(_ context.Context, at lead.BoardAt, d external.SectionDraft, digest string) (nodes.FileChange, error) {
	s.at = append(s.at, at)
	return nodes.FileChange{}, s.ask("send %s %+v", digest, d)
}

// taking is a folder that Reel can take up, or why git is held off it, and a forge that takes its connection.
type taking struct {
	attach.Folder
	lead.Publisher
	lead.Connector
	lead.Outbox
	held error
}

func (f *taking) Free(context.Context, string) error { return f.held }

func (*taking) Branch(context.Context, string) (attach.Branch, error) {
	return attach.Branch{State: attach.BranchNone, On: "main"}, nil
}

func (*taking) Propose(context.Context, string, *attach.Tracker) (attach.Proposal, error) {
	return attach.Proposal{Board: &attach.AddedBoard{}}, nil
}

func (*taking) HasOrigin(context.Context, string) (bool, error) { return true, nil }

func (*taking) Attached(context.Context, string, string) (bool, error) { return false, nil }

func (*taking) TeamFile(context.Context, string, string) ([]byte, bool, error) {
	return nil, false, nil
}

func (*taking) DefaultBranch(context.Context, string, string) (string, error) { return "main", nil }

// folder is a repository on this Mac that is no project of the list.
func (p *page) folder() string {
	p.Helper()
	root, err := filepath.EvalSymlinks(p.TempDir())
	p.Must(errors.Join(err, os.Mkdir(filepath.Join(root, ".git"), 0o700)))
	p.Must(p.Engine.SetTrust(p.Ctx, "", root, true))
	return root
}

// takes gives the page the folders of this Mac.
func (p *page) takes(d *delivery.Deps, held error) *taking {
	f := &taking{held: held}
	d.Acts = acts.New(p.Engine, nil, "")
	d.Acts.Folder = f
	return f
}

func stepping(t *testing.T) (p *page, s *steps, at string) {
	p, s = thisMac(t), &steps{setup: overHTTP(t, false)}
	d := p.Deps()
	p.takes(&d, nil)
	d.Tokens, d.Boards = &locker{all: map[secrets.Name][]byte{secrets.Tracker(tracked): []byte(trackerToken)}}, s
	p.Serve(d)
	return p, s, "/projects/" + p.Project.ID + "/settings"
}

// told is the answer to a press that the page reads itself.
func (p *page) told(at, path, body string, out any) {
	p.Helper()
	got := p.Post(at, path, body)
	if got.Status != 200 {
		p.Fatalf("%s: %d %s", path, got.Status, got.HTML)
	}
	p.Must(json.Unmarshal([]byte(got.HTML), out))
}

const drafted = `"address":"` + tracked + `","place":"0-7","page":"https://it.example.com/3","field":"State","ids":{"Open":"o1"},"columns":["Open","Doing","Done"],"policy":"ask","moves":[
	{"event":"started","stage":"","column":"Doing"},{"event":"opened","stage":"","column":"Doing"},{"event":"merged","stage":"","column":"Done"},
	{"event":"waiting","stage":"qa","column":"Open"},{"event":"ended","stage":"qa","column":"Doing"}]`

// Each step hands the leader what the person chose, all of it, and answers in the names the page reads.
// So it is for a project, and for a folder that is not connected yet, as the account that was chosen.
func TestEachStepOfASetupIsAnswered(t *testing.T) {
	p, s, _ := stepping(t)
	p.Must(p.Engine.KeepTracker(p.Ctx, tracked, "olena"))
	folder := p.folder()
	of := "path=" + url.QueryEscape(folder) + "&account=ada&kind=youtrack"
	t.Run("a project", func(t *testing.T) {
		at := "/projects/" + p.Project.ID + "/settings"
		answersEachStep(t, p, s, p.Project.Path, at, at+"/board/setup", "kind=youtrack", lead.BoardAt{Project: p.Project.ID, Kind: "youtrack"})
	})
	t.Run("a folder", func(t *testing.T) {
		answersEachStep(t, p, s, folder, "/connect?"+of, "/connect/board", of, lead.BoardAt{Folder: folder, Account: "ada", Kind: "youtrack"})
	})
}

func answersEachStep(t *testing.T, p *page, s *steps, folder, at, setup, of string, where lead.BoardAt) {
	p.Must(p.Engine.AskPlace(p.Ctx, folder, nodes.TrackerPlace{Kind: "youtrack", Address: tracked, Name: "Bookshelf", Short: "BOOK", Template: "scrum", By: "1-7", Login: "olena"}))
	draft := external.SectionDraft{Address: tracked, Place: "0-7", Page: "https://it.example.com/3", IDs: map[string]string{"Open": "o1"}, Field: "State", Columns: []string{"Open", "Doing", "Done"}, Policy: external.Ask,
		Moves: external.BoardMoves{Started: "Doing", Opened: "Doing", Merged: "Done", Stages: map[string]external.StageMoves{"qa": {Waiting: "Open", Ended: "Doing"}}}}
	to := func(step string, query ...string) string {
		return setup + step + "?" + strings.Join(append(query, of), "&")
	}
	address := "address=" + strings.NewReplacer(":", "%3A", "/", "%2F").Replace(tracked)
	s.end = lead.PlaceEnd{TrackerPlace: nodes.TrackerPlace{State: nodes.PlaceMade, Kind: "github", Owner: "acme", Repository: "shop", Address: tracked, ID: "P1", Name: "Shop", Page: "https://it.example.com/3"}, Unnamed: true, Why: "BOOK is there"}
	place := `{"address":"` + tracked + `","id":"P1","kind":"github","login":"","name":"Shop","named":"Shop","owner":"acme","page":"https://it.example.com/3","short":"","state":"made"}`
	for name, c := range map[string]struct {
		ask   func(out any)
		asked string
		says  string
	}{
		"start": {func(out any) { p.answer(to(""), out) }, "start",
			`{"accounts":[],"byHand":false,"kept":[{"address":"` + tracked + `","as":"olena","projects":[],"reason":"","saved":"*","state":"saved"}],"level":"pull_request",` +
				`"place":{"address":"` + tracked + `","id":"","kind":"youtrack","login":"olena","name":"Bookshelf","named":"BOOK","owner":"","page":"","short":"BOOK","state":"asked"},"reason":"","service":"","stages":["qa"],` +
				`"trackers":[{"address":"k5","columns":"k21","effect":"k22","example":"k6","fieldless":"k12","issues":"k11","kind":"k1","name":"k3","none":"k19","noun":"k18","program":"k7","rights":"k8","short":"k13","shortForm":"k14","shortSays":"k15","site":"k20","templated":"k9","templates":[{"name":"k17","value":"k16"}],"title":"k2","where":"k10"}]}`},
		"account": {func(out any) { p.answer(to("/account"), out) }, "account", `{"as":"octocat","error":""}`},
		"places": {func(out any) { p.answer(to("/places", "search=book+shelf", address), out) }, "places " + tracked + " book shelf",
			`{"error":"","more":true,"places":[{"id":"0-7","name":"<b>Bookshelf</b>","page":"https://it.example.com/3","short":"BOOK"}]}`},
		"fields": {func(out any) { p.answer(to("/fields", "place=0-7", address), out) }, "fields " + tracked + " 0-7",
			`{"error":"","fields":[{"columns":[{"id":"o1","name":"Backlog","resolved":false},{"id":"","name":"Done","resolved":true}],"id":"f1","name":"Stage","unfit":["{odd}"]}]}`},
		"numbers": {func(out any) { p.answer(to("/numbers", "short=BOOK"), out) }, "numbers BOOK", `{"says":"no card of BOOK would move"}`},
		"create": {func(out any) {
			p.told(at, to("/create"), `{"address":"`+tracked+`","name":"Bookshelf","short":"BOOK","template":"scrum"}`, out)
		}, "create " + tracked + " Bookshelf BOOK scrum", `{"error":"","place":` + place + `,"unnamed":true,"why":"BOOK is there."}`},
		"settle": {func(out any) { p.told(at, to("/settle"), `{"named":"BOOK","word":"absent"}`, out) }, "settle BOOK absent",
			`{"error":"","place":` + place + `,"unnamed":true,"why":"BOOK is there."}`},
		"try": {func(out any) { p.told(at, to("/try"), `{`+drafted+`,"issue":"BOOK-1"}`, out) }, fmt.Sprintf("try BOOK-1 %+v", draft), `{"column":"In Progress","error":""}`},
	} {
		s.asked, s.at = nil, nil
		var got any
		c.ask(&got)
		if name == "start" {
			got.(map[string]any)["kept"].([]any)[0].(map[string]any)["saved"] = "*"
		}
		text, err := plainJSON(got)
		p.Must(err)
		if text != c.says {
			t.Errorf("%s: %s\nwant %s", name, text, c.says)
		}
		if !slices.Equal(s.asked, []string{c.asked}) {
			t.Errorf("%s: %q, want %q", name, s.asked, c.asked)
		}
		if !slices.Equal(s.at, []lead.BoardAt{where}) {
			t.Errorf("%s: for %+v, want %+v", name, s.at, where)
		}
	}

	s.asked, s.at = nil, nil
	var shown struct {
		Preview *struct {
			Old, New, Digest, Level string
			Created                 bool
			Board                   struct {
				Digest string
				Effect string
				Moves  []struct{ Event, Column string }
				HTTP   *struct{ Address, Header string }
				Move   boardCall
			}
		}
		Section, Error string
	}
	p.told(at, to("/preview"), `{`+drafted+`}`, &shown)
	if got := shown.Preview; got == nil || got.Old != "a" || got.New != "b" || got.Digest != "d1" || got.Level != "merge" || !got.Created || got.Board.Digest != s.setup.Digest || got.Board.Effect != "closes by "+s.setup.Digest ||
		got.Board.HTTP == nil || got.Board.HTTP.Address != tracked || len(got.Board.Moves) != 2 || got.Board.Move.Request != "PATCH /api/move/{issue}" || shown.Error != "" {
		t.Errorf("%+v", shown)
	}
	if want := fmt.Sprintf("preview %+v", draft); !slices.Equal(s.asked, []string{want}) || !slices.Equal(s.at, []lead.BoardAt{where}) {
		t.Errorf("%q for %+v, want %q", s.asked, s.at, want)
	}
	s.asked, s.at = nil, nil
	if got := p.Post(at, to("/token"), `{"address":"`+tracked+`","password":"`+trackerToken+`"}`); underField(p, got, "tracker_token") != "" {
		t.Errorf("no token taken: %s", got.Props["errors"])
	}
	if !slices.Equal(s.asked, []string{"token " + tracked}) || !slices.Equal(s.at, []lead.BoardAt{where}) {
		t.Errorf("%q for %+v", s.asked, s.at)
	}
	// The section of a folder goes with its connection, never on its own.
	if where.Folder != "" {
		return
	}
	s.asked, s.at = nil, nil
	if got := p.Post(at, to(""), `{`+drafted+`,"digest":"d1"}`); underField(p, got, "board")+underField(p, got, "changed") != "" {
		t.Errorf("refused: %s", got.Props["errors"])
	}
	if want := fmt.Sprintf("send d1 %+v", draft); !slices.Equal(s.asked, []string{want}) || !slices.Equal(s.at, []lead.BoardAt{where}) {
		t.Errorf("%q for %+v, want %q", s.asked, s.at, want)
	}
}

func plainJSON(v any) (string, error) {
	var out strings.Builder
	to := json.NewEncoder(&out)
	to.SetEscapeHTML(false)
	err := to.Encode(v)
	return strings.TrimSpace(out.String()), err
}

// Where a step is refused the page gets the reason in words, and what a person can still use.
func TestARefusedStepOfASetupSaysWhy(t *testing.T) {
	p, s, at := stepping(t)
	setup := at + "/board/setup"
	s.err = fmt.Errorf("%w: %w", nodes.ErrRefused, &external.UnwrittenError{Section: "board: 1"})
	var start struct {
		Reason string
		ByHand bool
		Stages []string
		Kept   []any
	}
	if p.answer(setup, &start); !start.ByHand || !strings.HasPrefix(start.Reason, "Reel cannot add") || !slices.Equal(start.Stages, []string{"qa"}) || start.Kept == nil {
		t.Errorf("%+v", start)
	}
	var preview struct {
		Preview        any
		Section, Error string
	}
	if p.told(at, setup+"/preview", `{`+drafted+`}`, &preview); preview.Preview != nil || preview.Section != "board: 1" || !strings.HasPrefix(preview.Error, "Reel cannot add") {
		t.Errorf("%+v", preview)
	}
	s.err = fmt.Errorf("%w: there is no way to send it", nodes.ErrRefused)
	if p.answer(setup, &start); start.ByHand || start.Reason != "There is no way to send it." {
		t.Errorf("%+v", start)
	}
	send := func(field string) string {
		return underField(p, p.Post(at, setup, `{`+drafted+`,"digest":"d1"}`), field)
	}
	if said := send("board"); said != "There is no way to send it." {
		t.Errorf("%q", said)
	}
	s.err = fmt.Errorf("%w: .reel/process.yaml", nodes.ErrFileChanged)
	if said := send("changed"); said == "" || send("board") != "" {
		t.Errorf("%q", said)
	}
	// A cookie carries the refusal back, and a browser drops one that a long board has filled.
	p.CookiesFit()
	var names []string
	for i := range 60 {
		names = append(names, fmt.Sprintf(`"Готово до перевірки %d"`, i))
	}
	long := `{"address":"` + tracked + `","columns":[` + strings.Join(names, ",") + `],"moves":[{"event":"merged","column":` + names[59] + `}],"digest":"d1"}`
	if said := underField(p, p.Post(at, setup, long), "changed"); said == "" {
		t.Error("the refusal of a long board is lost")
	}
	for _, path := range []string{"/places", "/fields", "/numbers"} {
		if got := p.Get("/projects/nobody/settings/board/setup" + path); got.Status != 404 {
			t.Errorf("%s of a project nobody knows: %d", path, got.Status)
		}
	}

	p.Serve(p.Deps())
	for _, path := range []string{"", "/account", "/places", "/fields", "/numbers"} {
		var got map[string]any
		p.answer(setup+path, &got)
		if said := fmt.Sprint(got["reason"], got["error"], got["says"]); !strings.Contains(said, "moves no cards") {
			t.Errorf("%s: %s", path, said)
		}
	}
	for path, body := range map[string]string{"/create": "{}", "/settle": "{}", "/try": "{}", "/preview": "{}"} {
		var got struct{ Error string }
		if p.told(at, setup+path, body, &got); !strings.Contains(got.Error, "moves no cards") {
			t.Errorf("%s: %+v", path, got)
		}
	}
	if said := underField(p, p.Post(at, setup+"/token", "{}"), "tracker_token") + send("board"); strings.Count(said, "moves no cards") != 2 {
		t.Errorf("%q", said)
	}
}

// AC-04, AC-11: no step of a setup is taken for a folder that Reel cannot take up or that is a project of the list, and
// nothing is asked or kept for one.
func TestAFolderThatCannotBeTakenUpGetsNoSetup(t *testing.T) {
	p, s, _ := stepping(t)
	free, plain := p.folder(), p.TempDir()
	p.Must(os.MkdirAll(filepath.Join(p.Project.Path, ".git"), 0o700))
	d := p.Deps()
	d.Tokens, d.Boards = &locker{all: map[secrets.Name][]byte{}}, s
	refused := func(what, path, says string) {
		t.Helper()
		to := func(step string) string { return "/connect/board" + step + "?path=" + url.QueryEscape(path) }
		for _, step := range []string{"", "/account", "/places", "/fields", "/numbers"} {
			var got map[string]any
			p.answer(to(step), &got)
			if said := fmt.Sprint(got["reason"], got["error"], got["says"]); !strings.Contains(said, says) {
				t.Errorf("%s: %s: %s", what, step, said)
			}
		}
		for _, step := range []string{"/create", "/settle", "/try", "/preview"} {
			var got struct{ Error string }
			if p.told("/connect", to(step), "{}", &got); !strings.Contains(got.Error, says) {
				t.Errorf("%s: %s: %+v", what, step, got)
			}
		}
		if said := underField(p, p.Post("/connect", to("/token"), `{"address":"`+tracked+`","password":"`+trackerToken+`"}`), "tracker_token"); !strings.Contains(said, says) {
			t.Errorf("%s: the token: %q", what, said)
		}
		if s.asked != nil {
			t.Errorf("%s: asked %q", what, s.asked)
		}
	}
	refused("of the list", p.Project.Path, "settings")
	refused("no repository", plain, "git repository")
	refused("none", "", "whole path")
	p.takes(&d, fmt.Errorf("%w: git is held off it", nodes.ErrRefused))
	p.Serve(d)
	refused("held", free, "held off")
	p.takes(&d, nil)
	p.Engine.MayAdd = func(context.Context, string) error { return nodes.Elsewhere("The other Reel has it.") }
	p.Serve(d)
	refused("of the other Reel", free, "The other Reel has it")
}

// Several accounts of the forge may push to a folder that is not connected yet, so the person chooses one first.
func TestASetupForAFolderAsksForAnAccount(t *testing.T) {
	p, s, at := stepping(t)
	s.err = &runs.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub", Err: errors.New("choose one")}
	var got struct {
		Reason, Service string
		Accounts        []string
	}
	if p.answer("/connect/board?path="+url.QueryEscape(p.folder()), &got); got.Reason != "" || got.Service != "GitHub" || !slices.Equal(got.Accounts, []string{"ada", "bob"}) {
		t.Errorf("%+v", got)
	}
	// A project has an account of its own, which is chosen in its settings.
	if p.answer(at+"/board/setup", &got); got.Reason != "choose one." || len(got.Accounts) != 0 {
		t.Errorf("%+v", got)
	}
}

// The change that brings the section reaches the page as that of the team's settings does, and apart from it.
func TestTheChangeOfTheBoardIsOnThePage(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	if got := string(e.Get(at).Props["boardChange"]); got != "null" {
		t.Errorf("before any: %s", got)
	}
	e.Must(e.Engine.RecordFileChange(e.Ctx, nodes.FileChange{
		ID: "one", Kind: nodes.BoardText, Project: e.Project.ID, Branch: "task/board-1", Base: "abc", BaseBranch: "main", Level: reach.PullRequest,
		Keys: []string{tracked, "Open", "Done"}, Text: "x", Commit: "sha", At: time.Unix(1_800_000_000, 0), State: nodes.ChangeSending,
	}, nodes.Anew{}))
	page := e.Get(at)
	var got struct {
		State, Branch string
		UnderWay      bool
	}
	if page.Prop(t, "boardChange", &got); got.State != "sending" || !got.UnderWay || got.Branch != "task/board-1" {
		t.Errorf("%+v", got)
	}
	if got := string(page.Props["teamChange"]); got != "null" {
		t.Errorf("it is shown as a change of the team's settings: %s", got)
	}
}

// The page offers a setup where this Reel does one, and opens it at a project nobody knows the end of.
func TestTheBoardSaysWhetherOneCanBeSetUp(t *testing.T) {
	p, branch, keys, _ := tracking(t, external.Setup{})
	branch.none = true
	offered := func() string {
		var got struct{ Setup string }
		p.answer("/projects/"+p.Project.ID+"/settings/board", &got)
		return got.Setup
	}
	if got := offered(); got != "free" {
		t.Errorf("%q", got)
	}
	place := nodes.TrackerPlace{Kind: "youtrack", Address: tracked, Name: "Bookshelf", Short: "BOOK", By: "1-7"}
	p.Must(p.Engine.AskPlace(p.Ctx, p.Project.Path, place))
	if got := offered(); got != "asked" {
		t.Errorf("%q", got)
	}
	branch.err = errors.New("no network")
	if got := offered(); got != "asked" {
		t.Errorf("while the branch cannot be read: %q", got)
	}
	branch.err = nil
	p.Must(p.Engine.PlaceMade(p.Ctx, p.Project.Path, place, "0-7", "", journal.Reel))
	if got := offered(); got != "free" {
		t.Errorf("%q", got)
	}
	d := p.Deps()
	d.Tokens, d.Boards = keys, &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch}
	p.Serve(d)
	if got := offered(); got != "" {
		t.Errorf("by a Reel that keeps no tokens: %q", got)
	}
}

// connector is a tracker that is set up, and says whose a token is as asking does.
type connector struct {
	external.Connector
	*asking
	// program holds the token for the one address there is then, and effect is what a move does there.
	program, address, effect string
	// went are the addresses the token went to.
	went []string
}

func (c *connector) Words(forge.Repository) external.TrackerWords {
	return external.TrackerWords{Kind: "youtrack", Name: "YouTrack", Program: c.program, Address: c.address, Effect: c.effect}
}

func (*connector) Numbers(string) external.Numbers { return external.Numbers{} }

func (*connector) Sample(string, string) external.SectionDraft { return external.SectionDraft{} }

func (c *connector) Who(ctx context.Context, at external.TrackerAt) (external.Asker, error) {
	c.went = append(c.went, at.Address)
	as, err := c.asking.Who(ctx, external.Setup{}, at.Token)
	return external.Asker{ID: "1-7", Login: as}, err
}

func (*connector) Section(external.SectionDraft) (external.DeclaredBoard, error) {
	return external.DeclaredBoard{}, nil
}

func (*boardBranch) BoardFile(context.Context, string, string) (external.BoardFile, error) {
	return external.BoardFile{}, nil
}

// offline sends nothing: the project's remote cannot be read.
type offline struct{ lead.Publisher }

func (offline) HasOrigin(context.Context, string) (bool, error) {
	return false, errors.New("no remote can be read")
}

// AC-04: the token typed in a setup goes to the typed address alone, and whatever becomes of it, it is in no answer,
// prop, cookie, log or event. The address may be the token too, typed into the wrong field.
func TestTheTokenOfASetupComesBackNowhere(t *testing.T) {
	t.Run("a project", func(t *testing.T) { tokenOfASetup(t, false) })
	t.Run("a folder", func(t *testing.T) { tokenOfASetup(t, true) })
}

func tokenOfASetup(t *testing.T, ofFolder bool) {
	p, branch := thisMac(t), &boardBranch{none: true}
	keys, service := &locker{all: map[secrets.Name][]byte{}}, &connector{asking: &asking{}}
	d := p.Deps()
	d.Tokens = keys
	leader := &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch, Publisher: offline{}, Tracker: service.asking, BoardSetup: []external.Connector{service}, Keys: keys, Keeper: keys}
	d.Boards, d.Messages = leader, leader
	taken := p.takes(&d, nil)
	p.Serve(d)
	p.CookiesFit()
	at := "/projects/" + p.Project.ID + "/settings"
	start, token := at+"/board/setup?kind=youtrack", at+"/board/setup/token?kind=youtrack"
	if ofFolder {
		of := "?kind=youtrack&path=" + url.QueryEscape(p.folder())
		at, start, token = "/connect"+of, "/connect/board"+of, "/connect/board/token"+of
		leader.Publisher, leader.Connector, leader.Folder, leader.Outbox = taken, taken, taken, taken
	}
	for what, c := range map[string]struct {
		address, value string
		kept           error
		unknown, found bool
		fails          string
		says           string
		// asks says that the token goes to the tracker.
		asks bool
	}{
		"in both fields":         {address: trackerToken, value: trackerToken, says: "write the address as"},
		"in the address":         {address: "https://" + trackerToken, value: trackerToken, says: "write the address as"},
		"another form":           {value: trackerToken + " and more", says: "form of a token"},
		"unknown to the tracker": {value: trackerToken, unknown: true, asks: true, says: "does not take the token (HTTP 401)."},
		"no connection":          {value: trackerToken, fails: "there is no connection to " + tracked, asks: true, says: "There is no connection to " + tracked + "."},
		"a board is there":       {value: trackerToken, found: true, says: "describes a board already"},
		"the Keychain failed":    {value: trackerToken, kept: errors.New("security did not answer: " + trackerToken), asks: true, says: "Keychain did not take"},
		"saved":                  {value: " " + trackerToken + " ", asks: true},
		"a long one":             {value: strings.Repeat(trackerToken, 200), says: "form of a token"},
	} {
		keys.all, keys.kept, service.unknown, service.fails, service.went = map[secrets.Name][]byte{}, c.kept, c.unknown, c.fails, nil
		if branch.none = !c.found; c.found {
			branch.setup = overHTTP(t, false)
		}
		if c.address == "" {
			c.address = tracked
		}
		got := p.Post(at, token, `{"address":"`+c.address+`","password":"`+c.value+`"}`)
		if said := underField(p, got, "tracker_token"); c.says == "" && said != "" || !strings.Contains(said, c.says) {
			t.Errorf("%s: %q", what, said)
		}
		if want := map[bool][]string{true: {tracked}}[c.asks]; !slices.Equal(service.went, want) {
			t.Errorf("%s: the token went to %q", what, service.went)
		}
		if saved := string(keys.all[secrets.Tracker(tracked)]) == trackerToken; saved != (c.says == "") || len(keys.all) > 1 {
			t.Errorf("%s: kept %d, saved %v", what, len(keys.all), saved)
		}
		after, mac := p.Get(at), p.Get(p.at)
		props, err := json.Marshal([]any{got.Props, after.Props, mac.Props})
		p.Must(err)
		var begun any
		texts := map[string]string{"the page": got.HTML + after.HTML + mac.HTML, "a prop": string(props), "the log": p.written.String(), "an answer": p.answer(start, &begun)}
		p.Must(p.Store.Read(p.Ctx, func(tx nodes.Tx) error {
			events, err := tx.Events(0, 1000)
			texts["an event"] = fmt.Sprintf("%+v", events)
			return err
		}))
		for where, text := range texts {
			if strings.Contains(text, strings.Repeat("aB3", 7)) {
				t.Errorf("%s: %s has the token", what, where)
			}
		}
	}
}

// AC-05: a token that a program holds goes to the tracker alone. Whose it is and what it lacks is said, on the page of the
// setup and beside an allowed board, and nobody can type one in its place.
func TestTheTokenOfAProgramComesBackNowhere(t *testing.T) {
	for _, setup := range []external.Setup{lentOver(t), listedOver(t)} {
		t.Run(setup.HTTP.Auth.From, func(t *testing.T) { tokenOfAProgram(t, setup) })
	}
}

func tokenOfAProgram(t *testing.T, setup external.Setup) {
	program := setup.HTTP.Auth.From
	p, branch, keys, _ := tracking(t, setup)
	service := &connector{asking: &asking{lends: trackerToken}, program: program, address: tracked}
	d := p.Deps()
	d.Tokens = keys
	leader := &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch, Publisher: offline{}, Tracker: service.asking, BoardSetup: []external.Connector{service}, Keys: keys, Keeper: keys}
	d.Boards, d.Messages = leader, leader
	p.Serve(d)
	at := "/projects/" + p.Project.ID + "/settings"
	p.Must(p.Engine.AllowBoard(p.Ctx, p.Project.ID, setup))
	var texts []string
	for _, step := range []string{"/board/setup/account?kind=youtrack", "/board/token"} {
		for _, fails := range []string{"", program + " holds no right to projects for olena"} {
			service.fails = fails
			var got struct{ As, Error string }
			texts = append(texts, p.answer(at+step, &got))
			if fails == "" && (got.As != "olena" || got.Error != "") || fails != "" && (got.As != "" || got.Error != fails+".") {
				t.Errorf("%s: %+v", step, got)
			}
		}
	}
	service.fails = ""
	texts = append(texts, p.Get(at).HTML, p.answer(at+"/board", new(any)), p.written.String())
	for _, text := range texts {
		if strings.Contains(text, strings.Repeat("aB3", 7)) {
			t.Errorf("the token is in %s", text)
		}
	}
	before := service.asked
	for path, body := range map[string]string{
		"/board/setup/token?kind=youtrack": `{"address":"` + tracked + `","password":"` + trackerToken + `"}`,
		"/board/token":                     `{"digest":"` + setup.Digest + `","password":"` + trackerToken + `"}`,
	} {
		if said := underField(p, p.Post(at, at+path, body), "tracker_token"); !strings.Contains(said, program+" holds the token") || service.asked != before || len(keys.all) != 0 {
			t.Errorf("%s: %q, %d questions, %d kept", path, said, service.asked-before, len(keys.all))
		}
	}
}

// The page's names belong to the types the handler sends.
func TestTheDomainNamesNothingOfASetupForThePage(t *testing.T) {
	for _, record := range []any{lead.BoardStart{}, lead.BoardPreview{}, lead.PlaceEnd{}, external.TrackerPlace{}, external.TrackerWords{}, external.StateField{}, external.StateColumn{}, nodes.TrackerPlace{}} {
		kind := reflect.TypeOf(record)
		for i := range kind.NumField() {
			if name, tagged := kind.Field(i).Tag.Lookup("json"); tagged {
				t.Errorf("%s.%s is named %q for the page", kind, kind.Field(i).Name, name)
			}
		}
	}
}
