package youtrack

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/adapters/board/youtrack/youtracktest"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	address = "https://example.com/youtrack"
	olena   = "perm:b2xlbmE=.cmVlbA==.aB3xyz0123456789"
	taras   = "perm:dGFyYXM=.cmVlbA==.aB3xyz9876543210"
)

var (
	ctx = context.Background()
	// tracked is the YouTrack of the running test.
	tracked atomic.Pointer[youtracktest.Service]
)

// TestMain leads example.com to a server of the tests, over TLS as it really is, and no request anywhere else.
func TestMain(m *testing.M) {
	front := httptest.NewUnstartedServer(http.StripPrefix("/youtrack", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { tracked.Load().ServeHTTP(w, r) })))
	front.StartTLS()
	real := http.DefaultTransport.(*http.Transport)
	real.TLSClientConfig, real.Proxy = front.Client().Transport.(*http.Transport).TLSClientConfig, nil
	real.DialContext = func(ctx context.Context, network, to string) (net.Conn, error) {
		if to != "example.com:443" {
			return nil, errors.New("a test reaches no other host than its own: " + to)
		}
		return new(net.Dialer).DialContext(ctx, network, front.Listener.Addr().String())
	}
	code := m.Run()
	front.CloseClientConnections()
	os.Exit(code)
}

// serving is a YouTrack where Olena may do all and Taras may only look.
func serving(t *testing.T, projects ...*youtracktest.Project) *youtracktest.Service {
	t.Helper()
	s := &youtracktest.Service{Projects: projects, Users: map[string]youtracktest.User{
		olena: {ID: "1-7", Login: "olena", Creates: true, Administers: true}, taras: {ID: "1-8", Login: "taras"}}}
	tracked.Store(s)
	return s
}

