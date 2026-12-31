// Package httpapi opens a team's board over the HTTP API of its tracker, by the requests a project wrote down and a
// person allowed. The token stands in the named header alone, and nothing net/http or the tracker says is passed on.
package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/adapters/channel/once"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	// answerTime is how long one answer is waited for, longest how long it may be.
	answerTime = 30 * time.Second
	longest    = 4 << 20
	// distance is the time between two requests to one address: ClickUp takes 100 in a minute.
	distance = 700 * time.Millisecond
	// A tracker that was asked too often and names no time is left alone for shortRest, and never longer than longRest.
	shortRest, longRest = time.Minute, time.Hour
)

// Program is a program of the person's that holds a token: Token gives that of an account at the address of a tracker for
// the caller to clear, and Takes says why it may not go with a section. Whose asks the tracker for the login of a token,
// nil where the program gives none but that of the account.
type Program struct {
	Token func(ctx context.Context, address, account string) ([]byte, error)
	Whose func(ctx context.Context, b *Board, address string, token []byte) (string, error)
	Takes func(what external.Setup) error
}

// Board is the port external.Tracker. Keys holds the tokens a person typed, each under the address of its tracker, and
// Programs those who hold one themselves, by the name a section calls them.
type Board struct {
	Keys     secrets.Store
	Programs map[string]Program

	mu sync.Mutex
	// free is when the next request to an address may go, resting until when it is asked nothing.
	free, resting map[string]time.Time

	// Set only by tests: distance and answerTime, and the clock.
	pace, bound time.Duration
	now         func() time.Time
}

var _ external.Tracker = (*Board)(nil)

// Sweep has nothing to stop: a request ends with the Reel that made it.
func (b *Board) Sweep(context.Context) error { return nil }

// Open asks the tracker nothing. Without a token there is no conversation.
func (b *Board) Open(ctx context.Context, what external.Setup, _ []string) (external.Cards, error) {
	if err := b.Takes(what); err != nil {
		return nil, err
	}
	if what.HTTP.Auth.From == "" {
		if _, err := b.Keys.SavedAt(ctx, secrets.Tracker(what.HTTP.Address)); err != nil {
			return nil, unkept(ctx, what, err)
		}
	}
	return &cards{board: b, what: what}, nil
}

// token is the one the section asks for, for the caller to clear.
func (b *Board) token(ctx context.Context, what external.Setup) ([]byte, error) {
	if from := what.HTTP.Auth.From; from != "" {
		return b.Lend(ctx, from, what.HTTP.Address, what.Account)
	}
	token, err := b.Keys.Read(ctx, secrets.Tracker(what.HTTP.Address))
	if err != nil {
		return nil, unkept(ctx, what, err)
	}
	return token, nil
}

// unkept says why there is no token. What the Keychain said goes nowhere.
func unkept(ctx context.Context, what external.Setup, err error) error {
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return fmt.Errorf("no token for %s is saved: save it in the settings of the project", what.HTTP.Address)
	case ctx.Err() != nil:
		return noTime(what.HTTP.Address)
	}
	return fmt.Errorf("the Keychain did not give the token for %s; it may be locked", what.HTTP.Address)
}

// These words are kept with a card for as long as they are true, so they name no moment.

func noTime(address string) error {
	return &external.TrackerError{Why: "there was no time left to ask " + address}
}

func tooOften(address string) *external.TrackerError {
	return &external.TrackerError{Why: address + " was asked too often: Reel leaves it alone for as long as it says, an hour at the most"}
}

// Lend is the token a program holds for the account at the address, for the caller to clear.
func (b *Board) Lend(ctx context.Context, program, address, account string) ([]byte, error) {
	holds, known := b.Programs[program]
	if !known {
		return nil, unknown(program)
	}
	token, err := holds.Token(ctx, address, account)
	if err != nil || holds.Whose == nil || account == "" {
		return token, err
	}
	login, err := holds.Whose(ctx, b, address, token)
	if err == nil && !strings.EqualFold(login, account) {
		err = Unsent(fmt.Sprintf("the token that %s holds for %s is not one of %s: sign in there as %s again", program, address, account, account))
	}
	if err != nil {
		clear(token)
		return nil, err
	}
	return token, nil
}

