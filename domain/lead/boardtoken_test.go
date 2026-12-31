package lead_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	tracked    = "https://team.youtrack.cloud"
	tokenOlena = "aB3xyz-olena-01234"
	tokenTaras = "aB3xyz-taras-01234"
)

// vault is the Keychain with the tokens of trackers. A locked one gives and takes nothing.
type vault struct {
	mu     sync.Mutex
	held   map[secrets.Name]string
	locked bool
	// saved and removed are what happens once a token is in or out, before the call returns.
	saved, removed func()
}

func (v *vault) put(address, token string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.held[secrets.Tracker(address)] = token
}

func (v *vault) lock(locked bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.locked = locked
}

func (v *vault) has(address string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.held[secrets.Tracker(address)]
}

func (v *vault) Read(ctx context.Context, name secrets.Name) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	switch token, found := v.held[name]; {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case v.locked:
		return nil, errors.New("the Keychain is locked")
	case !found:
		return nil, secrets.ErrMissing
	default:
		return []byte(token), nil
	}
}

func (v *vault) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	_, err := v.Read(ctx, name)
	return time.Now(), err
}

func (v *vault) Save(_ context.Context, name secrets.Name, value []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := name.TrackerAddress(); !ok || v.locked {
		return errors.New("the Keychain did not take it")
	}
	v.held[name] = string(value)
	if v.saved != nil {
		v.saved()
	}
	return nil
}

func (v *vault) Remove(_ context.Context, name secrets.Name) error {
	v.mu.Lock()
	if v.locked {
		v.mu.Unlock()
		return errors.New("the Keychain is locked")
	}
	delete(v.held, name)
	then := v.removed
	v.mu.Unlock()
	if then != nil {
		then()
	}
	return nil
}

// overHTTP is a tracker with an address. Like the real one it begins nothing without a token, and reads the token anew
// for each card.
type overHTTP struct {
	*tracker
	keys *vault
	// owners are whose each token is.
	owners map[string]string
	// lent are the tokens a program holds, by the account they are asked for as.
	lent map[string]string
	// lends are what a program was asked for: its name, the address of the tracker where that is not the usual one of
	// these tests, and the account.
	lends []string
}

func (o *overHTTP) Lend(_ context.Context, program, address, account string) ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if address != tracked && address != hubAddress {
		program += " " + address
	}
	o.lends = append(o.lends, program+" "+account)
	if o.lent[account] == "" {
		return nil, errors.New("gh holds no token for " + account)
	}
	return []byte(o.lent[account]), nil
}

// Takes knows the requests of the hub's own section, as the real one does those of the setup.
func (o *overHTTP) Takes(what external.Setup) error {
	if what.HTTP == nil || what.HTTP.Auth.From == "" || strings.HasPrefix(what.Move.Post, "/cards/") {
		return nil
	}
	return errors.New("the token of gh goes only with the requests of Reel's own setup")
}

func (o *overHTTP) token(ctx context.Context, what external.Setup) error {
	if what.HTTP == nil {
		return errors.New("this board has no address")
	}
	if program := what.HTTP.Auth.From; program != "" {
		if err := o.Takes(what); err != nil {
			return err
		}
		_, err := o.Lend(ctx, program, what.HTTP.Address, what.Account)
		return err
	}
	_, err := o.keys.Read(ctx, secrets.Tracker(what.HTTP.Address))
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return errors.New("no token for " + what.HTTP.Address + " is saved")
	case err != nil:
		return errors.New("the Keychain did not give the token")
	}
	return nil
}

func (o *overHTTP) Sweep(context.Context) error { return nil }

func (o *overHTTP) Open(ctx context.Context, what external.Setup, closed []string) (external.Cards, error) {
	if err := o.token(ctx, what); err != nil {
		return nil, err
	}
	cards, err := o.tracker.Open(ctx, what, closed)
	return &withToken{Cards: cards, of: o, what: what}, err
}

func (o *overHTTP) Who(ctx context.Context, _ external.Setup, token []byte) (string, error) {
	if err := o.note(ctx, "who"); err != nil {
		return "", err
	}
	if o.owners[string(token)] == "" {
		return "", errors.New(tracked + " does not take the token (HTTP 401)")
	}
	return o.owners[string(token)], nil
}

