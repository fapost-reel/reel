package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	address = "https://example.com"
	token   = "aB3xyz-olena-0123456789"
)

var (
	ctx = context.Background()
	// tracked is what the tracker of the running test answers.
	tracked atomic.Pointer[http.HandlerFunc]
)

// TestMain leads example.com to a server of the tests, over TLS as it really is, and no request anywhere else.
func TestMain(m *testing.M) {
	front := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*tracked.Load())(w, r) }))
	// It would tell of each connection a test breaks.
	front.Config.ErrorLog = nil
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

// keys is the Keychain with the token of one tracker, "" for none.
type keys struct {
	mu    sync.Mutex
	token string
	err   error
}

func (k *keys) put(token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.token = token
}

func (k *keys) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case k.err != nil:
		return nil, k.err
	case name != secrets.Tracker(address) || k.token == "":
		return nil, secrets.ErrMissing
	}
	return []byte(k.token), nil
}

func (k *keys) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	_, err := k.Read(ctx, name)
	return time.Time{}, err
}

// asked is one request as the tracker got it.
type asked struct {
	method, uri, body string
	header            http.Header
}

// service is the tracker: what it was asked, and what it answers.
type service struct {
	mu   sync.Mutex
	got  []asked
	give http.HandlerFunc
}

func (s *service) all() []asked {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]asked(nil), s.got...)
}

func (s *service) answers(give http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.give = give
}

func said(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// inColumn is the answer about a card.
func inColumn(name string) http.HandlerFunc { return said(200, `{"state":{"name":"`+name+`"}}`) }

func declared(change func(*external.DeclaredBoard)) external.Setup {
	d := external.DeclaredBoard{Columns: []string{"Open", "Done"}, Policy: external.Forward, Moves: external.BoardMoves{Merged: "Done"},
		HTTP: &external.BoardHTTP{Address: address, Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/me?fields=login"}, Name: "login"}}}
	d.Read.Get, d.Read.Column = "/issues/{issue}", "state.name"
	d.Move.Post, d.Move.Body = "/issues/{issue}", map[string]any{"state": "{column}"}
	if change != nil {
		change(&d)
	}
	s, err := external.BuildBoard(d, nil)
	if err != nil {
		panic(err)
	}
	return s
}

// opened is a board of the tracker s, with no distance between two requests but where a test sets one.
func opened(t *testing.T) (*Board, *service, *keys) {
	t.Helper()
	s, k := &service{give: inColumn("Open")}, &keys{token: token}
	handle := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.got = append(s.got, asked{r.Method, r.RequestURI, string(body), r.Header})
		give := s.give
		s.mu.Unlock()
		give(w, r)
	})
	tracked.Store(&handle)
	return &Board{Keys: k, pace: time.Nanosecond, bound: 5 * time.Second}, s, k
}

func talk(t *testing.T, b *Board, s external.Setup) external.Cards {
	t.Helper()
	cards, err := b.Open(ctx, s, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cards.Close(ctx) })
	return cards
}

// AC-05: the requests are those that were allowed, and the token stands in the named header alone.
func TestTheRequestsAreThoseThatWereAllowed(t *testing.T) {
	b, s, _ := opened(t)
	cards := talk(t, b, declared(nil))
	if column, err := cards.Column(ctx, "FP-1"); err != nil || column != "Open" {
		t.Fatalf("%q %v", column, err)
	}
	s.answers(said(204, ""))
	if err := cards.Move(ctx, "FP-1", "Done"); err != nil {
		t.Fatal(err)
	}
	s.answers(said(200, `{"login":"olena"}`))
	if who, err := b.Who(ctx, declared(func(d *external.DeclaredBoard) { d.HTTP.Auth = external.BoardAuth{Header: "PRIVATE-TOKEN"} }), []byte(token)); err != nil || who != "olena" {
		t.Fatalf("%q %v", who, err)
	}
	want := []asked{{method: "GET", uri: "/issues/FP-1"}, {method: "POST", uri: "/issues/FP-1", body: `{"state":"Done"}`}, {method: "GET", uri: "/me?fields=login"}}
	got := s.all()
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, r := range got {
		if r.method != want[i].method || r.uri != want[i].uri || r.body != want[i].body {
			t.Errorf("%+v", r)
		}
		header, value := "Authorization", "Bearer "+token
		if i == 2 {
			header, value = "Private-Token", token
		}
		if r.header.Get(header) != value || r.header.Get("User-Agent") != "reel" || r.header.Get("Accept") != "application/json" || (r.header.Get("Content-Type") == "application/json") != (r.body != "") {
			t.Errorf("%v", r.header)
		}
		r.header.Del(header)
		if strings.Contains(fmt.Sprint(r), token) {
			t.Errorf("the token is elsewhere too: %+v", r)
		}
	}
}