// by is the tracker as the owner of the token asks it.
func by(token string) external.TrackerAt {
	return external.TrackerAt{Address: address, Token: []byte(token)}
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

func TestAGuestIsNoOwnerOfTheToken(t *testing.T) {
	s := serving(t)
	if who, err := asks().Who(ctx, by(olena)); err != nil || who != (external.Asker{ID: "1-7", Login: "olena"}) {
		t.Errorf("%+v %v", who, err)
	}
	unknown := []byte("perm:bm9ib2R5.aB3xyz0123456789")
	if _, err := asks().Who(ctx, by(string(unknown))); trackerError(t, err).Status != 401 || !strings.Contains(err.Error(), "does not take the token") {
		t.Errorf("a token nobody has: %v", err)
	}
	s.Guests = true
	if who, err := asks().Who(ctx, by(string(unknown))); err == nil || who != (external.Asker{}) || !strings.Contains(err.Error(), "as a guest") {
		t.Errorf("answered as a guest: %+v %v", who, err)
	}
	// The scopes of a token are the person's to give, so what it may not do is not found here.
	if got := s.Got("GET /api/users/me?fields=id,login,guest"); len(got) != 3 {
		t.Errorf("%+v", s.Got(""))
	}
}

func TestThePlacesAreFiftyAtATimeAndNoneIsArchived(t *testing.T) {
	var all []*youtracktest.Project
	for i := range 60 {
		all = append(all, youtracktest.Made(fmt.Sprintf("0-%d", i), fmt.Sprintf("Shelf %02d", i), fmt.Sprintf("SH%d", i), "scrum"))
	}
	all[1].Archived = true
	s := serving(t, all...)
	places, more, err := asks().Places(ctx, by(taras), "")
	if err != nil || !more || len(places) != 49 || places[0] != (external.TrackerPlace{ID: "0-0", Name: "Shelf 00", Short: "SH0"}) ||
		slices.ContainsFunc(places, func(p external.TrackerPlace) bool { return p.Short == "SH1" }) {
		t.Errorf("%d %v %v %+v", len(places), more, err, places[:min(2, len(places))])
	}
	// What a person types is a search and nothing else.
	places, more, err = asks().Places(ctx, by(taras), "shelf 07")
	if err != nil || more || len(places) != 1 || places[0].Short != "SH7" {
		t.Errorf("%+v %v %v", places, more, err)
	}
	if places, _, err = asks().Places(ctx, by(taras), "x&$top=1000#/../"); err != nil || len(places) != 0 {
		t.Errorf("%+v %v", places, err)
	}
	if got := s.Got("GET /api/admin/projects?fields=id,name,shortName,archived&$top=51"); len(got) != 3 || strings.Count(got[2].URI, "$top") != 1 {
		t.Errorf("%+v", s.Got(""))
	}
}

// AC-07: the field is known by its type: the kanban template calls it Stage.
func TestTheColumnsAreThoseOfTheStateFieldWhateverItsName(t *testing.T) {
	names := func(f external.StateField) (out []string) {
		for _, c := range f.Columns {
			out = append(out, c.Name)
		}
		return out
	}
	for template, want := range map[string]struct {
		field string
		names []string
	}{
		"scrum":  {"State", []string{"Open", "In Progress", "To Verify", "Done", "Duplicate"}},
		"kanban": {"Stage", []string{"Backlog", "Develop", "Review", "Test", "Staging", "Done"}},
		"": {"State", []string{"Submitted", "Open", "In Progress", "To be discussed", "Reopened", "Can't Reproduce", "Duplicate", "Fixed", "Won't fix",
			"Incomplete", "Obsolete", "Verified"}},
	} {
		serving(t, youtracktest.Made("0-1", "Bookshelf", "BOOK", template))
		fields, err := asks().Fields(ctx, by(olena), "0-1")
		if err != nil || len(fields) != 1 || fields[0].Name != want.field || !slices.Equal(names(fields[0]), want.names) || len(fields[0].Unfit) != 0 {
			t.Errorf("%q: %+v %v", template, fields, err)
			continue
		}
		if last := fields[0].Columns[slices.Index(want.names, "Duplicate")*boolInt(template == "scrum")]; last.Resolved != (template == "scrum") {
			t.Errorf("%q: %+v", template, last)
		}
	}
	odd := youtracktest.Made("0-1", "Bookshelf", "BOOK", "scrum")
	odd.Fields = []youtracktest.Field{
		{Type: "EnumProjectCustomField", Name: "State", Values: []youtracktest.Value{{Name: "Low"}}},
		{Type: "StateProjectCustomField", Name: "QA", Values: []youtracktest.Value{{Name: "Перевірка"}, {Name: "old", Archived: true}, {Name: "a\u202eb"}, {Name: strings.Repeat("x", 101)}, {Name: " blank"}}},
		{Type: "StateProjectCustomField", Name: "Empty"},
		{Type: "StateProjectCustomField", Name: "[QA]", Values: []youtracktest.Value{{Name: "Open"}}},
	}
	serving(t, odd)
	fields, err := asks().Fields(ctx, by(olena), "0-1")
	if err != nil || len(fields) != 3 || !slices.Equal(names(fields[0]), []string{"Перевірка"}) || len(fields[0].Unfit) != 3 || strings.ContainsRune(fields[0].Unfit[0], '\u202e') || len(fields[1].Columns) != 0 ||
		len(fields[2].Columns) != 0 || len(fields[2].Unfit) != 1 {
		t.Errorf("%+v %v", fields, err)
	}
	_, err = asks().Fields(ctx, by(taras), "0-1")
	if trackerError(t, err).Status != 403 || !strings.Contains(err.Error(), "Read Project Full") || !strings.Contains(err.Error(), "by hand") {
		t.Errorf("without the right: %v", err)
	}
	s := serving(t, odd)
	for _, id := range []string{"", "../users/me", "0-1/customFields?x"} {
		if _, err := asks().Fields(ctx, by(olena), id); err == nil || len(s.Got("")) != 0 {
			t.Errorf("%q is no id: %v, %+v", id, err, s.Got(""))
		}
	}
}

func boolInt(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

// AC-03: a project is asked for once, with what the person chose.
func TestAProjectIsAskedForOnce(t *testing.T) {
	draft := external.PlaceDraft{Name: "Книжкова полиця", Short: "BOOK", Template: "kanban", Leader: "1-7"}
	s := serving(t)
	made, err := asks().Create(ctx, by(olena), draft)
	if err != nil || made.ID == "" || made.Short != "BOOK" || made.By != "1-7" {
		t.Fatalf("%+v %v", made, err)
	}
	got := s.Got("")
	if len(got) != 1 || got[0].Method != "POST" || !strings.HasPrefix(got[0].URI, "/api/admin/projects?template=kanban&") || got[0].Body != `{"leader":{"id":"1-7"},"name":"Книжкова полиця","shortName":"BOOK"}` {
		t.Errorf("%+v", got)
	}
	if found, ok, err := asks().Find(ctx, by(taras), external.PlaceDraft{Short: "BOOK"}); err != nil || !ok || found != (external.TrackerPlace{ID: made.ID, Name: draft.Name, Short: "BOOK", By: "1-7"}) {
		t.Errorf("%+v %v %v", found, ok, err)
	}
	if _, ok, err := asks().Find(ctx, by(olena), external.PlaceDraft{Short: "OTHER"}); ok || err != nil {
		t.Errorf("one that is not there: %v %v", ok, err)
	}
	if _, err := asks().Create(ctx, by(olena), draft); trackerError(t, err).Status != 400 || !trackerError(t, err).Left {
		t.Errorf("an id that is taken: %v", err)
	}
	if _, err := asks().Create(ctx, by(taras), external.PlaceDraft{Name: "B", Short: "BB", Leader: "1-8"}); trackerError(t, err).Status != 403 {
		t.Errorf("without the right: %v", err)
	}
	// A project that is made without a template has no word of one.
	if _, err := asks().Create(ctx, by(olena), external.PlaceDraft{Name: "B", Short: "B2", Leader: "1-7"}); err != nil || !strings.HasPrefix(s.Got("POST")[3].URI, "/api/admin/projects?fields=") {
		t.Errorf("%v %+v", err, s.Got("POST"))
	}
	before := len(s.Got(""))
	for name, d := range map[string]external.PlaceDraft{
		"no name":          {Short: "BOOK", Leader: "1-7"},
		"a hidden sign":    {Name: "Bo\u202eok", Short: "BOOK", Leader: "1-7"},
		"digits alone":     {Name: "B", Short: "12", Leader: "1-7"},
		"small letters":    {Name: "B", Short: "book", Leader: "1-7"},
		"a dash":           {Name: "B", Short: "BO-OK", Leader: "1-7"},
		"too long":         {Name: "B", Short: strings.Repeat("B", 21), Leader: "1-7"},
		"another template": {Name: "B", Short: "BOOK", Template: "x&y=1", Leader: "1-7"},
	} {
		if err := asks().Check(d); err == nil {
			t.Errorf("%s is taken", name)
		}
		if _, err := asks().Create(ctx, by(olena), d); err == nil {
			t.Errorf("%s is asked for", name)
		}
	}
	if after := len(s.Got("")); after != before {
		t.Errorf("%d requests for what cannot be taken", after-before)
	}
}

// AC-03, AC-04: whatever becomes of a request, it is made once, and what is said of it is Reel's own.
func TestNoErrorOfASetupIsTheTrackersAndNoneAsksTwice(t *testing.T) {
	word := func(status int) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, _ *http.Request) bool {
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"error":"YOUTRACKS WORD %s","id":"%s","name":"%s","login":"%s","shortName":"BOOK"}`, olena, olena, olena, olena)
			return true
		}
	}
	section, err := external.BuildBoard(must(asks().Section(drafted())), nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]func(c external.Connector) error{
		"who":    func(c external.Connector) error { _, err := c.Who(ctx, by(olena)); return err },
		"places": func(c external.Connector) error { _, _, err := c.Places(ctx, by(olena), ""); return err },
		"fields": func(c external.Connector) error { _, err := c.Fields(ctx, by(olena), "0-1"); return err },
		"create": func(c external.Connector) error {
			_, err := c.Create(ctx, by(olena), external.PlaceDraft{Name: "B", Short: "BOOK", Leader: "1-7"})
			return err
		},
		"find": func(c external.Connector) error {
			_, _, err := c.Find(ctx, by(olena), external.PlaceDraft{Short: "BOOK"})
			return err
		},
		"try": func(c external.Connector) error { _, err := c.Try(ctx, by(olena), section, "BOOK-1"); return err },
	}
	for name, before := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"a refusal": word(400), "a fault": word(500), "a bad gateway": word(502), "the token given back": word(200), "another address": word(302),
		"a list in place of one": func(w http.ResponseWriter, _ *http.Request) bool {
			_, _ = w.Write([]byte(`"YOUTRACKS WORD"`))
			return true
		},
		"a broken connection": func(w http.ResponseWriter, _ *http.Request) bool {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return true
		},
	} {
		for call, do := range calls {
			s := serving(t, youtracktest.Made("0-1", "Bookshelf", "BOOK", "scrum"))
			s.Before = before
			err := do(asks())
			said := fmt.Sprint(err)
			if err == nil || strings.Contains(said, "WORD") || strings.Contains(said, "aB3xyz") || strings.Contains(said, "http.address") {
				t.Errorf("%s, %s: %s", name, call, said)
			} else if e := trackerError(t, err); !e.Left {
				t.Errorf("%s, %s: said not to have been sent", name, call)
			}
			if got := s.Got(""); len(got) != 1 || got[0].Token != olena || strings.Contains(got[0].URI+got[0].Body, "aB3xyz") {
				t.Errorf("%s, %s: %d requests: %+v", name, call, len(got), got)
			}
		}
	}
	// A host that is not there was asked for nothing.
	_, err = asks().Create(ctx, external.TrackerAt{Address: "https://nowhere.example.com", Token: []byte(olena)}, external.PlaceDraft{Name: "B", Short: "BOOK", Leader: "1-7"})
	if trackerError(t, err).Left {
		t.Errorf("%v", err)
	}
}

func must(d external.DeclaredBoard, err error) external.DeclaredBoard {
	if err != nil {
		panic(err)
	}
	return d
}

func drafted() external.SectionDraft {
	return external.SectionDraft{Address: address, Field: "Stage", Columns: []string{"Backlog", "Develop", "Review", "Done"}, Policy: external.Forward,
		Moves: external.BoardMoves{Started: "Develop", Opened: "Review", Merged: "Done"}}
}

// What the page offers and checks is what the module takes.
func TestTheWordsOfAProjectAreThoseItIsMadeBy(t *testing.T) {
	c := &Connector{}
	w := c.Words(forge.Repository{})
	for _, template := range w.Templates {
		if err := c.Check(external.PlaceDraft{Name: "Bookshelf", Short: w.Short, Template: template.Value}); err != nil || template.Name == "" {
			t.Errorf("%+v: %v", template, err)
		}
	}
	form := regexp.MustCompile(w.ShortForm)
	for _, short := range []string{w.Short, "book", "1A", "", strings.Repeat("B", 21), "B-1"} {
		if err := c.Check(external.PlaceDraft{Name: "Bookshelf", Short: short}); form.MatchString(short) != (err == nil) {
			t.Errorf("%q: %v", short, err)
		}
	}
	if len(w.Templates) != 3 || w.ShortSays == "" || !strings.HasSuffix(w.Columns, "{field} in the order your cards go through them, at first without those that close an issue.") {
		t.Errorf("%+v", w)
	}
}

// A short name is text in the pattern, whatever its signs mean there.
func TestTheIssuesOfAnotherProjectAreNotThoseOfThisOne(t *testing.T) {
	n := (&Connector{}).Numbers("A.B")
	pattern := regexp.MustCompile("^(" + n.Pattern + ")$")
	if n.Example != "A.B-1" || !pattern.MatchString("A.B-12") || pattern.MatchString("AXB-12") {
		t.Errorf("%+v", n)
	}
}

// AC-01: the section that is written moves a card of a YouTrack that takes no other type than its own.
func TestTheSectionReadsAndMovesACard(t *testing.T) {
	p := youtracktest.Made("0-1", "Bookshelf", "BOOK", "kanban")
	p.Cards["BOOK-1"] = map[string]string{"Priority": "Normal", "Stage": "Backlog"}
	s := serving(t, p)
	setup, err := external.BuildBoard(must(asks().Section(drafted())), nil)
	if err != nil {
		t.Fatal(err)
	}
	if column, err := asks().Try(ctx, by(taras), setup, "BOOK-1"); err != nil || column != "Backlog" {
		t.Errorf("%q %v", column, err)
	}
	move, err := setup.MoveRequest("BOOK-1", external.Standing{}, "Develop")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&httpapi.Board{}).Ask(ctx, address, setup.HTTP.Auth, move, []byte(olena)); err != nil {
		t.Errorf("%v: %+v", err, s.Got("POST"))
	}
	if column, err := asks().Try(ctx, by(taras), setup, "BOOK-1"); err != nil || column != "Develop" {
		t.Errorf("after the move: %q %v", column, err)
	}
	if _, err := asks().Try(ctx, by(taras), setup, "BOOK-2"); trackerError(t, err).Status != 404 {
		t.Errorf("no such issue: %v", err)
	}
	s.Under(func(*youtracktest.Service) { p.Machine = true })
	if _, err := asks().Try(ctx, by(taras), setup, "BOOK-1"); err == nil || !strings.Contains(err.Error(), "state machine") {
		t.Errorf("a state machine: %v", err)
	}
	for _, field := range []string{"A]", "{issue}", "{column}"} {
		d := drafted()
		d.Field = field
		if _, err := asks().Section(d); err == nil {
			t.Errorf("a field %q is written", field)
		}
	}
}
