package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/external"
)

// token is made up and put together, so that no scanner takes this file for holding one.
var token = "xox" + "p-1234567890-" + strings.Repeat("aB3", 7)

var ctx = context.Background()

const (
	mine = `{"ok":true,"url":"https://acme.slack.com/","team":"Acme","user":"olena","team_id":"T1","user_id":"U1"}`
	info = `{"ok":true,"channel":{"id":"C1","name":"backend","is_member":true}}`
)

var place = external.ChannelPlace{
	ChannelPerson: external.ChannelPerson{Workspace: "T1", Team: "Acme", Person: "U1", As: "olena"},
	Channel:       "C1", Name: "backend", Link: "https://acme.slack.com/archives/C1",
}

// server stands for Slack, with an answer for each method. No test but the live one reaches the real one.
func server(t *testing.T, methods map[string]http.HandlerFunc) Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || strings.Contains(r.URL.String(), "xoxp") {
			t.Errorf("%s with %q", r.URL, r.Header.Get("Authorization"))
		}
		handle := methods[strings.TrimPrefix(r.URL.Path, "/")]
		if handle == nil {
			t.Errorf("asked %s", r.URL)
			return
		}
		handle(w, r)
	}))
	t.Cleanup(s.Close)
	return Client{base: s.URL, bound: 5 * time.Second}
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func refusal(name string) string { return `{"ok":false,"error":"` + name + `"}` }

// hangs reads the request and never answers.
func hangs(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	select {
	case <-r.Context().Done():
	case <-time.After(3 * time.Second):
	}
}

// breaks reads the request and drops the connection.
func breaks(w http.ResponseWriter, r *http.Request) {
	_, _ = io.ReadAll(r.Body)
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		_ = conn.Close()
	}
}

// AC-02: the text goes letter for letter, and tells nobody by name.
func TestOneMessageIsOneRequest(t *testing.T) {
	var got map[string]any
	calls := 0
	c := server(t, map[string]http.HandlerFunc{"chat.postMessage": func(w http.ResponseWriter, r *http.Request) {
		calls++
		got = nil
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || r.Method != http.MethodPost {
			t.Errorf("%s: %v", r.Method, err)
		}
		_, _ = io.WriteString(w, `{"ok":true,"channel":"C1","ts":"1355517523.000005"}`)
	}})
	text := "*a* <!channel> <@U2> @here & https://x.example/1"
	want := map[string]any{"channel": "C1", "text": "*a* &lt;!channel&gt; &lt;@U2&gt; @here &amp; https://x.example/1",
		"mrkdwn": false, "unfurl_links": false, "unfurl_media": false}
	end := c.Send(ctx, []byte(token), place, "", text)
	if end != (external.MessageEnd{State: external.MessageSent, ID: "1355517523.000005", Link: "https://acme.slack.com/archives/C1/p1355517523000005"}) || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nsent %v", end, got)
	}
	end = c.Send(ctx, []byte(token), place, "1355517000.000001", text)
	want["thread_ts"] = "1355517000.000001"
	if end.Link != "https://acme.slack.com/archives/C1/p1355517523000005?thread_ts=1355517000.000001&cid=C1" || !reflect.DeepEqual(got, want) || calls != 2 {
		t.Errorf("%+v\nsent %v in %d calls", end, got, calls)
	}
}

// AC-05, AC-08: a refusal is one only where Slack certainly did nothing; one request in any case, the token in no
// word of it.
func TestWhatBecameOfAMessage(t *testing.T) {
	for name, c := range map[string]struct {
		handle http.HandlerFunc
		state  string
		why    string
	}{
		"not in it":            {answer(200, refusal("not_in_channel")), external.MessageFailed, "join"},
		"archived":             {answer(200, refusal("is_archived")), external.MessageFailed, "archived"},
		"a dead token":         {answer(200, refusal("token_revoked")), external.MessageFailed, "This Mac"},
		"a right is missing":   {answer(200, refusal("missing_scope")), external.MessageFailed, "right"},
		"read only":            {answer(200, refusal("restricted_action_read_only_channel")), external.MessageFailed, "restricted_action_read_only_channel"},
		"too many":             {answer(429, refusal("ratelimited")), external.MessageFailed, "ratelimited"},
		"too many, in no JSON": {answer(429, "slow down"), external.MessageFailed, "ratelimited"},
		"a fault inside":       {answer(200, refusal("internal_error")), external.MessageUnknown, "internal_error"},
		"a fatal one":          {answer(200, refusal("fatal_error")), external.MessageUnknown, "fatal_error"},
		"a new error":          {answer(200, refusal("something_new")), external.MessageUnknown, "something_new"},
		"an error with a text": {answer(200, refusal("bad "+token)), external.MessageUnknown, ""},
		"no number":            {answer(200, `{"ok":true}`), external.MessageUnknown, ""},
		"a server fault":       {answer(503, token), external.MessageUnknown, "503"},
		"no JSON":              {answer(200, token), external.MessageUnknown, ""},
		"not found":            {answer(404, token), external.MessageUnknown, "404"},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		}, external.MessageUnknown, ""},
		"silent":     {hangs, external.MessageUnknown, "in time"},
		"breaks off": {breaks, external.MessageUnknown, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int64
			client := server(t, map[string]http.HandlerFunc{"chat.postMessage": func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				c.handle(w, r)
			}})
			client.bound = 500 * time.Millisecond
			end := client.Send(ctx, []byte(token), place, "", "hello")
			if end.State != c.state || !strings.Contains(end.Why, c.why) || end.Why == "" || end.ID != "" || calls.Load() != 1 {
				t.Errorf("%+v in %d calls", end, calls.Load())
			}
			if strings.Contains(end.Why, "xoxp") || strings.Contains(end.Why, "http://") {
				t.Errorf("the reason: %q", end.Why)
			}
		})
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	_ = l.Close()
	if end := (Client{base: closed}).Send(ctx, []byte(token), place, "", "hello"); end.State != external.MessageFailed || strings.Contains(end.Why, "http") {
		t.Errorf("nobody listens: %+v", end)
	}
	if end := server(t, nil).Send(ctx, []byte("xoxp-a\r\nX: y"), place, "", "hello"); end.State != external.MessageFailed || strings.Contains(end.Why, "xoxp-a") {
		t.Errorf("no token: %+v", end)
	}
}