// AC-04: whatever becomes of a request, it is made once, and what is said of it is Reel's own.
func TestARequestIsMadeOnceAndNoErrorIsTheTrackers(t *testing.T) {
	breaks := func(w http.ResponseWriter, _ *http.Request) {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}
	elsewhere := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://evil.example/"+token)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	text := `{"error":"TRACKERS WORD ` + token + `"}`
	for name, c := range map[string]struct {
		give http.HandlerFunc
		says string
		// moved says that a move that came to this is no failure.
		moved bool
	}{
		"the connection breaks": {breaks, "the connection broke", false},
		"no answer":             {func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, "in time", false},
		"another address":       {elsewhere, "HTTP 307", false},
		"no right":              {said(401, text), "HTTP 401", false},
		"forbidden":             {said(403, text), "HTTP 403", false},
		"no such card":          {said(404, text), "HTTP 404", false},
		"a fault":               {said(500, text), "HTTP 500", false},
		"no JSON":               {said(200, "TRACKERS WORD "+token), "cannot be read", true},
		"nothing at the place":  {said(200, text), "state", true},
		"no text at the place":  {said(200, `{"state":{"name":7}}`), "state.name", true},
		"too long":              {said(200, `{"state":{"name":"Open"},"x":"`+strings.Repeat("x", 4<<20)+`"}`), "4 MB", false},
		"the token as a column": {inColumn("is " + token), "the token", true},
	} {
		t.Run(name, func(t *testing.T) {
			b, s, _ := opened(t)
			s.answers(c.give)
			if name == "no answer" {
				b.bound = 200 * time.Millisecond
			}
			cards := talk(t, b, declared(nil))
			_, err := cards.Column(ctx, "FP-1")
			said := fmt.Sprint(err)
			if err == nil || !strings.Contains(said, c.says) || !strings.Contains(said, "example.com") || strings.Contains(said, "TRACKERS") || strings.Contains(said, token) || strings.Contains(said, "evil") {
				t.Errorf("%s", said)
			}
			if n := len(s.all()); n != 1 {
				t.Errorf("%d requests to read", n)
			}
			err = cards.Move(ctx, "FP-1", "Done")
			if (err == nil) != c.moved || strings.Contains(fmt.Sprint(err), token) || strings.Contains(fmt.Sprint(err), "TRACKERS") {
				t.Errorf("a move: %v", err)
			}
			if n := len(s.all()); n != 2 {
				t.Errorf("%d requests to move", n-1)
			}
		})
	}
	b, s, _ := opened(t)
	// A name is cut before it is shown, and a part of a long token is a secret too.
	for _, token := range []string{token, strings.Repeat("aB3-", 60)} {
		s.answers(said(200, `{"login":"`+token+`"}`))
		if who, err := b.Who(ctx, declared(nil), []byte(token)); err == nil || who != "" || strings.Contains(err.Error(), token[:8]) {
			t.Errorf("the token is its owner's name: %q %v", who, err)
		}
	}
	s.answers(said(200, `{"login":"ole\u202ena `+strings.Repeat("x", 200)+`"}`))
	if who, err := b.Who(ctx, declared(nil), []byte(token)); err != nil || strings.ContainsRune(who, '\u202e') || len([]rune(who)) != 100 {
		t.Errorf("a name is anybody's text: %q %v", who, err)
	}
}