// Takes says why a section may not have the token it asks for. One that a person typed goes with what they allowed.
func (b *Board) Takes(what external.Setup) error {
	from := what.HTTP.Auth.From
	if from == "" {
		return nil
	}
	holds, known := b.Programs[from]
	if !known {
		return unknown(from)
	}
	return holds.Takes(what)
}

func unknown(program string) error {
	return fmt.Errorf("http.auth.from: Reel takes no token of a tracker from %q", program)
}

// Who is whose the token is.
func (b *Board) Who(ctx context.Context, what external.Setup, token []byte) (string, error) {
	if err := b.Takes(what); err != nil {
		return "", err
	}
	answer, _, err := b.Ask(ctx, what.HTTP.Address, what.HTTP.Auth, what.WhoRequest(), token)
	if err != nil {
		return "", err
	}
	// It is cut only once it is known not to hold the token.
	name, err := text(what, answer, what.WhoIn, token)
	return external.Shown(name), err
}

// Ask makes one request to the address in its turn, once, and gives an answer that is a yes. It is how a setup asks a
// tracker, so that it and the cards keep one distance and one rest. Its error is a TrackerError.
func (b *Board) Ask(ctx context.Context, address string, auth external.BoardAuth, request external.Request, token []byte) ([]byte, http.Header, error) {
	if err := b.wait(ctx, address, true); err != nil {
		return nil, nil, err
	}
	return b.ask(ctx, address, auth, request, token)
}

// Read is Ask with the answer read into into, for a setup.
func (b *Board) Read(ctx context.Context, address string, auth external.BoardAuth, request external.Request, token []byte, into any) (http.Header, error) {
	body, header, err := b.Ask(ctx, address, auth, request, token)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(body, into) != nil {
		return nil, Unusable("what " + address + " answered cannot be read")
	}
	// A token has no sign that JSON writes in another way, so it is found in whatever was read.
	if read, err := json.Marshal(into); err != nil || strings.Contains(string(read), string(token)) {
		return nil, Unusable(address + " gave the token back in its answer")
	}
	return header, nil
}

// Unsent is a request of a setup that was never made.
func Unsent(why string) error { return &external.TrackerError{Why: why} }

// Unusable is an answer that was a yes and says nothing Reel can go by.
func Unusable(why string) error {
	return &external.TrackerError{Why: why, Status: http.StatusOK, Left: true}
}

type cards struct {
	board *Board
	what  external.Setup
	// token serves the card of issue to the end of what is done with it. at is where it stands, empty until it was read.
	issue string
	at    external.Standing
	token []byte
}

// Column returns only when a move may go at once.
func (c *cards) Column(ctx context.Context, issue string) (string, error) {
	c.at = external.Standing{}
	request, err := c.what.ReadRequest(issue)
	if err != nil {
		return "", err
	}
	if c.issue != issue || len(c.token) == 0 {
		clear(c.token)
		c.issue, c.token = issue, nil
		if c.token, err = c.board.token(ctx, c.what); err != nil {
			return "", err
		}
	}
	answer, _, err := c.board.Ask(ctx, c.what.HTTP.Address, c.what.HTTP.Auth, request, c.token)
	if err != nil {
		return "", err
	}
	var at external.Standing
	column, err := text(c.what, answer, func(answer any) (_ string, err error) {
		at, err = c.what.Card(answer)
		return at.Column, err
	}, c.token)
	if err != nil {
		return "", err
	}
	c.at = at
	return column, c.board.wait(ctx, c.what.HTTP.Address, false)
}