// AC-07: whose channel it is and who reads it.
func TestTheChannelAsItsOwnerSeesIt(t *testing.T) {
	look := func(who, channel http.HandlerFunc) (external.ChannelPlace, time.Time, error) {
		return server(t, map[string]http.HandlerFunc{"auth.test": who, "conversations.info": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("channel") != "C1" {
				t.Errorf("asked %s", r.URL)
			}
			// The clock of Slack is not that of the Mac.
			w.Header().Set("Date", "Tue, 01 Dec 2026 10:00:00 GMT")
			channel(w, r)
		}}).Place(ctx, []byte(token), "C1")
	}
	got, at, err := look(answer(200, mine), answer(200, info))
	if err != nil || got != place || !at.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v at %v: %v", got, at, err)
	}
	for field, want := range map[string]func(*external.ChannelPlace){
		"is_private":            func(p *external.ChannelPlace) { p.Private = true },
		"is_ext_shared":         func(p *external.ChannelPlace) { p.Shared = true },
		"is_pending_ext_shared": func(p *external.ChannelPlace) { p.Shared = true },
		"is_org_shared":         func(*external.ChannelPlace) {},
	} {
		wanted := place
		want(&wanted)
		if got, _, err := look(answer(200, mine), answer(200, strings.Replace(info, `"id"`, `"`+field+`":true,"id"`, 1))); err != nil || got != wanted {
			t.Errorf("%s: %+v, %v", field, got, err)
		}
	}
	for name, c := range map[string]struct {
		who, channel http.HandlerFunc
		lasts        bool
		why          string
	}{
		"archived":     {answer(200, mine), answer(200, strings.Replace(info, `"id"`, `"is_archived":true,"id"`, 1)), true, "archived"},
		"not in it":    {answer(200, mine), answer(200, strings.Replace(info, "true}", "false}", 1)), true, "join"},
		"unknown":      {answer(200, mine), answer(200, refusal("channel_not_found")), true, "no such channel"},
		"another one":  {answer(200, mine), answer(200, strings.Replace(info, "C1", "C2", 1)), false, "cannot be read"},
		"dead token":   {answer(200, refusal("invalid_auth")), nil, true, "does not take the token: copy it"},
		"a bot's":      {answer(200, strings.Replace(mine, `"user"`, `"bot_id":"B1","user"`, 1)), nil, true, "bot"},
		"an odd place": {answer(200, strings.Replace(mine, "https://acme.slack.com/", "javascript:alert(1)", 1)), nil, false, "cannot be read"},
		"too many":     {answer(429, ""), nil, false, "ratelimited"},
		"a fault":      {answer(500, ""), nil, false, "500"},
		"their fault":  {answer(200, refusal("internal_error")), nil, false, "internal_error"},
		"no answer":    {breaks, nil, false, "no answer"},
	} {
		_, _, err := look(c.who, c.channel)
		var fault external.ChannelFault
		if !errors.As(err, &fault) || fault.Lasts != c.lasts || !strings.Contains(fault.Why, c.why) || strings.Contains(err.Error(), "xoxp") {
			t.Errorf("%s: %+v", name, err)
		}
	}
}