// AC-07: a tracker that was asked too often is left alone until the time it names.
func TestATrackerThatWasAskedTooOftenIsLeftAlone(t *testing.T) {
	start := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		header, value string
		wait          time.Duration
	}{
		"an answer that breaks off":   {"Retry-After", "90", 90 * time.Second},
		"seconds":                     {"Retry-After", "90", 90 * time.Second},
		"a date":                      {"Retry-After", start.Add(5 * time.Minute).Format(http.TimeFormat), 5 * time.Minute},
		"a moment in seconds":         {"X-RateLimit-Reset", fmt.Sprint(start.Add(2 * time.Minute).Unix()), 2 * time.Minute},
		"a moment in milliseconds":    {"X-RateLimit-Reset", fmt.Sprint(start.Add(2 * time.Minute).UnixMilli()), 2 * time.Minute},
		"a count of seconds":          {"X-RateLimit-Reset", "45", 45 * time.Second},
		"nothing":                     {"X-Other", "1", time.Minute},
		"a word":                      {"Retry-After", "soon", time.Minute},
		"a time that is over":         {"X-RateLimit-Reset", fmt.Sprint(start.Add(-time.Hour).Unix()), time.Minute},
		"a week":                      {"Retry-After", "604800", time.Hour},
		"more than a number can hold": {"Retry-After", "99999999999999999999", time.Minute},
		"a very long time":            {"Retry-After", "9223372036854775807", time.Hour},
		"less than nothing":           {"Retry-After", "-5", time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			b, s, _ := opened(t)
			// A clock that is set forward, and goes on by itself.
			now, began := start, time.Now()
			b.now = func() time.Time { return now.Add(time.Since(began)) }
			cards := talk(t, b, declared(nil))
			s.answers(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set(c.header, c.value)
				if name == "an answer that breaks off" {
					w.Header().Set("Content-Length", "100")
				}
				w.WriteHeader(http.StatusTooManyRequests)
			})
			_, first := cards.Column(ctx, "FP-1")
			if first == nil || !strings.Contains(first.Error(), "HTTP 429") {
				t.Fatal(first)
			}
			s.answers(inColumn("Open"))
			now = start.Add(c.wait - 5*time.Second)
			// The words are kept with the card for as long as they are true, so they name no time.
			if _, err := cards.Column(ctx, "FP-2"); err == nil || err.Error() != first.Error() {
				t.Errorf("asked before the time: %v, not %v", err, first)
			}
			if _, err := b.Who(ctx, declared(nil), []byte(token)); err == nil {
				t.Error("asked whose the token is before the time")
			}
			if n := len(s.all()); n != 1 {
				t.Errorf("%d requests", n)
			}
			now = start.Add(c.wait + 5*time.Second)
			if _, err := cards.Column(ctx, "FP-2"); err != nil {
				t.Errorf("after the time: %v", err)
			}
		})
	}
}

// A move is written down before it is made, so nothing is waited for between the two: a stop there would leave a
// question about a move that never was.
func TestAMoveIsNeverWaitedFor(t *testing.T) {
	b, s, _ := opened(t)
	b.pace = 400 * time.Millisecond
	cards := talk(t, b, declared(nil))
	began := time.Now()
	if _, err := cards.Column(ctx, "FP-1"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 400*time.Millisecond {
		t.Errorf("the reading ended after %s, so the move would have to wait", took)
	}
	// Another conversation is told to wait meanwhile.
	b.rest(address, time.Now().Add(time.Hour))
	began = time.Now()
	if err := cards.Move(ctx, "FP-1", "Done"); err != nil || len(s.all()) != 2 {
		t.Fatalf("%v, %d requests", err, len(s.all()))
	}
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Errorf("the move waited %s", took)
	}

	b, s, _ = opened(t)
	b.pace = 400 * time.Millisecond
	cards = talk(t, b, declared(nil))
	began = time.Now()
	for range 3 {
		if _, err := cards.Column(ctx, "FP-1"); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(began); took < 1200*time.Millisecond || len(s.all()) != 3 {
		t.Errorf("3 requests in %s", took)
	}

	// Cut off while it waits, a reading gives no column, so that no move is begun.
	b, s, k := opened(t)
	b.pace = time.Hour
	cards = talk(t, b, declared(nil))
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if column, err := cards.Column(short, "FP-1"); err == nil || len(s.all()) != 1 || !strings.Contains(err.Error(), "no time left") {
		t.Errorf("%q, %d requests, %v", column, len(s.all()), err)
	}
	// The Keychain is not to blame for a time that is over.
	k.err = context.DeadlineExceeded
	if _, err := cards.Column(short, "FP-2"); err == nil || !strings.Contains(err.Error(), "no time left") {
		t.Error(err)
	}
}

// A token that was taken away serves the card under way to its end, and no other.
func TestATokenThatWasTakenAwayServesNoFurtherCard(t *testing.T) {
	b, s, k := opened(t)
	cards := talk(t, b, declared(nil))
	if _, err := cards.Column(ctx, "FP-1"); err != nil {
		t.Fatal(err)
	}
	k.put("")
	if err := cards.Move(ctx, "FP-1", "Done"); err != nil {
		t.Error(err)
	}
	if _, err := cards.Column(ctx, "FP-1"); err != nil {
		t.Error(err)
	}
	if _, err := cards.Column(ctx, "FP-2"); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Errorf("%v", err)
	}
	if err := cards.Move(ctx, "FP-2", "Done"); err == nil {
		t.Error("moved without a token")
	}
	if _, err := b.Open(ctx, declared(nil), nil); err == nil || !strings.Contains(err.Error(), "no token") {
		t.Errorf("opened without a token: %v", err)
	}
	k.err = errors.New("security said " + token)
	if _, err := b.Open(ctx, declared(nil), nil); err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "Keychain") {
		t.Errorf("the Keychain is locked: %v", err)
	}
	if n := len(s.all()); n != 3 {
		t.Errorf("%d requests", n)
	}
	k.err = nil
	k.put("two words")
	if _, err := talk(t, b, declared(nil)).Column(ctx, "FP-3"); err == nil || strings.Contains(err.Error(), "two words") || len(s.all()) != 3 {
		t.Errorf("a value that is no token was sent: %v", err)
	}
}

