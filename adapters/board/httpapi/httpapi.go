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

// Board is the port external.Tracker. Keys holds the tokens, each under the address of its tracker.
type Board struct {
	Keys secrets.Store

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
	if _, err := b.Keys.SavedAt(ctx, secrets.Tracker(what.HTTP.Address)); err != nil {
		return nil, unkept(ctx, what, err)
	}
	return &cards{board: b, what: what}, nil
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
	return &external.TrackerError{Why: address + " was asked too often: Reel leaves it alone for as long as it says, an hour at the most (HTTP 429)"}
}

// Who is whose the token is.
func (b *Board) Who(ctx context.Context, what external.Setup, token []byte) (string, error) {
	answer, err := b.Ask(ctx, what.HTTP.Address, what.HTTP.Auth, what.WhoRequest(), token)
	if err != nil {
		return "", err
	}
	// It is cut only once it is known not to hold the token.
	name, err := text(what, answer, what.WhoIn, token)
	return external.Shown(name), err
}

// Ask makes one request to the address in its turn, once, and gives the body of an answer that is a yes. It is how a
// setup asks a tracker, so that it and the cards keep one distance and one rest. Its error is a TrackerError.
func (b *Board) Ask(ctx context.Context, address string, auth external.BoardAuth, request external.Request, token []byte) ([]byte, error) {
	if err := b.wait(ctx, address, true); err != nil {
		return nil, err
	}
	return b.ask(ctx, address, auth, request, token)
}

type cards struct {
	board *Board
	what  external.Setup
	// token serves the card of issue to the end of what is done with it.
	issue string
	token []byte
}

// Column returns only when a move may go at once.
func (c *cards) Column(ctx context.Context, issue string) (string, error) {
	request, err := c.what.ReadRequest(issue)
	if err != nil {
		return "", err
	}
	if c.issue != issue || len(c.token) == 0 {
		clear(c.token)
		c.issue, c.token = issue, nil
		if c.token, err = c.board.Keys.Read(ctx, secrets.Tracker(c.what.HTTP.Address)); err != nil {
			return "", unkept(ctx, c.what, err)
		}
	}
	answer, err := c.board.Ask(ctx, c.what.HTTP.Address, c.what.HTTP.Auth, request, c.token)
	if err != nil {
		return "", err
	}
	column, err := text(c.what, answer, c.what.Place.In, c.token)
	if err != nil {
		return "", err
	}
	return column, c.board.wait(ctx, c.what.HTTP.Address, false)
}

// Move makes the request at once, whatever the tracker asked for since: it is written down already.
func (c *cards) Move(ctx context.Context, issue, column string) error {
	request, err := c.what.MoveRequest(issue, column)
	if err != nil {
		return err
	}
	if c.issue != issue || len(c.token) == 0 {
		return errors.New("the card was not read before it was to be moved")
	}
	// Whether the card went only a reading says, so the answer is not looked into.
	_, err = c.board.ask(ctx, c.what.HTTP.Address, c.what.HTTP.Auth, request, c.token)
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

// ask makes one request and gives the body of an answer that is a yes. Its error is a TrackerError.
func (b *Board) ask(ctx context.Context, address string, auth external.BoardAuth, request external.Request, token []byte) ([]byte, error) {
	unsent := func(why string) error { return &external.TrackerError{Why: why} }
	if err := secrets.CheckTracker(token); err != nil {
		return nil, unsent(fmt.Sprintf("the token for %s cannot be used: %s", address, err))
	}
	var body io.Reader
	if request.Body != nil {
		body = bytes.NewReader(request.Body)
	}
	req, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		return nil, unsent("the request to " + address + " cannot be made")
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
	switch {
	case answer.Status == http.StatusTooManyRequests:
		// The head says it all, though the rest breaks off.
		b.rest(address, restUntil(answer.Header, b.clock()))
		return nil, gave(tooOften(address).Why)
	case err != nil && !left:
		return nil, gave("there is no connection to " + address)
	case errors.Is(err, context.DeadlineExceeded):
		return nil, gave(address + " did not answer in time")
	case err != nil:
		return nil, gave("there is no answer from " + address + ": the connection broke")
	}
	why := ""
	switch status := answer.Status; {
	case status >= 200 && status < 300:
		if len(answer.Body) > longest {
			return nil, gave(address + " gave an answer over 4 MB")
		}
		return answer.Body, nil
	case status >= 300 && status < 400:
		why = "sends Reel to another address, where it does not go: write that one in http.address"
	case status == http.StatusUnauthorized:
		why = "does not take the token: save another one in the settings of the project"
	case status == http.StatusForbidden:
		why = "does not let the owner of the token do this"
	case status == http.StatusNotFound:
		why = "has nothing there, or does not show it to the owner of the token"
	default:
		why = "did not do what it was asked"
	}
	return nil, gave(fmt.Sprintf("%s %s (HTTP %d)", address, why, answer.Status))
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
	} else if n, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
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