type withToken struct {
	external.Cards
	of    *overHTTP
	what  external.Setup
	issue string
}

func (c *withToken) Column(ctx context.Context, issue string) (string, error) {
	if c.issue != issue {
		c.issue = ""
		if err := c.of.token(ctx, c.what); err != nil {
			return "", err
		}
		c.issue = issue
	}
	return c.Cards.Column(ctx, issue)
}

func (c *withToken) Move(ctx context.Context, issue, column string) error {
	if c.issue != issue {
		return errors.New("the card was not read before it was to be moved")
	}
	return c.Cards.Move(ctx, issue, column)
}

func describeHTTP(t *testing.T, policy external.Policy) external.Setup {
	t.Helper()
	d := external.DeclaredBoard{
		HTTP: &external.BoardHTTP{Address: tracked, Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
			Who: external.Whose{Call: external.Call{Get: "/me"}, Name: "login"}},
		Columns: []string{"Open", "Doing", "Review", "Done"}, Policy: policy,
		Moves: external.BoardMoves{Started: "Doing", Opened: "Review", Merged: "Done"},
	}
	d.Read.Get, d.Read.Column = "/issues/{issue}", "state"
	d.Move.Post, d.Move.Body = "/issues/{issue}", map[string]any{"state": "{column}"}
	s, err := external.BuildBoard(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// newOverHTTP is a world whose person allowed a board with an address and gave no token for it yet.
func newOverHTTP(t *testing.T) boarded {
	b := newBoarded(t)
	b.mcp = &tracker{}
	b.over = &overHTTP{tracker: b.board, keys: &vault{held: map[secrets.Name]string{}}, owners: map[string]string{tokenOlena: "olena", tokenTaras: "taras"}}
	setup := describeHTTP(t, external.Forward)
	b.text.at[base] = setup
	b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, setup))
	return b
}

func (b boarded) trackers() (list []nodes.TrackerToken) {
	b.t.Helper()
	b.read(func(tx nodes.Tx) error {
		m, err := tx.Machine()
		list = m.Trackers
		return err
	})
	return list
}

// AC-05: a token goes to the address the person allowed, and is kept once the tracker has said whose it is.
func TestATokenOfATrackerIsKeptForTheTextThatWasAllowed(t *testing.T) {
	for name, c := range map[string]struct {
		token  string
		change func(b boarded, digest string) string
		// asked says that the tracker got the token.
		asked bool
	}{
		"no token at all":        {token: "two words"},
		"a page that is old":     {token: tokenOlena, change: func(boarded, string) string { return strings.Repeat("0", 64) }},
		"a text that is another": {token: tokenOlena, change: func(b boarded, digest string) string { b.text.at[base] = describeHTTP(t, external.Free); return digest }},
		"a text nobody allowed": {token: tokenOlena, change: func(b boarded, _ string) string {
			b.text.at[base] = describeHTTP(t, external.Free)
			return b.text.at[base].Digest
		}},
		"a yes that was taken back": {token: tokenOlena, change: func(b boarded, digest string) string {
			b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
			return digest
		}},
		"a board with a server": {token: tokenOlena, change: func(b boarded, _ string) string {
			b.text.at[base] = describe(t, external.Forward)
			b.must(b.engine(b.store).AllowBoard(b.ctx, b.project, b.text.at[base]))
			return b.text.at[base].Digest
		}},
		"a token of nobody": {token: "aB3xyz-nobody-0123", asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newOverHTTP(t)
			digest := b.text.at[base].Digest
			if c.change != nil {
				digest = c.change(b, digest)
			}
			err := b.boarding().SaveTracker(b.ctx, b.project, digest, []byte(c.token))
			if !errors.Is(err, nodes.ErrRefused) || strings.Contains(err.Error(), c.token) {
				t.Errorf("%v", err)
			}
			if asked := b.board.asked("who") != 0; asked != c.asked || b.over.keys.has(tracked) != "" || len(b.trackers()) != 0 {
				t.Errorf("asked %v, kept %q, %+v", asked, b.over.keys.has(tracked), b.trackers())
			}
		})
	}
}

