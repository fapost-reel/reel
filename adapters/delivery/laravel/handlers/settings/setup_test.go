package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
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
	err   error
	end   lead.PlaceEnd
	setup external.Setup
}

func (s *steps) ask(format string, with ...any) error {
	s.asked = append(s.asked, fmt.Sprintf(format, with...))
	return s.err
}

func (s *steps) KeepsTrackers() error { return nil }

func (s *steps) StartBoard(_ context.Context, project string) (lead.BoardStart, error) {
	return lead.BoardStart{Stages: []string{"qa"}, Level: reach.PullRequest}, s.ask("start")
}

func (s *steps) BoardPlaces(_ context.Context, address, search string) ([]external.TrackerPlace, bool, error) {
	return []external.TrackerPlace{{ID: "0-7", Name: "<b>Bookshelf</b>", Short: "BOOK", By: "1-7"}}, true, s.ask("places %s %s", address, search)
}

func (s *steps) BoardFields(_ context.Context, address, place string) ([]external.StateField, error) {
	return []external.StateField{{Name: "Stage", Columns: []external.StateColumn{{Name: "Backlog"}, {Name: "Done", Resolved: true}}, Unfit: []string{"{odd}"}}},
		s.ask("fields %s %s", address, place)
}

func (s *steps) NumbersFit(_ context.Context, _, short string) (string, error) {
	return "no card of " + short + " would move", s.ask("numbers %s", short)
}

func (s *steps) CreatePlace(_ context.Context, _, address string, d external.PlaceDraft) (lead.PlaceEnd, error) {
	return s.end, s.ask("create %s %s %s %s", address, d.Name, d.Short, d.Template)
}

func (s *steps) SettlePlace(_ context.Context, _, short string, word lead.PlaceWord) (lead.PlaceEnd, error) {
	return s.end, s.ask("settle %s %s", short, word)
}

func (s *steps) TryBoard(_ context.Context, d external.SectionDraft, issue string) (string, error) {
	return "In Progress", s.ask("try %s %+v", issue, d)
}

func (s *steps) PreviewBoard(_ context.Context, _ string, d external.SectionDraft) (lead.BoardPreview, error) {
	return lead.BoardPreview{Old: "a", New: "b", Created: true, Digest: "d1", Setup: s.setup, Level: reach.Merge}, s.ask("preview %+v", d)
}

func (s *steps) SendBoard(_ context.Context, _ string, d external.SectionDraft, digest string) (nodes.FileChange, error) {
	return nodes.FileChange{}, s.ask("send %s %+v", digest, d)
}

