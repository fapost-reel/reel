package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

// boardBranch is a default branch that describes a board, or does not.
type boardBranch struct {
	lead.BoardSource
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
		Read, Move              boardCall
		HTTP                    *struct {
			Address, Header string
			Who             boardCall
			Token           struct {
				State, As, Reason string
				Others            []string
			}
		}
	}
}

type boardCall struct{ Tool, Request, Arguments, Column string }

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

const tracked = "https://it.example.com/you-track"

// trackerToken is made up and put together, so that no scanner takes this file for holding one.
var trackerToken = "perm" + ":" + strings.Repeat("aB3", 7)

// asking is a tracker that knows every token until it is told not to, and counts what it is asked.
type asking struct {
	external.Tracker
	unknown bool
	// fails is what a question ends with, "" for an answer.
	fails string
	asked int
	// lends is the token every program gives.
	lends string
}

func (a *asking) Lend(context.Context, string, string, string) ([]byte, error) {
	return []byte(a.lends), nil
}

func (*asking) Takes(external.Setup) error { return nil }

func (a *asking) Who(context.Context, external.Setup, []byte) (string, error) {
	if a.asked++; a.unknown {
		return "", errors.New(tracked + " does not take the token (HTTP 401)")
	}
	if a.fails != "" {
		return "", errors.New(a.fails)
	}
	return "olena", nil
}

// overHTTP is a board whose every value is unlike the others.
func overHTTP(t *testing.T, ids bool) external.Setup {
	t.Helper()
	d := external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: tracked, Auth: external.BoardAuth{Header: "X-Tracker-Key", Prefix: "Permanent "},
			Who: external.Whose{Call: external.Call{Post: "/api/me?fields=w1", Body: map[string]any{"w2": "w3"}}, Name: "w4.w5"}},
		Columns: []string{"Open", "In Progress", "Done"}, Policy: external.Forward,
		Moves: external.BoardMoves{Started: "In Progress", Merged: "Done"},
	}
	d.Read = external.Reading{Call: external.Call{Get: "/api/read/{issue}?fields=r1"}, Column: "r2[r3=r4].r5"}
	d.Move = external.Call{Patch: "/api/move/{issue}", Body: map[string]any{"m1": []any{map[string]any{"$type": "m2<&>", "m3": 41, "m4": true}}, "m5": "{column}"}}
	if ids {
		d.IDs = map[string]string{"Open": "id-1", "In Progress": "id-2", "Done": "id-3"}
		d.Move.Body["m6"] = "{column_id}"
	}
	return built(t, d)
}