// AC-06: a token is kept, replaced and taken out, and the list of addresses says whose it is.
func TestTheTokenOfATrackerIsKeptReplacedAndTakenOut(t *testing.T) {
	b := newOverHTTP(t)
	l, digest := b.boarding(), b.text.at[base].Digest
	if _, err := l.AskTracker(b.ctx, b.project); !errors.Is(err, secrets.ErrMissing) {
		t.Errorf("without a token: %v", err)
	}
	for token, as := range map[string]string{tokenOlena: "olena", tokenTaras: "taras"} {
		b.must(l.SaveTracker(b.ctx, b.project, digest, []byte(token)))
		if got := b.trackers(); b.over.keys.has(tracked) != token || !slices.Equal(got, []nodes.TrackerToken{{Address: tracked, As: as}}) {
			t.Errorf("%q, %+v", b.over.keys.has(tracked), got)
		}
		if who, err := l.AskTracker(b.ctx, b.project); err != nil || who != as {
			t.Errorf("%q %v", who, err)
		}
	}
	// A token is asked about only for a text the person allowed.
	b.board.take()
	b.text.at[base] = describeHTTP(t, external.Free)
	if _, err := l.AskTracker(b.ctx, b.project); !errors.Is(err, nodes.ErrRefused) || b.board.asked("who") != 0 {
		t.Errorf("for another text: %v", err)
	}
	b.must(l.RemoveTracker(b.ctx, tracked))
	if b.over.keys.has(tracked) != "" || len(b.trackers()) != 0 {
		t.Errorf("%q, %+v", b.over.keys.has(tracked), b.trackers())
	}
	l.Keeper = nil
	for what, err := range map[string]error{"saved": l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)), "removed": l.RemoveTracker(b.ctx, tracked)} {
		if !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%s by a Reel that keeps no secret: %v", what, err)
		}
	}
}

// What fails on the way leaves no token that nobody can see, and no name of another on a token that stays.
func TestNoTokenOfATrackerIsKeptUnseen(t *testing.T) {
	b := newOverHTTP(t)
	l, digest := b.boarding(), b.text.at[base].Digest
	store := &full{Store: b.store}
	l.Engine.Store = store
	store.full.Store(true)
	if err := l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)); err == nil || b.over.keys.has(tracked) != "" {
		t.Errorf("the list was not written: %v", err)
	}
	store.full.Store(false)
	b.over.keys.lock(true)
	if err := l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)); err == nil || !strings.Contains(err.Error(), "the Keychain did not take the token") || b.over.keys.has(tracked) != "" {
		t.Errorf("the Keychain is locked: %v", err)
	}
	b.over.keys.lock(false)
	b.must(l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)))
	b.over.keys.lock(true)
	if err := l.SaveTracker(b.ctx, b.project, digest, []byte(tokenTaras)); err == nil {
		t.Error("the Keychain is locked")
	}
	if err := l.RemoveTracker(b.ctx, tracked); err == nil {
		t.Error("the Keychain is locked")
	}
	b.over.keys.lock(false)
	// A Keychain that refuses does not say which token it holds then, so whose it is is not known.
	if got := b.trackers(); b.over.keys.has(tracked) != tokenOlena || !slices.Equal(got, []nodes.TrackerToken{{Address: tracked}}) {
		t.Errorf("%q, %+v", b.over.keys.has(tracked), got)
	}
	// Reel ends, or its records fail, right after the Keychain took the new token.
	b.must(l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)))
	b.over.keys.saved = func() { store.full.Store(true) }
	if err := l.SaveTracker(b.ctx, b.project, digest, []byte(tokenTaras)); err == nil {
		t.Error("the name was not written")
	}
	store.full.Store(false)
	if got := b.trackers(); b.over.keys.has(tracked) != tokenTaras || !slices.Equal(got, []nodes.TrackerToken{{Address: tracked}}) {
		t.Errorf("%q, %+v", b.over.keys.has(tracked), got)
	}
}

