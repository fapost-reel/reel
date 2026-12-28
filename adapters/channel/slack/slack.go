// Package slack speaks to the Web API of Slack as a person, by their own token. The token stands in a header alone,
// and nothing net/http or an answer says is passed on but the name of an error.
package slack

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/channel/once"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	address = "https://slack.com/api"
	within  = 10 * time.Second
	// answerLimit is well over the answer about one thing, listLimit over a page of messages.
	answerLimit, listLimit = 256 << 10, 8 << 20
	// page is how many messages one look reads.
	// shortcut: more replies than these are not counted, until a request gets so many.
	page = 200
	// nameWidth is how much of a name is kept, in letters.
	nameWidth = 80
	unread    = "what Slack answered cannot be read"
)

// Client is the port external.Channel. Its zero value speaks to Slack.
type Client struct {
	// Set only by tests: the address in place of Slack's, and how long an answer is waited for. No setting, flag or
	// variable changes the address: it is told the token.
	base  string
	bound time.Duration
}

var _ external.Channel = Client{}

// certain are the errors after which Slack has posted nothing: it names them before it takes the message. Any other,
// one it names later too, leaves that open.
var certain = []string{
	"channel_not_found", "not_in_channel", "is_archived", "msg_too_long", "no_text", "message_limit_exceeded",
	"restricted_action", "restricted_action_read_only_channel", "restricted_action_thread_only_channel",
	"restricted_action_non_threadable_channel", "restricted_action_thread_locked", "cannot_reply_to_message", "thread_not_found",
	"ratelimited", "rate_limited",
	"not_authed", "invalid_auth", "account_inactive", "token_revoked", "token_expired", "no_permission", "missing_scope",
	"not_allowed_token_type", "access_denied", "team_access_not_granted", "enterprise_is_restricted", "org_login_required",
	"ekm_access_denied", "invalid_arguments", "two_factor_setup_required",
}

// passing are the errors of a reading that go by themselves.
var passing = []string{"ratelimited", "rate_limited", "accesslimited", "internal_error", "fatal_error", "service_unavailable", "request_timeout", "team_added_to_org"}

const deadToken = "Slack does not take the token: copy it from your Slack app once more and save it on the page This Mac"

// words are what the errors a person can do something about mean.
var words = map[string]string{
	"not_in_channel":    "you are not in the channel: join it in Slack",
	"channel_not_found": "Slack knows no such channel, or you may not see it",
	"is_archived":       "the channel is archived",
	"missing_scope":     "the Slack app lacks a right: give it those the page This Mac lists and install it anew",
	"thread_not_found":  "the request is not in the channel any more",
	"not_authed":        deadToken, "invalid_auth": deadToken, "account_inactive": deadToken, "token_revoked": deadToken, "token_expired": deadToken,
}