func stepping(t *testing.T) (p *page, s *steps, at string) {
	p, s = thisMac(t), &steps{setup: overHTTP(t, false)}
	d := p.Deps()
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

const drafted = `"address":"` + tracked + `","field":"State","columns":["Open","Doing","Done"],"policy":"ask","moves":[
	{"event":"started","stage":"","column":"Doing"},{"event":"opened","stage":"","column":"Doing"},{"event":"merged","stage":"","column":"Done"},
	{"event":"waiting","stage":"qa","column":"Open"},{"event":"ended","stage":"qa","column":"Doing"}]`

// Each step hands the leader what the person chose, all of it, and answers in the names the page reads.
func TestEachStepOfASetupIsAnswered(t *testing.T) {
	p, s, at := stepping(t)
	p.Must(p.Engine.KeepTracker(p.Ctx, tracked, "olena"))
	p.Must(p.Engine.AskPlace(p.Ctx, p.Project.ID, nodes.TrackerPlace{Address: tracked, Name: "Bookshelf", Short: "BOOK", Template: "scrum", By: "1-7", Login: "olena"}))
	draft := external.SectionDraft{Address: tracked, Field: "State", Columns: []string{"Open", "Doing", "Done"}, Policy: external.Ask,
		Moves: external.BoardMoves{Started: "Doing", Opened: "Doing", Merged: "Done", Stages: map[string]external.StageMoves{"qa": {Waiting: "Open", Ended: "Doing"}}}}
	setup := at + "/board/setup"
	address := "address=" + strings.NewReplacer(":", "%3A", "/", "%2F").Replace(tracked)
	s.end = lead.PlaceEnd{TrackerPlace: nodes.TrackerPlace{State: nodes.PlaceAsked, Address: tracked, Name: "Bookshelf", Short: "BOOK"}, Unnamed: true, Why: "BOOK is there"}
	place := `{"address":"` + tracked + `","id":"","login":"","name":"Bookshelf","short":"BOOK","state":"asked"}`
	for name, c := range map[string]struct {
		ask   func(out any)
		asked string
		says  string
	}{
		"start": {func(out any) { p.answer(setup, out) }, "start",
			`{"byHand":false,"kept":[{"address":"` + tracked + `","as":"olena","projects":[],"reason":"","saved":"*","state":"saved"}],"level":"pull_request",` +
				`"place":{"address":"` + tracked + `","id":"","login":"olena","name":"Bookshelf","short":"BOOK","state":"asked"},"reason":"","stages":["qa"]}`},
		"places": {func(out any) { p.answer(setup+"/places?search=book+shelf&"+address, out) }, "places " + tracked + " book shelf",
			`{"error":"","more":true,"places":[{"id":"0-7","name":"<b>Bookshelf</b>","short":"BOOK"}]}`},
		"fields": {func(out any) { p.answer(setup+"/fields?place=0-7&"+address, out) }, "fields " + tracked + " 0-7",
			`{"error":"","fields":[{"columns":[{"name":"Backlog","resolved":false},{"name":"Done","resolved":true}],"name":"Stage","unfit":["{odd}"]}]}`},
		"numbers": {func(out any) { p.answer(setup+"/numbers?short=BOOK", out) }, "numbers BOOK", `{"says":"no card of BOOK would move"}`},
		"create": {func(out any) {
			p.told(at, setup+"/create", `{"address":"`+tracked+`","name":"Bookshelf","short":"BOOK","template":"scrum"}`, out)
		}, "create " + tracked + " Bookshelf BOOK scrum", `{"error":"","place":` + place + `,"unnamed":true,"why":"BOOK is there."}`},
		"settle": {func(out any) { p.told(at, setup+"/settle", `{"short":"BOOK","word":"absent"}`, out) }, "settle BOOK absent",
			`{"error":"","place":` + place + `,"unnamed":true,"why":"BOOK is there."}`},
		"try": {func(out any) { p.told(at, setup+"/try", `{`+drafted+`,"issue":"BOOK-1"}`, out) }, fmt.Sprintf("try BOOK-1 %+v", draft), `{"column":"In Progress","error":""}`},
	} {
		s.asked = nil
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
	}

	s.asked = nil
	var shown struct {
		Preview *struct {
			Old, New, Digest, Level string
			Created                 bool
			Board                   struct {
				Digest string
				Moves  []struct{ Event, Column string }
				HTTP   *struct{ Address, Header string }
				Move   boardCall
			}
		}
		Section, Error string
	}
	p.told(at, setup+"/preview", `{`+drafted+`}`, &shown)
	if got := shown.Preview; got == nil || got.Old != "a" || got.New != "b" || got.Digest != "d1" || got.Level != "merge" || !got.Created || got.Board.Digest != s.setup.Digest ||
		got.Board.HTTP == nil || got.Board.HTTP.Address != tracked || len(got.Board.Moves) != 2 || got.Board.Move.Request != "PATCH /api/move/{issue}" || shown.Error != "" {
		t.Errorf("%+v", shown)
	}
	if want := fmt.Sprintf("preview %+v", draft); !slices.Equal(s.asked, []string{want}) {
		t.Errorf("%q, want %q", s.asked, want)
	}
	s.asked = nil
	if got := p.Post(at, setup, `{`+drafted+`,"digest":"d1"}`); underField(p, got, "board")+underField(p, got, "changed") != "" {
		t.Errorf("refused: %s", got.Props["errors"])
	}
	if want := fmt.Sprintf("send d1 %+v", draft); !slices.Equal(s.asked, []string{want}) {
		t.Errorf("%q, want %q", s.asked, want)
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
	for _, path := range []string{"", "/places", "/fields", "/numbers"} {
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
	place := nodes.TrackerPlace{Address: tracked, Name: "Bookshelf", Short: "BOOK", By: "1-7"}
	p.Must(p.Engine.AskPlace(p.Ctx, p.Project.ID, place))
	if got := offered(); got != "asked" {
		t.Errorf("%q", got)
	}
	branch.err = errors.New("no network")
	if got := offered(); got != "asked" {
		t.Errorf("while the branch cannot be read: %q", got)
	}
	branch.err = nil
	p.Must(p.Engine.PlaceMade(p.Ctx, p.Project.ID, place, "0-7", journal.Reel))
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
	// went are the addresses the token went to.
	went []string
}

func (c *connector) Who(ctx context.Context, address string, token []byte) (external.Asker, error) {
	c.went = append(c.went, address)
	as, err := c.asking.Who(ctx, external.Setup{}, token)
	return external.Asker{ID: "1-7", Login: as}, err
}

// offline sends nothing: the project's remote cannot be read.
type offline struct{ lead.Publisher }

func (offline) HasOrigin(context.Context, string) (bool, error) {
	return false, errors.New("no remote can be read")
}

// AC-04: the token typed in a setup goes to the typed address alone, and whatever becomes of it, it is in no answer,
// prop, cookie, log or event. The address may be the token too, typed into the wrong field.
func TestTheTokenOfASetupComesBackNowhere(t *testing.T) {
	p, branch := thisMac(t), &boardBranch{none: true}
	keys, service := &locker{all: map[secrets.Name][]byte{}}, &connector{asking: &asking{}}
	d := p.Deps()
	d.Tokens = keys
	leader := &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch, Publisher: offline{}, Tracker: service.asking, BoardSetup: service, Keys: keys, Keeper: keys}
	d.Boards, d.Messages = leader, leader
	p.Serve(d)
	p.CookiesFit()
	at := "/projects/" + p.Project.ID + "/settings"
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
		got := p.Post(at, at+"/board/setup/token", `{"address":"`+c.address+`","password":"`+c.value+`"}`)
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
		var start any
		texts := map[string]string{"the page": got.HTML + after.HTML + mac.HTML, "a prop": string(props), "the log": p.written.String(), "an answer": p.answer(at+"/board/setup", &start)}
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

// The page's names belong to the types the handler sends.
func TestTheDomainNamesNothingOfASetupForThePage(t *testing.T) {
	for _, record := range []any{lead.BoardStart{}, lead.BoardPreview{}, lead.PlaceEnd{}, external.TrackerPlace{}, external.StateField{}, external.StateColumn{}, nodes.TrackerPlace{}} {
		kind := reflect.TypeOf(record)
		for i := range kind.NumField() {
			if name, tagged := kind.Field(i).Tag.Lookup("json"); tagged {
				t.Errorf("%s.%s is named %q for the page", kind, kind.Field(i).Name, name)
			}
		}
	}
}