// A token saved while the one before is taken out is seen, or is not there.
func TestSavingAndRemovingATokenTakeTurns(t *testing.T) {
	b := newOverHTTP(t)
	l, digest := b.boarding(), b.text.at[base].Digest
	b.must(l.SaveTracker(b.ctx, b.project, digest, []byte(tokenOlena)))
	out, on := make(chan struct{}), make(chan struct{})
	b.over.keys.removed = func() { close(out); <-on }
	ended := make(chan error, 2)
	go func() { ended <- l.RemoveTracker(b.ctx, tracked) }()
	<-out
	go func() { ended <- l.SaveTracker(b.ctx, b.project, digest, []byte(tokenTaras)) }()
	// Time enough for a saving that waits for nothing.
	time.Sleep(50 * time.Millisecond)
	close(on)
	b.must(errors.Join(<-ended, <-ended))
	if got := b.trackers(); b.over.keys.has(tracked) != tokenTaras || !slices.Equal(got, []nodes.TrackerToken{{Address: tracked, As: "taras"}}) {
		t.Errorf("%q, %+v", b.over.keys.has(tracked), got)
	}
}

// The projects a token serves are named where it is replaced.
func TestTheProjectsOfOneTokenAreKnown(t *testing.T) {
	b := newOverHTTP(t)
	second := b.second(nodes.Stops)
	users := func() (out []string) {
		b.read(func(tx nodes.Tx) error {
			list, err := nodes.TrackerUsers(tx, tracked)
			for _, p := range list {
				out = append(out, p.ID)
			}
			return err
		})
		return out
	}
	if got := users(); !slices.Equal(got, []string{b.project}) {
		t.Errorf("%v", got)
	}
	b.must(b.engine(b.store).AllowBoard(b.ctx, second.ID, b.text.at[base]))
	if got := users(); len(got) != 2 {
		t.Errorf("%v", got)
	}
	b.must(b.engine(b.store).AllowBoard(b.ctx, second.ID, describe(t, external.Forward)))
	b.must(b.engine(b.store).TurnBoardOff(b.ctx, b.project))
	if got := users(); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// AC-03: for a board whose token a program holds none is typed, kept or read from the Keychain, though one was saved for
// that address before.
func TestABoardOfAProgramTakesNoTypedToken(t *testing.T) {
	b := newOverHTTP(t)
	b.over.lent = map[string]string{"octocat": "gho_olena"}
	b.over.owners["gho_olena"] = "olena-gh"
	declared := describeHTTP(t, external.Forward).DeclaredBoard
	declared.HTTP.Auth.From, declared.Move.Post = "gh", "/cards/{issue}"
	setup, err := external.BuildBoard(declared, nil)
	b.must(err)
	b.text.at[base] = setup
	b.over.keys.put(tracked, tokenTaras)
	l := b.boarding()
	b.must(l.AllowBoard(b.ctx, b.project, setup.Digest))
	if err := l.SaveTracker(b.ctx, b.project, setup.Digest, []byte(tokenOlena)); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "gh holds the token") || b.board.asked("who") != 0 || b.over.keys.has(tracked) != tokenTaras || len(b.trackers()) != 0 {
		t.Errorf("%v, %q", err, b.board.calls)
	}
	if as, err := l.AskTracker(b.ctx, b.project); err != nil || as != "olena-gh" {
		t.Errorf("%q %v", as, err)
	}
	b.over.lent = nil
	if _, err := l.AskTracker(b.ctx, b.project); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "gh holds no token") {
		t.Errorf("without one: %v", err)
	}
}

// AC-03: a board of GitLab is asked at the address of its section, with the token glab holds for that server, and by
// the module that knows what such a token lacks.
func TestABoardOfAProgramAsksItsOwnServer(t *testing.T) {
	const own = "https://git.acme.com:8443"
	s := newSettingUp(t)
	declared := describeHTTP(t, external.Forward).DeclaredBoard
	declared.HTTP.Address, declared.HTTP.Auth.From, declared.Move.Post = own, "glab", "/cards/{issue}"
	setup, err := external.BuildBoard(declared, nil)
	s.must(err)
	section, err := json.Marshal(declared)
	s.must(err)
	s.lands(processFile + "\nboard: " + string(section) + "\n")
	l := s.setting()
	s.must(l.AllowBoard(s.ctx, s.project, setup.Digest))
	as, err := l.AskTracker(s.ctx, s.project)
	if err != nil || as != "olena" || !slices.Equal(s.over.lends, []string{"glab " + own + " octocat"}) || !slices.Equal(s.gl.calls, []string{"who " + own + " olena"}) || len(s.gh.calls) != 0 {
		t.Errorf("%q %v, lent %q, asked %q", as, err, s.over.lends, s.gl.calls)
	}
}