// Move makes the request at once, whatever the tracker asked for since: it is written down already.
func (c *cards) Move(ctx context.Context, issue, column string) error {
	request, err := c.what.MoveRequest(issue, c.at, column)
	if err != nil {
		return err
	}
	if c.issue != issue || len(c.token) == 0 || c.what.Read.Item != "" && c.at.Item == "" || c.what.Read.ColumnID != "" && c.at.From == "" {
		return errors.New("the card was not read before it was to be moved")
	}
	// Whether the card went only a reading says, so the answer is not looked into.
	_, _, err = c.board.ask(ctx, c.what.HTTP.Address, c.what.HTTP.Auth, request, c.token)
	return err
}

func (c *cards) Close(context.Context) error {
	clear(c.token)
	c.token = nil
	return nil
}

func (b *Board) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

// wait returns when a request to the address may go, and with take keeps that turn for the caller. It refuses while
// the address is left alone.
func (b *Board) wait(ctx context.Context, address string, take bool) error {
	for {
		b.mu.Lock()
		now := b.clock()
		until, left := b.resting[address], b.free[address].Sub(now)
		if take && left <= 0 && !now.Before(until) {
			b.took(address, now)
		}
		b.mu.Unlock()
		if take && now.Before(until) {
			return tooOften(address)
		}
		if left <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return noTime(address)
		case <-time.After(left):
		}
	}
}

// took begins the distance to the next request. mu is held.
func (b *Board) took(address string, now time.Time) {
	if b.free == nil {
		b.free = map[string]time.Time{}
	}
	b.free[address] = now.Add(cmp.Or(b.pace, distance))
}

// rest leaves the address alone until then.
func (b *Board) rest(address string, until time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.resting == nil {
		b.resting = map[string]time.Time{}
	}
	b.resting[address] = until
}

// refusals are the types of an error that say for sure that nothing was done, as GitHub writes them into an answer of
// 200, with the status that says the same.
var refusals = map[string]int{"NOT_FOUND": http.StatusNotFound, "FORBIDDEN": http.StatusForbidden, noRight: http.StatusForbidden}

const noRight = "INSUFFICIENT_SCOPES"

// faults are the types of the errors an answer holds, "" for one that names none, and whether it speaks of a limit.
func faults(body []byte) (types []string, limit bool) {
	var whole struct {
		Message string
		Errors  []json.RawMessage
	}
	// What is of another kind stays empty.
	_ = json.Unmarshal(body, &whole)
	speaks := func(text string) bool {
		return strings.Contains(strings.ToLower(strings.ReplaceAll(text, "_", " ")), "rate limit")
	}
	limit = speaks(whole.Message)
	for _, raw := range whole.Errors {
		var one struct{ Type, Message string }
		_ = json.Unmarshal(raw, &one)
		types, limit = append(types, one.Type), limit || speaks(one.Type) || speaks(one.Message)
	}
	return types, limit
}