// AC-05, AC-06: what is read of the channel or of a thread, and no word of a colleague.
func TestReadingAChannel(t *testing.T) {
	var asked []string
	list := `{"ok":true,"messages":[
		{"ts":"1355517523.000005","user":"U1","text":"a &lt;b&gt; &amp; <https://x.example/1> <http://go.dev|go.dev> :pray:","reactions":[{"name":"eyes","count":2,"users":["U2"]}]},
		{"ts":"1355517524.000000","user":"U2","text":"a word of a colleague"},
		{"ts":"1355517525.000000","bot_id":"B1","text":"a word of a bot"}]}`
	record := func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String())
		_, _ = io.WriteString(w, list)
	}
	c := server(t, map[string]http.HandlerFunc{"conversations.history": record, "conversations.replies": record})
	from := time.Unix(1355517500, 7000)
	got, _, err := c.Read(ctx, []byte(token), place, "", from, from.Add(time.Minute))
	if err != nil || len(got) != 3 || got[0].Text != "a <b> & https://x.example/1 go.dev :pray:" || got[0].Link != place.Link+"/p1355517523000005" ||
		!got[0].At.Equal(time.Unix(1355517523, 5000)) || !reflect.DeepEqual(got[0].Reactions, []external.Reaction{{Name: "eyes", Count: 2}}) {
		t.Fatalf("%+v, %v", got, err)
	}
	if said := fmt.Sprintf("%+v", got); strings.Contains(said, "a word") {
		t.Errorf("a text of somebody else: %s", said)
	}
	if _, _, err := c.Read(ctx, []byte(token), place, "1355517000.000001", time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/conversations.history?channel=C1&latest=1355517560.000007&limit=200&oldest=1355517500.000007",
		"/conversations.replies?channel=C1&limit=200&ts=1355517000.000001",
	}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q", asked)
	}
	for body, lasts := range map[string]bool{refusal("thread_not_found"): true, refusal("missing_scope"): true, refusal("fatal_error"): false, "{}": false} {
		_, _, err := server(t, map[string]http.HandlerFunc{"conversations.replies": answer(200, body)}).Read(ctx, []byte(token), place, "1.1", time.Time{}, time.Time{})
		var fault external.ChannelFault
		if !errors.As(err, &fault) || fault.Lasts != lasts || fault.Why == "" {
			t.Errorf("%s: %+v", body, err)
		}
	}
}

// Of somebody else's message only the addresses leave the adapter, and only where it names the owner of the token.
func TestAMessageThatNamesThePerson(t *testing.T) {
	list := `{"ok":true,"has_more":true,"messages":[
		{"ts":"1355517530.000000","user":"U2","text":"<@U1> a word: <https://github.com/o/r/pull/7?a=1&amp;b=2|the parser> and <https://github.com/o/r/pull/8>, <mailto:a@b.c|a@b.c>"},
		{"ts":"1355517529.000000","user":"U2","text":"<@U1|olena> a word <https://github.com/o/r/pull/9>"},
		{"ts":"1355517528.000000","user":"U2","text":"<@U11> a word <https://github.com/o/r/pull/10>"},
		{"ts":"1355517527.000000","user":"U2","text":"<!here> <!channel> <!subteam^S1|@team> a word <https://github.com/o/r/pull/11>"},
		{"ts":"1355517526.000000","user":"U2","text":"&lt;@U1&gt; a word <https://github.com/o/r/pull/12>"},
		{"ts":"1355517525.000000","user":"U2","text":"<@U1> a word"},
		{"ts":"1355517524.000000","bot_id":"B1","text":"<@U1> a word <https://github.com/o/r/pull/13>"},
		{"ts":"1355517523.000000","user":"U1","text":"<@U1> mine <https://github.com/o/r/pull/14>"}]}`
	c := server(t, map[string]http.HandlerFunc{"conversations.history": answer(200, list), "conversations.replies": answer(200, list)})
	got, more, err := c.Read(ctx, []byte(token), place, "", time.Time{}, time.Time{})
	if err != nil || !more || len(got) != 8 {
		t.Fatalf("%+v, %v %v", got, more, err)
	}
	asks := map[int][]string{0: {"https://github.com/o/r/pull/7?a=1&b=2", "https://github.com/o/r/pull/8"}, 1: {"https://github.com/o/r/pull/9"}, 6: {"https://github.com/o/r/pull/13"}}
	for i, m := range got {
		if !reflect.DeepEqual(m.Asks, asks[i]) {
			t.Errorf("message %d asks %q", i, m.Asks)
		}
		if (m.Link != "") != (asks[i] != nil || m.Person == "U1") {
			t.Errorf("message %d has the address %q", i, m.Link)
		}
	}
	if said := fmt.Sprintf("%+v", got); strings.Contains(said, "a word") || strings.Contains(said, "parser") {
		t.Errorf("a text of somebody else: %s", said)
	}
	// The thread of a request is read for its answers alone.
	if got, more, err := c.Read(ctx, []byte(token), place, "1355517000.000001", time.Time{}, time.Time{}); err != nil || !more || got[0].Asks != nil || got[0].Link != "" {
		t.Errorf("%+v, %v %v", got, more, err)
	}
}