var errorName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,60}$`)

// failure is an answer that is no yes: the name of the error where Slack gave one.
type failure struct {
	name, why string
}

func (f *failure) fault() error {
	return external.ChannelFault{Why: f.why, Lasts: f.name != "" && !slices.Contains(passing, f.name)}
}

func fault(why string) error { return external.ChannelFault{Why: why} }

// call makes one request and reads the answer into out. left says that the request may have arrived.
func (c Client) call(ctx context.Context, token []byte, method string, query url.Values, body, out any) (header http.Header, left bool, failed *failure) {
	if err := secrets.CheckSlack(token); err != nil {
		return nil, false, &failure{name: "invalid_auth", why: "the saved token cannot be used: " + err.Error()}
	}
	if ctx.Err() != nil {
		return nil, false, &failure{why: "Reel stopped before Slack was asked"}
	}
	verb, payload, limit := http.MethodGet, io.Reader(nil), int64(listLimit)
	if body != nil {
		content, err := json.Marshal(body)
		if err != nil {
			return nil, false, &failure{why: "the request cannot be written"}
		}
		verb, payload, limit = http.MethodPost, bytes.NewReader(content), answerLimit
	}
	req, err := http.NewRequestWithContext(ctx, verb, cmp.Or(c.base, address)+"/"+method, payload)
	if err != nil {
		return nil, false, &failure{why: "the request cannot be made"}
	}
	req.URL.RawQuery = query.Encode()
	req.Header.Set("Authorization", "Bearer "+string(token))
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	answer, left, err := once.Do(req, cmp.Or(c.bound, within), limit)
	switch {
	case err != nil && !left:
		return nil, false, &failure{why: "no connection to Slack"}
	case errors.Is(err, context.DeadlineExceeded):
		return nil, true, &failure{why: "Slack did not answer in time"}
	case err != nil:
		return nil, true, &failure{why: "there is no answer from Slack: the connection broke"}
	}
	var said struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	read := json.Unmarshal(answer.Body, &said) == nil && said.OK != nil
	switch {
	case answer.Status == http.StatusTooManyRequests:
		said.Error = "ratelimited"
	case answer.Status != http.StatusOK:
		return nil, true, &failure{why: "Slack answered HTTP " + strconv.Itoa(answer.Status)}
	case !read || !*said.OK && !errorName.MatchString(said.Error):
		return nil, true, &failure{why: unread}
	case *said.OK:
		if json.Unmarshal(answer.Body, out) != nil {
			return nil, true, &failure{why: unread}
		}
		return answer.Header, true, nil
	}
	return nil, true, &failure{name: said.Error, why: cmp.Or(words[said.Error], "Slack refused it: "+said.Error)}
}

// name is what somebody called a thing, as it may be shown and kept.
func name(text string) string { return notices.Cut(notices.Plain(text), nameWidth) }

// who is whose the token is, and the address of their workspace.
func (c Client) who(ctx context.Context, token []byte) (p external.ChannelPerson, home string, err error) {
	var said struct {
		URL    string `json:"url"`
		Team   string `json:"team"`
		User   string `json:"user"`
		TeamID string `json:"team_id"`
		UserID string `json:"user_id"`
		BotID  string `json:"bot_id"`
	}
	if _, _, failed := c.call(ctx, token, "auth.test", nil, struct{}{}, &said); failed != nil {
		return p, "", failed.fault()
	}
	if said.BotID != "" {
		return p, "", external.ChannelFault{Why: "this is the token of a bot, not of a person", Lasts: true}
	}
	// The page links to it.
	at, err := url.Parse(said.URL)
	if err != nil || at.Scheme != "https" || !strings.HasSuffix(at.Host, ".slack.com") || said.TeamID == "" || said.UserID == "" {
		return p, "", fault(unread)
	}
	return external.ChannelPerson{Workspace: said.TeamID, Team: name(said.Team), Person: said.UserID, As: name(said.User)}, "https://" + at.Host, nil
}

// Who is whose the token is.
func (c Client) Who(ctx context.Context, token []byte) (external.ChannelPerson, error) {
	p, _, err := c.who(ctx, token)
	return p, err
}

// Place is the channel as the owner of the token sees it, and Slack's time.
func (c Client) Place(ctx context.Context, token []byte, channel string) (p external.ChannelPlace, at time.Time, err error) {
	person, home, err := c.who(ctx, token)
	if err != nil {
		return p, at, err
	}
	var said struct {
		Channel struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Private  bool   `json:"is_private"`
			Archived bool   `json:"is_archived"`
			Shared   bool   `json:"is_ext_shared"`
			Pending  bool   `json:"is_pending_ext_shared"`
			// Member is nil where Slack does not say; it refuses the message then.
			Member *bool `json:"is_member"`
		} `json:"channel"`
	}
	header, _, failed := c.call(ctx, token, "conversations.info", url.Values{"channel": {channel}}, nil, &said)
	if failed != nil {
		return p, at, failed.fault()
	}
	is := said.Channel
	at, err = http.ParseTime(header.Get("Date"))
	switch {
	case err != nil || is.ID != channel:
		return p, at, fault(unread)
	case is.Archived:
		return p, at, (&failure{name: "is_archived", why: words["is_archived"]}).fault()
	case is.Member != nil && !*is.Member:
		return p, at, (&failure{name: "not_in_channel", why: words["not_in_channel"]}).fault()
	}
	return external.ChannelPlace{ChannelPerson: person, Channel: channel, Name: name(is.Name), Link: home + "/archives/" + channel,
		Private: is.Private, Shared: is.Shared || is.Pending}, at, nil
}

// message is what chat.postMessage is given. Slack reads "&", "<" and ">" as its own signs even in plain text.
type message struct {
	Channel     string `json:"channel"`
	Text        string `json:"text"`
	Thread      string `json:"thread_ts,omitempty"`
	Markup      bool   `json:"mrkdwn"`
	UnfurlLinks bool   `json:"unfurl_links"`
	UnfurlMedia bool   `json:"unfurl_media"`
}

var (
	plain  = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	unmark = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
	// link is an address as Slack gives it back, with what stood in the text after "|" where that was no address.
	link = regexp.MustCompile(`<([^<>|@#!][^<>|]*)(?:\|([^<>]*))?>`)
	// number is the id of a message, which is its time too.
	number = regexp.MustCompile(`^(\d{1,12})\.(\d{6})$`)
)

// Send sends one message, once.
func (c Client) Send(ctx context.Context, token []byte, to external.ChannelPlace, thread, text string) external.MessageEnd {
	var said struct {
		TS string `json:"ts"`
	}
	_, left, failed := c.call(ctx, token, "chat.postMessage", nil, message{Channel: to.Channel, Text: plain.Replace(text), Thread: thread}, &said)
	switch {
	case failed != nil && (!left || slices.Contains(certain, failed.name)):
		return external.MessageEnd{State: external.MessageFailed, Why: failed.why}
	case failed != nil:
		return external.MessageEnd{State: external.MessageUnknown, Why: failed.why}
	case !number.MatchString(said.TS):
		return external.MessageEnd{State: external.MessageUnknown, Why: unread}
	}
	return external.MessageEnd{State: external.MessageSent, ID: said.TS, Link: linkOf(to, thread, said.TS)}
}

func linkOf(at external.ChannelPlace, thread, id string) string {
	out := at.Link + "/p" + strings.ReplaceAll(id, ".", "")
	if thread != "" && thread != id {
		out += "?thread_ts=" + thread + "&cid=" + at.Channel
	}
	return out
}

func stamp(at time.Time) string {
	return fmt.Sprintf("%d.%06d", at.Unix(), at.Nanosecond()/int(time.Microsecond))
}

// Read reads the last messages between the two times, one page of them. Of a message by somebody else it gives no
// word: of one in the channel that names the owner of the token as a person, where it stands and the addresses in it.
// shortcut: a name in a thread or one written in later is not seen, until people miss requests by it.
func (c Client) Read(ctx context.Context, token []byte, from external.ChannelPlace, thread string, after, before time.Time) (out []external.ChannelMessage, more bool, err error) {
	method, query := "conversations.history", url.Values{"channel": {from.Channel}, "limit": {strconv.Itoa(page)}}
	if thread != "" {
		method = "conversations.replies"
		query.Set("ts", thread)
	}
	for bound, at := range map[string]time.Time{"oldest": after, "latest": before} {
		if !at.IsZero() {
			query.Set(bound, stamp(at))
		}
	}
	var said struct {
		More     bool `json:"has_more"`
		Messages []struct {
			TS        string              `json:"ts"`
			User      string              `json:"user"`
			Text      string              `json:"text"`
			Reactions []external.Reaction `json:"reactions"`
		} `json:"messages"`
	}
	if _, _, failed := c.call(ctx, token, method, query, nil, &said); failed != nil {
		return nil, false, failed.fault()
	}
	for _, m := range said.Messages {
		at := number.FindStringSubmatch(m.TS)
		if at == nil {
			return nil, false, fault(unread)
		}
		seconds, _ := strconv.ParseInt(at[1], 10, 64)
		micros, _ := strconv.ParseInt(at[2], 10, 64)
		one := external.ChannelMessage{ID: m.TS, Person: m.User, At: time.Unix(seconds, micros*int64(time.Microsecond)).UTC(), Reactions: m.Reactions}
		if m.User == from.Person {
			one.Link, one.Text = linkOf(from, thread, m.TS), unmark.Replace(link.ReplaceAllStringFunc(m.Text, func(s string) string {
				part := link.FindStringSubmatch(s)
				return cmp.Or(part[2], part[1])
			}))
		} else if thread == "" && (strings.Contains(m.Text, "<@"+from.Person+">") || strings.Contains(m.Text, "<@"+from.Person+"|")) {
			for _, part := range link.FindAllStringSubmatch(m.Text, -1) {
				if at := unmark.Replace(part[1]); strings.HasPrefix(at, "https://") {
					one.Asks, one.Link = append(one.Asks, at), linkOf(from, "", m.TS)
				}
			}
		}
		out = append(out, one)
	}
	return out, said.More, nil
}