// ask makes one request and gives an answer that is a yes. Its error is a TrackerError.
func (b *Board) ask(ctx context.Context, address string, auth external.BoardAuth, request external.Request, token []byte) ([]byte, http.Header, error) {
	if err := secrets.CheckTracker(token); err != nil {
		return nil, nil, Unsent(fmt.Sprintf("the token for %s cannot be used: %s", address, err))
	}
	var body io.Reader
	if request.Body != nil {
		body = bytes.NewReader(request.Body)
	}
	req, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		return nil, nil, Unsent("the request to " + address + " cannot be made")
	}
	req.Header.Set(auth.Header, auth.Prefix+string(token))
	req.Header.Set("User-Agent", "reel")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	b.mu.Lock()
	b.took(address, b.clock())
	b.mu.Unlock()
	answer, left, err := once.Do(req, cmp.Or(b.bound, answerTime), longest+1)
	gave := func(why string) error { return &external.TrackerError{Why: why, Status: answer.Status, Left: left} }
	types, limit := faults(answer.Body)
	head := answer.Header
	limit = (answer.Status == http.StatusForbidden || len(types) > 0) && (limit || head.Get("Retry-After") != "" || head.Get("X-RateLimit-Remaining") == "0")
	switch {
	case answer.Status == http.StatusTooManyRequests || limit:
		// The head says it all, though the rest breaks off.
		b.rest(address, restUntil(head, b.clock()))
		return nil, nil, &external.TrackerError{Why: tooOften(address).Why, Status: http.StatusTooManyRequests, Left: left}
	case err != nil && !left:
		return nil, nil, gave("there is no connection to " + address)
	case errors.Is(err, context.DeadlineExceeded):
		return nil, nil, gave(address + " did not answer in time")
	case err != nil:
		return nil, nil, gave("there is no answer from " + address + ": the connection broke")
	}
	refused := &external.TrackerError{Status: answer.Status, Left: left}
	code := fmt.Sprintf("HTTP %d", answer.Status)
	if answer.Status >= 200 && answer.Status < 300 {
		if len(answer.Body) > longest {
			return nil, nil, gave(address + " gave an answer over 4 MB")
		}
		if len(types) == 0 {
			return answer.Body, head, nil
		}
		// One that Reel does not know leaves open what was done.
		if status, known := refusals[types[0]]; known && len(slices.Compact(types)) == 1 {
			refused.Status, refused.Right, code = status, types[0] == noRight, code+", "+types[0]
		}
	}
	why := ""
	switch status := refused.Status; {
	case status >= 200 && status < 300:
		why = "answered with an error"
	case status >= 300 && status < 400:
		why = "sends Reel to another address, where it does not go: write that one in http.address"
	case status == http.StatusUnauthorized && auth.From != "":
		why = "does not take the token that " + auth.From + " gave: sign in there again"
	case status == http.StatusUnauthorized:
		why = "does not take the token: save another one in the settings of the project"
	case refused.Right:
		why = "asks for a right that the token lacks: the settings of the project say how to add it"
	case status == http.StatusForbidden:
		why = "does not let the owner of the token do this"
	case status == http.StatusNotFound:
		why = "has nothing there, or does not show it to the owner of the token"
	default:
		why = "did not do what it was asked"
	}
	refused.Why = fmt.Sprintf("%s %s (%s)", address, why, code)
	return nil, nil, refused
}

// restUntil is when a tracker that was asked too often may be asked again.
func restUntil(header http.Header, now time.Time) time.Time {
	until := now
	if after := header.Get("Retry-After"); after != "" {
		if at, err := http.ParseTime(after); err == nil {
			until = at
		} else if n, err := strconv.ParseInt(after, 10, 64); err == nil {
			until = later(now, n)
		}
	} else if n, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil && strings.Trim(header.Get("X-RateLimit-Remaining"), "0") == "" {
		// Where some are left it is the time of another limit.
		// A count of seconds, or a moment in seconds or in milliseconds: no service says which.
		switch {
		case n > 1e11:
			until = time.UnixMilli(n)
		case n > 1e9:
			until = time.Unix(n, 0)
		default:
			until = later(now, n)
		}
	}
	switch {
	case !until.After(now):
		return now.Add(shortRest)
	case until.After(now.Add(longRest)):
		return now.Add(longRest)
	}
	return until
}

// later is so many seconds after now, without going past what a duration holds.
func later(now time.Time, seconds int64) time.Time {
	return now.Add(time.Duration(min(seconds, int64(longRest/time.Second)+1)) * time.Second)
}

// text is what stands at a place in the answer. A tracker that gives the token back would have it kept and shown.
func text(what external.Setup, body []byte, in func(any) (string, error), token []byte) (string, error) {
	var answer any
	if json.Unmarshal(body, &answer) != nil {
		return "", errors.New("what " + what.HTTP.Address + " answered cannot be read")
	}
	found, err := in(answer)
	switch {
	case err != nil:
		return "", fmt.Errorf("%s: %w", what.HTTP.Address, err)
	case strings.Contains(found, string(token)):
		return "", errors.New(what.HTTP.Address + " gave the token back in its answer")
	}
	return found, nil
}
