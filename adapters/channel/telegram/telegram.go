// Package telegram sends Reel's messages to the Bot API of Telegram. The token stands in the address of
// every request, so nothing net/http says is ever passed on: what goes out of here is Reel's own words
// and the description of Telegram's answer, with the token masked.
package telegram

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/fapost-reel/reel/domain/notices"
)

const (
	address = "https://api.telegram.org"
	// within is Jig's bound of one request.
	within = 10 * time.Second
	// answerLimit is well over the answer to one message, updatesLimit over a hundred updates.
	answerLimit, updatesLimit = 64 << 10, 1 << 20
	noForm                    = "the saved token has not the form of a bot token"
)

// Bot is the port notices.Telegram. Its zero value speaks to Telegram.
type Bot struct {
	// Set only by tests: the address in place of Telegram's, and how long an answer is waited for. No
	// setting, flag or variable changes the address: it is told the token.
	base  string
	bound time.Duration
}

var _ notices.Telegram = Bot{}

// reply is what every answer of the Bot API has.
type reply struct {
	OK          *bool           `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

// Send sends text to chat, once.
func (b Bot) Send(ctx context.Context, token []byte, chat, text string) notices.Ended {
	failed := func(why string) notices.Ended { return notices.Ended{Outcome: notices.Failed, Why: why} }
	unknown := func(why string) notices.Ended { return notices.Ended{Outcome: notices.Unknown, Why: why} }
	switch {
	case !notices.TokenOK(token):
		return failed(noForm)
	case !notices.ChatOK(chat):
		return failed("the chat is neither an id nor a name")
	case ctx.Err() != nil:
		return failed("Reel stopped before it was sent")
	}
	status, body, left, err := b.ask(ctx, token, "sendMessage", url.Values{"chat_id": {chat}, "text": {text}}, answerLimit)
	switch {
	case err != nil && !left:
		return failed("no connection to Telegram")
	case errors.Is(err, context.DeadlineExceeded):
		return unknown("Telegram did not answer in time")
	case err != nil && status < 400:
		return unknown("the connection broke before Telegram answered")
	}
	var said reply
	read := json.Unmarshal(body, &said) == nil && said.OK != nil
	refused := func() notices.Ended {
		why := notices.OneLine(said.Description, string(token))
		if why == "" {
			why = "HTTP " + strconv.Itoa(status)
		}
		return failed("Telegram refused it: " + why)
	}
	switch {
	case status == http.StatusOK && read && *said.OK:
		return notices.Ended{Outcome: notices.Sent}
	case status >= 400 && status < 500, status == http.StatusOK && read:
		return refused()
	case status == http.StatusOK:
		return unknown("the answer of Telegram cannot be read")
	}
	return unknown("Telegram answered HTTP " + strconv.Itoa(status))
}

// ask makes one request. left says that it may have reached Telegram. The error names no address: it is
// for errors.Is alone and must not be passed on.
func (b Bot) ask(ctx context.Context, token []byte, method string, form url.Values, limit int64) (status int, body []byte, left bool, err error) {
	bound, base := b.bound, b.base
	if bound <= 0 {
		bound = within
	}
	if base == "" {
		base = address
	}
	ctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	var wrote atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteHeaders: func() { wrote.Store(true) },
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	})
	verb, payload := http.MethodGet, io.Reader(nil)
	if form != nil {
		verb, payload = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, verb, base+"/bot"+string(token)+"/"+method, payload)
	if err != nil {
		return 0, nil, false, errors.New("telegram: the request cannot be made")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	// One connection for one request, and HTTP/1: nothing is then sent a second time by the transport.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives, transport.ForceAttemptHTTP2 = true, false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, wrote.Load(), bare(ctx)
	}
	defer res.Body.Close()
	body, err = io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return res.StatusCode, nil, true, bare(ctx)
	}
	return res.StatusCode, body, true, nil
}

// bare is a failed request without anything net/http said of it.
func bare(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("telegram: the request failed")
}

type chatOf struct {
	Chat *struct {
		ID       int64  `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		First    string `json:"first_name"`
		Last     string `json:"last_name"`
		Username string `json:"username"`
	} `json:"chat"`
}

// Chats lists who wrote to the bot. With no offset Telegram keeps every update for the next asking.
func (b Bot) Chats(ctx context.Context, token []byte) ([]notices.Chat, error) {
	if !notices.TokenOK(token) {
		return nil, errors.New(noForm)
	}
	status, body, _, err := b.ask(ctx, token, "getUpdates", nil, updatesLimit)
	if err != nil {
		return nil, errors.New("there is no answer from Telegram")
	}
	var said reply
	var updates []struct {
		Message *chatOf `json:"message"`
		Post    *chatOf `json:"channel_post"`
		Member  *chatOf `json:"my_chat_member"`
	}
	read := json.Unmarshal(body, &said) == nil && said.OK != nil
	if read && !*said.OK {
		return nil, fmt.Errorf("Telegram refused: %s", notices.OneLine(said.Description, string(token)))
	}
	if !read || status != http.StatusOK || json.Unmarshal(said.Result, &updates) != nil {
		return nil, fmt.Errorf("Telegram answered HTTP %d with what cannot be read", status)
	}
	var out []notices.Chat
	seen := map[int64]bool{}
	for _, u := range updates {
		for _, of := range []*chatOf{u.Message, u.Post, u.Member} {
			if of == nil || of.Chat == nil || seen[of.Chat.ID] {
				continue
			}
			c := of.Chat
			seen[c.ID] = true
			name, kind := c.Title, "group"
			switch c.Type {
			case "private":
				name, kind = strings.TrimSpace(c.First+" "+c.Last), "private chat"
			case "channel":
				kind = "channel"
			}
			if name == "" {
				name = c.Username
			}
			// What a stranger calls themself is text for a person to read and nothing else.
			out = append(out, notices.Chat{ID: strconv.FormatInt(c.ID, 10), Name: notices.Cut(notices.Plain(name), 60) + ", " + kind})
		}
	}
	return out, nil
}