// AC-03: Linear takes one address for all, a query and the id of a column.
func TestAColumnGoesByItsIdInAQuery(t *testing.T) {
	b, s, _ := opened(t)
	setup := declared(func(d *external.DeclaredBoard) {
		d.IDs = map[string]string{"Open": "id-1", "Done": "id-2"}
		d.Read = external.Reading{Call: external.Call{Post: "/graphql", Body: map[string]any{"query": "query($i: String!) { issue(id: $i) { state { name } } }", "variables": map[string]any{"i": "{issue}"}}}, Column: "data.issue.state.name"}
		d.Move = external.Call{Post: "/graphql", Body: map[string]any{"query": "mutation { x }", "variables": map[string]any{"i": "{issue}", "s": "{column_id}"}}}
	})
	s.answers(said(200, `{"data":{"issue":{"state":{"name":"Open"}}}}`))
	cards := talk(t, b, setup)
	if column, err := cards.Column(ctx, "ENG-1"); err != nil || column != "Open" {
		t.Fatalf("%q %v", column, err)
	}
	if err := cards.Move(ctx, "ENG-1", "Done"); err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Variables struct{ I, S string }
	}
	if err := json.Unmarshal([]byte(s.all()[1].body), &sent); err != nil || sent.Variables.I != "ENG-1" || sent.Variables.S != "id-2" {
		t.Errorf("%s %v", s.all()[1].body, err)
	}
	// A query that failed is an answer of 200 with no data.
	s.answers(said(200, `{"data":null,"errors":[{"message":"TRACKERS WORD"}]}`))
	if _, err := cards.Column(ctx, "ENG-2"); err == nil || strings.Contains(err.Error(), "TRACKERS") {
		t.Error(err)
	}
}

// A setup asks by address and has no section yet. It and the cards keep one distance to one tracker, and one rest.
func TestASetupAndTheCardsKeepOneDistanceAndOneRest(t *testing.T) {
	b, s, _ := opened(t)
	b.pace = 300 * time.Millisecond
	cards := talk(t, b, declared(nil))
	auth := external.BoardAuth{Header: "Authorization", Prefix: "Bearer "}
	ask := func() ([]byte, error) {
		return b.Ask(ctx, address, auth, external.Request{Method: "GET", URL: address + "/projects"}, []byte(token))
	}
	began := time.Now()
	body, err := ask()
	if err != nil || string(body) != `{"state":{"name":"Open"}}` {
		t.Fatalf("%s %v", body, err)
	}
	if _, err := cards.Column(ctx, "FP-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ask(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 2*b.pace {
		t.Errorf("three requests in %s", took)
	}
	s.answers(said(http.StatusTooManyRequests, ""))
	var refused *external.TrackerError
	if _, err := ask(); !errors.As(err, &refused) || refused.Status != http.StatusTooManyRequests || !refused.Left {
		t.Errorf("asked too often: %+v", refused)
	}
	asked := len(s.all())
	if _, err := cards.Column(ctx, "FP-2"); err == nil {
		t.Error("a card is read while the tracker is left alone for a setup")
	}
	if _, err := ask(); !errors.As(err, &refused) || refused.Status != 0 || refused.Left {
		t.Errorf("a request that was never made: %+v", refused)
	}
	if n := len(s.all()); n != asked {
		t.Errorf("%d requests in the rest", n-asked)
	}
}