func built(t *testing.T, d external.DeclaredBoard) external.Setup {
	t.Helper()
	s, err := external.BuildBoard(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// lentOver is a board whose token a program holds and whose cards have ids of their own.
func lentOver(t *testing.T) external.Setup {
	d := overHTTP(t, true).DeclaredBoard
	d.HTTP.Page, d.HTTP.Auth.From = "https://it.example.com/boards/3", "gh"
	d.Read.Item, d.Read.None = "r6[r7=r8].r9", "Open"
	d.Move.Body["m7"] = "{item}"
	return built(t, d)
}

// closes is what a move does in the tracker of glab, as its module says it.
const closes = "A card led to Done closes its issue."

// listedOver is a board whose columns are known by ids that a reading gives, and whose token glab holds.
func listedOver(t *testing.T) external.Setup {
	d := overHTTP(t, true).DeclaredBoard
	d.HTTP.Auth.From = "glab"
	d.Read.ColumnID = "r2[r3=r4].r10"
	d.Move.Body["m8"] = "{from_id}"
	return built(t, d)
}

// values are all the texts, numbers and yes or no in a value, and the names in those of its maps that are the
// project's own.
func values(v any) (out []string) {
	switch v := v.(type) {
	case map[string]any:
		for name, inner := range v {
			out = append(append(out, name), values(inner)...)
		}
	case []any:
		for _, inner := range v {
			out = append(out, values(inner)...)
		}
	case nil:
	default:
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// tracking is the settings page of a project whose default branch describes a board over HTTP.
func tracking(t *testing.T, setup external.Setup) (p *page, branch *boardBranch, keys *locker, service *asking) {
	p, branch = thisMac(t), &boardBranch{setup: setup}
	keys, service = &locker{all: map[secrets.Name][]byte{}}, &asking{}
	d := p.Deps()
	d.Tokens = keys
	leader := &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch, Tracker: service, Keys: keys, Keeper: keys,
		BoardSetup: []external.Connector{&connector{asking: service, program: "gh"}, &connector{asking: service, program: "glab", effect: closes}}}
	d.Boards, d.Messages = leader, leader
	p.Serve(d)
	p.CookiesFit()
	return p, branch, keys, service
}

func (p *page) answer(path string, out any) (text string) {
	p.Helper()
	response, err := p.Client().Get(p.URL() + path)
	p.Must(err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	p.Must(err)
	p.Must(json.Unmarshal(body, out))
	return string(body)
}

// AC-09: every value the digest covers is in what the person is shown, whatever the project wrote, and so is what a move
// does besides moving the card.
func TestABoardOverHTTPIsShownWhole(t *testing.T) {
	for _, setup := range []external.Setup{overHTTP(t, false), overHTTP(t, true), lentOver(t), listedOver(t)} {
		p, _, _, _ := tracking(t, setup)
		var shown any
		p.answer("/projects/"+p.Project.ID+"/settings/board", &shown)
		seen := strings.Join(values(shown), "\n")
		plain := func(v any) (out any) {
			text, err := json.Marshal(v)
			p.Must(err)
			p.Must(json.Unmarshal(text, &out))
			return out
		}
		if said := strings.Contains(seen, closes); said != (setup.HTTP.Auth.From == "glab") {
			t.Errorf("the token of %q: what a move does is said: %v", setup.HTTP.Auth.From, said)
		}
		// The keys of the section itself are said in Reel's words.
		var want []string
		for _, v := range []any{setup.HTTP.Address, setup.HTTP.Auth.Header, strings.TrimSpace(setup.HTTP.Auth.Prefix), setup.HTTP.Who.Name, "POST " + setup.HTTP.Who.Post, setup.HTTP.Who.Body,
			setup.HTTP.Page, setup.HTTP.Auth.From, setup.Read.Item, setup.Read.None, setup.Read.ColumnID,
			"GET " + setup.Read.Get, setup.Read.Column, "PATCH " + setup.Move.Patch, setup.Move.Body, setup.Columns, setup.IDs, setup.Policy, setup.Moves.Started, setup.Moves.Merged} {
			want = append(want, values(plain(v))...)
		}
		// Nothing in the description is left out of the list above.
		of := strings.Join(want, "\n")
		for _, v := range leaves(plain(setup.DeclaredBoard)) {
			if !strings.Contains(of, strings.TrimSpace(v)) {
				t.Errorf("this test does not look for %q", v)
			}
		}
		for _, v := range want {
			if !strings.Contains(seen, v) {
				t.Errorf("%q is not shown", v)
			}
		}
	}
}

// leaves are the values without the names.
func leaves(v any) (out []string) {
	switch v := v.(type) {
	case map[string]any:
		for _, inner := range v {
			out = append(out, leaves(inner)...)
		}
	case []any:
		for _, inner := range v {
			out = append(out, leaves(inner)...)
		}
	case nil:
	default:
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// Before the yes the page says that a token is there and whose, and the tracker is asked nothing. After it the page
// asks once more, and names the other projects the token serves.
func TestTheYesSaysThatATokenIsThereAlready(t *testing.T) {
	setup := overHTTP(t, false)
	p, _, keys, service := tracking(t, setup)
	at := "/projects/" + p.Project.ID + "/settings"
	other := p.AddProject("other")
	p.Must(p.Engine.AllowBoard(p.Ctx, other.ID, setup))
	p.Must(p.Engine.KeepTracker(p.Ctx, tracked, "taras"))
	var got boardAnswer
	p.answer(at+"/board", &got)
	if token := got.Board.HTTP.Token; token.State != "missing" || token.As != "" {
		t.Errorf("without a token: %+v", token)
	}
	keys.all[secrets.Tracker(tracked)] = []byte(trackerToken)
	p.answer(at+"/board", &got)
	if token := got.Board.HTTP.Token; got.Board.Allowed || token.State != "saved" || token.As != "taras" || !slices.Equal(token.Others, []string{"other"}) {
		t.Errorf("%+v", token)
	}
	var said struct{ As, Error string }
	p.answer(at+"/board/token", &said)
	if service.asked != 0 || said.As != "" || said.Error == "" {
		t.Errorf("before the yes: %d questions, %+v", service.asked, said)
	}
	p.Post(at, at+"/board/allow", `{"digest":"`+setup.Digest+`"}`)
	said.Error = ""
	if p.answer(at+"/board/token", &said); service.asked != 1 || said.As != "olena" || said.Error != "" {
		t.Errorf("after it: %d questions, %+v", service.asked, said)
	}
	service.unknown = true
	if p.answer(at+"/board/token", &said); !strings.Contains(said.Error, "does not take the token") {
		t.Errorf("%+v", said)
	}
}

// AC-05: whatever becomes of a token that is pasted, it is in no answer, prop, cookie, log or event.
func TestTheTokenOfATrackerComesBackNowhere(t *testing.T) {
	setup := overHTTP(t, false)
	p, _, keys, service := tracking(t, setup)
	at := "/projects/" + p.Project.ID + "/settings"
	p.Must(p.Engine.AllowBoard(p.Ctx, p.Project.ID, setup))
	kept := func() (list []struct {
		Address, As, State string
		Projects           []string
	}) {
		p.Get(p.at).Prop(t, "trackers", &list)
		return list
	}
	for what, c := range map[string]struct {
		value, digest string
		kept          error
		unknown       bool
		fails         string
		says          string
	}{
		// A sentence on the page begins with a capital.
		"no connection":          {value: trackerToken, fails: "there is no connection to " + tracked, says: "There is no connection to " + tracked + "."},
		"another reason":         {value: trackerToken, fails: "this one is not known", says: "This one is not known."},
		"another form":           {value: trackerToken + " and more", says: "form of a token"},
		"unknown to the tracker": {value: trackerToken, unknown: true, says: "does not take the token (HTTP 401)."},
		"an old page":            {value: trackerToken, digest: "0", says: "has changed"},
		"the Keychain failed":    {value: trackerToken, kept: errors.New("security did not answer: " + trackerToken), says: "Keychain did not take"},
		"saved":                  {value: " " + trackerToken + " "},
		// The session is an encrypted cookie. Were the field flashed into it, this one would not fit.
		"a long one": {value: strings.Repeat(trackerToken, 200), says: "form of a token"},
	} {
		keys.all, keys.kept, service.unknown, service.fails = map[secrets.Name][]byte{}, c.kept, c.unknown, c.fails
		digest := setup.Digest
		if c.digest != "" {
			digest = c.digest
		}
		got := p.Post(at, at+"/board/token", `{"digest":"`+digest+`","password":"`+c.value+`"}`)
		if said := underField(p, got, "tracker_token"); c.says == "" && said != "" || !strings.Contains(said, c.says) {
			t.Errorf("%s: %q", what, said)
		}
		after, mac := p.Get(at), p.Get(p.at)
		props, err := json.Marshal([]any{got.Props, after.Props, mac.Props})
		p.Must(err)
		var answers [2]any
		texts := map[string]string{"the page": got.HTML + after.HTML + mac.HTML, "a prop": string(props), "the log": p.written.String(),
			"an answer": p.answer(at+"/board", &answers[0]) + p.answer(at+"/board/token", &answers[1])}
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
		// AC-06: This Mac lists the address while a token is there, and only then.
		list := kept()
		if saved := len(list) == 1 && list[0].Address == tracked && list[0].As == "olena" && list[0].State == "saved" && slices.Equal(list[0].Projects, []string{"app"}); saved != (c.says == "") ||
			saved != (string(keys.all[secrets.Tracker(tracked)]) == trackerToken) || !saved && len(list) != 0 {
			t.Errorf("%s: %+v", what, list)
		}
	}
	keys.all, keys.kept = map[secrets.Name][]byte{secrets.Tracker(tracked): []byte(trackerToken)}, errors.New("locked: "+trackerToken)
	remove := func() string {
		return underField(p, p.post("/machine/trackers/remove", `{"address":"`+tracked+`"}`), "tracker_token")
	}
	if said := remove(); !strings.Contains(said, "still be in the Keychain") || strings.Contains(said, "aB3") || len(kept()) != 1 {
		t.Errorf("not removed: %q", said)
	}
	keys.kept = nil
	if said := remove(); said != "" || len(kept()) != 0 {
		t.Errorf("removed: %q, %+v", said, kept())
	}
}

// Next moves no cards over HTTP: it says where the tokens are, and lists none.
func TestAReelWithoutTheTokensOfTrackersSaysSo(t *testing.T) {
	for _, setup := range []external.Setup{overHTTP(t, false), lentOver(t)} {
		p, branch, keys, _ := tracking(t, setup)
		d := p.Deps()
		d.Tokens, d.Boards = keys, &lead.Leader{Engine: p.Engine, Bases: branch, BoardSource: branch}
		p.Serve(d)
		at := "/projects/" + p.Project.ID + "/settings"
		var got boardAnswer
		p.answer(at+"/board", &got)
		if token := got.Board.HTTP.Token; token.State != "unknown" || !strings.Contains(token.Reason, "stable") {
			t.Errorf("%+v", token)
		}
		if said := refusal(p.Env, p.Post(at, at+"/board/allow", `{"digest":"`+setup.Digest+`"}`), "action"); !strings.Contains(said, "stable") {
			t.Errorf("%q", said)
		}
	}
}
