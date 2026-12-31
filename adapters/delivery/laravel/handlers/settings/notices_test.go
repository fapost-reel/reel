package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

// botToken is made up and put together, so that no scanner takes this file for holding one.
var botToken = "123456789" + ":" + strings.Repeat("aB3_-", 7)

// sender stands for Telegram, the desktop and what holds the bot's token.
type sender struct {
	mu    sync.Mutex
	token []byte
	sent  []string
	shown int
	// asked counts the questions to the Keychain of when the token was saved.
	asked int
	// kept fails every change of the Keychain, send every send.
	kept error
	send string
	// shows lets macOS take a notification; by default it refuses.
	shows bool
}

func (s *sender) Send(_ context.Context, _ []byte, chat, text string) notices.Ended {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, chat+"|"+text)
	if s.send != "" {
		return notices.Ended{Outcome: notices.Failed, Why: s.send}
	}
	return notices.Ended{Outcome: notices.Sent}
}

func (s *sender) Chats(context.Context, []byte) ([]notices.Chat, error) {
	return []notices.Chat{{ID: "7", Name: "Ada, private chat"}}, nil
}

func (s *sender) Show(context.Context, notices.Alert) notices.Ended {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shown++
	if s.shows {
		return notices.Ended{Outcome: notices.Sent}
	}
	return notices.Ended{Outcome: notices.Failed, Why: "macOS does not allow it"}
}

func (s *sender) Read(context.Context, secrets.Name) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == nil {
		return nil, secrets.ErrMissing
	}
	return slices.Clone(s.token), nil
}

func (s *sender) SavedAt(_ context.Context, name secrets.Name) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == secrets.TelegramBot {
		s.asked++
	}
	if s.token == nil {
		return time.Time{}, secrets.ErrMissing
	}
	return time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), nil
}

func (s *sender) Save(_ context.Context, _ secrets.Name, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == nil {
		s.token = slices.Clone(value)
	}
	return s.kept
}

func (s *sender) Remove(context.Context, secrets.Name) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == nil {
		s.token = nil
	}
	return s.kept
}

type sending struct {
	Reason                 string
	Mac, Autopilot, Manual bool
	// Bot is a prop of its own: the only one that asks the Keychain.
	Bot struct {
		State, Reason string
		Saved         *time.Time
	} `json:"-"`
	Chat              struct{ ID, Name string }
	Telegram, Desktop *struct {
		State, Reason, Where string
		At                   time.Time
	}
}

// page is This Mac served with a sender.
type page struct {
	*reeltest.Env
	s       *sender
	written *log
	at      string
}

func thisMac(t *testing.T) *page {
	t.Helper()
	e, s, written := reeltest.New(t), &sender{}, &log{}
	d := e.Deps()
	d.Log = slog.New(slog.NewTextHandler(io.MultiWriter(written, t.Output()), nil))
	d.Tokens = s
	d.Messages = &lead.Leader{Engine: e.Engine, Telegram: s, Desktop: s, Keys: s, Keeper: s, Page: "http://reel.localhost:1"}
	e.Serve(d)
	e.CookiesFit()
	return &page{Env: e, s: s, written: written, at: "/projects/" + e.Project.ID + "/machine"}
}

func (p *page) now() (got sending) {
	p.Helper()
	page := p.Get(p.at)
	page.Prop(p.T, "notices", &got)
	page.Prop(p.T, "bot", &got.Bot)
	return got
}

func (p *page) post(path, body string) reeltest.Page {
	p.Helper()
	return p.Post(p.at, path, body)
}

// refusal is what stands under a field after a request.
func underField(p *page, got reeltest.Page, field string) string {
	p.Helper()
	errs := map[string]string{}
	if raw, ok := got.Props["errors"]; ok {
		p.Must(json.Unmarshal(raw, &errs))
	}
	return errs[field]
}

// AC-03; Jig: autopilot-run 268: the token is in no prop, answer or log, saved or refused. The cookie has a test of its own below.
func TestTheTokenTypedIntoThePageComesBackNowhere(t *testing.T) {
	p := thisMac(t)
	bad := botToken + " and more"
	for _, c := range []struct {
		body string
		kept error
		want string
	}{
		{`{"password":"` + bad + `"}`, nil, "form of a bot token"},
		{`{"password":"` + botToken + `"}`, errors.New("keychain: security did not answer: " + botToken), "Not saved"},
		{`{"password":"` + botToken + `"}`, nil, ""},
	} {
		p.s.kept = c.kept
		got := p.post("/machine/telegram/token", c.body)
		if said := underField(p, got, "telegram_token"); c.want == "" && said != "" || !strings.Contains(said, c.want) {
			t.Errorf("%q, want %q", said, c.want)
		}
		after := p.Get(p.at)
		props, err := json.Marshal([]any{got.Props, after.Props})
		p.Must(err)
		for what, text := range map[string]string{"the answer": got.HTML + after.HTML, "a prop": string(props), "the log": p.written.String()} {
			if strings.Contains(text, strings.Repeat("aB3_-", 7)) {
				t.Errorf("%s has the token", what)
			}
		}
		// Half saved is not shown as saved.
		if state := p.now().Bot.State; (state == "saved") != (c.want == "") {
			t.Errorf("state %s after %q", state, c.body[:20])
		}
	}
	if string(p.s.token) != botToken {
		t.Errorf("kept %q", p.s.token)
	}
}

// Jig: autopilot-run 299, notify 110: the settings are yes or no, the chat has a form, and a test sends
// one message and writes nothing into a project.
func TestWhatThePageSetsAndTries(t *testing.T) {
	p := thisMac(t)
	if got := p.now(); !got.Mac || !got.Autopilot || got.Manual || got.Bot.State != "missing" || got.Chat.ID != "" || got.Reason != "" {
		t.Fatalf("a new machine: %+v", got)
	}
	p.post("/machine/notices", `{"name":"mac","value":"off"}`)
	p.post("/machine/notices", `{"name":"manual","value":"on"}`)
	for _, body := range []string{`{"name":"autopilot","value":"maybe"}`, `{"name":"other","value":"on"}`} {
		if underField(p, p.post("/machine/notices", body), "notices") == "" {
			t.Errorf("%s was taken", body)
		}
	}
	if got := p.now(); got.Mac || !got.Autopilot || !got.Manual {
		t.Errorf("%+v", got)
	}
	for _, chat := range []string{"", "abc", "1 2", "@", `7\n8`} {
		if underField(p, p.post("/machine/telegram/chat", `{"chat":"`+chat+`"}`), "telegram_chat") == "" {
			t.Errorf("chat %q was taken", chat)
		}
	}
	p.post("/machine/telegram/token", `{"password":" `+botToken+` "}`)
	var found struct {
		Chats []struct{ ID, Name string }
		Error string
	}
	answer := func(path string, into any) {
		t.Helper()
		got := p.post(path, "{}")
		if err := json.Unmarshal([]byte(got.HTML), into); err != nil {
			t.Fatalf("%s: %d %s", path, got.Status, got.HTML)
		}
	}
	if answer("/machine/telegram/chats", &found); len(found.Chats) != 1 || found.Chats[0].ID != "7" || found.Error != "" {
		t.Errorf("%+v", found)
	}
	p.post("/machine/telegram/chat", `{"chat":"7","name":"Ada, private chat"}`)
	if got := p.now(); got.Chat.ID != "7" || got.Chat.Name != "Ada, private chat" || got.Bot.Saved == nil {
		t.Errorf("%+v", got)
	}
	before := p.lastEvent()
	var tried struct{ Error string }
	if answer("/machine/telegram/test", &tried); tried.Error != "" || !slices.Equal(p.s.sent, []string{"7|🔔 Reel · notifications work"}) {
		t.Errorf("%+v, %q", tried, p.s.sent)
	}
	p.s.send = "no connection to Telegram"
	if answer("/machine/telegram/test", &tried); tried.Error != "no connection to Telegram." {
		t.Errorf("%+v", tried)
	}
	if got := p.now(); got.Chat.ID != "7" || got.Bot.State != "saved" {
		t.Errorf("a test that failed changed the settings: %+v", got)
	}
	if answer("/machine/mac/test", &tried); tried.Error != "macOS does not allow it." || p.s.shown != 1 {
		t.Errorf("%+v", tried)
	}
	if p.lastEvent() != before {
		t.Error("a test wrote into the journal")
	}
	// A keeper that broke its promise and put the value into its error.
	p.s.kept = errors.New("locked: " + botToken)
	said := underField(p, p.post("/machine/telegram/remove", "{}"), "telegram_token")
	if got := p.now(); !strings.Contains(said, "still be in the Keychain") || got.Chat.ID != "" || got.Bot.State != "saved" {
		t.Errorf("half removed: %q, %+v", said, got)
	}
	if strings.Contains(said, "123456789") || strings.Contains(p.written.String(), "123456789") {
		t.Errorf("what the keeper said went on: %q", said)
	}
	for _, body := range []string{`{"password":""}`, `{"password":"abc"}`} {
		p.s.kept = nil
		p.post("/machine/telegram/token", body)
		if string(p.s.token) != botToken {
			t.Errorf("%s replaced the saved token", body)
		}
	}
	p.post("/machine/telegram/remove", "{}")
	if got := p.now(); got.Bot.State != "missing" {
		t.Errorf("%+v", got)
	}
}

func (p *page) lastEvent() (n int64) {
	p.Helper()
	p.Must(p.Store.Read(p.Ctx, func(tx nodes.Tx) (err error) { n, err = tx.LastEvent(); return err }))
	return n
}

// A refusal of macOS stands until a test is shown, and the next refusal stands again.
func TestATestThatIsShownTakesTheRefusalOfMacOSAway(t *testing.T) {
	p := thisMac(t)
	r := p.Start("fix-login")
	refused := func(event int64, at time.Time) {
		t.Helper()
		p.Must(p.Store.Write(p.Ctx, func(tx nodes.Tx) error {
			n := nodes.Notice{Event: event, Channel: nodes.ChannelMac, Project: p.Project.ID, Task: r.Task, Run: r.ID, Kind: "stop", State: nodes.NoticeDue, At: at, Updated: at}
			if err := tx.InsertNotice(n); err != nil {
				return err
			}
			n.State = nodes.NoticeSending
			if err := tx.UpdateNotice(n); err != nil {
				return err
			}
			n.State, n.Note = nodes.NoticeFailed, "macOS does not allow it"
			return tx.UpdateNotice(n)
		}))
	}
	shown := func(when string, at time.Time) {
		t.Helper()
		switch got := p.now().Desktop; {
		case at.IsZero() && got != nil:
			t.Errorf("%s: the refusal of %s is still shown", when, got.At)
		case !at.IsZero() && (got == nil || !got.At.Equal(at)):
			t.Errorf("%s: %+v, want the refusal of %s", when, got, at)
		}
	}
	test := func() {
		t.Helper()
		if got := p.post("/machine/mac/test", "{}"); got.Status != 200 {
			t.Fatalf("%d %s", got.Status, got.HTML)
		}
	}

	first := time.Now().Add(-time.Hour).UTC()
	refused(1, first)
	shown("after a refusal", first)
	test()
	shown("after a test that failed", first)
	p.s.shows = true
	before := p.lastEvent()
	test()
	shown("after a test that was shown", time.Time{})
	shown("after a reload", time.Time{})
	if p.lastEvent() != before {
		t.Error("a test wrote into the journal")
	}
	next := time.Now().Add(time.Hour).UTC()
	refused(2, next)
	shown("after the next refusal", next)
}

// Where no run is started, no message is sent, and the page says why.
func TestAReelThatSendsNothingSaysWhy(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	d.NoRuns = "Runs need macOS."
	e.Serve(d)
	var got sending
	at := "/projects/" + e.Project.ID + "/machine"
	full := e.Get(at)
	full.Prop(t, "notices", &got)
	full.Prop(t, "bot", &got.Bot)
	if got.Reason != "Runs need macOS." || got.Bot.State != "unknown" {
		t.Errorf("%+v", got)
	}
	answer := e.Post(at, "/machine/telegram/token", `{"password":"`+botToken+`"}`)
	if answer.Status != 200 {
		t.Errorf("%d", answer.Status)
	}
}

// The cookie that carries a refusal back is encrypted, so only its size can tell that what was typed is
// not in it: a longer refused text makes it no longer.
func TestARefusedTokenIsNotCarriedBackInTheCookie(t *testing.T) {
	p := thisMac(t)
	carried := 0
	p.Client().CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		for _, c := range p.Client().Jar.Cookies(req.URL) {
			carried = max(carried, len(c.Value))
		}
		return nil
	}
	size := func(typed int) int {
		carried = 0
		p.post("/machine/telegram/token", `{"password":"`+strings.Repeat("a b ", typed/4)+`"}`)
		return carried
	}
	if short, long := size(8), size(1200); short == 0 || long > short+200 {
		t.Errorf("the cookie has %d bytes for a short text and %d for a long one", short, long)
	}
}

// F5: a live refresh brings the undelivered messages, the switches and the chat up to date with the frame,
// and asks the Keychain nothing.
func TestALiveRefreshBringsTheMessagesAndAsksTheKeychainNothing(t *testing.T) {
	p := thisMac(t)
	r := p.Start("fix-login")
	p.Must(p.Engine.SetChat(p.Ctx, "42", "Ada"))
	full := p.Get(p.at)
	asked := p.s.asked
	at := time.Date(2026, 12, 25, 14, 2, 0, 0, time.UTC)
	p.Must(p.Store.Write(p.Ctx, func(tx nodes.Tx) error {
		n := nodes.Notice{Event: 1, Channel: nodes.ChannelTelegram, Project: p.Project.ID, Task: r.Task, Run: r.ID, Kind: "stop", State: nodes.NoticeDue, At: at, Updated: at}
		if err := tx.InsertNotice(n); err != nil {
			return err
		}
		n.State = nodes.NoticeSending
		if err := tx.UpdateNotice(n); err != nil {
			return err
		}
		n.State, n.Note = nodes.NoticeFailed, "no connection to Telegram"
		return tx.UpdateNotice(n)
	}))
	part := p.Get(p.at, "X-Inertia: true", "X-Inertia-Version: "+full.Version,
		"X-Inertia-Partial-Component: Machine", "X-Inertia-Partial-Data: notice,notices")
	var got sending
	part.Prop(t, "notices", &got)
	if got.Telegram == nil || got.Telegram.Where != "app · fix-login" || got.Chat.ID != "42" {
		t.Errorf("%+v", got)
	}
	if _, ok := part.Props["bot"]; ok || p.s.asked != asked {
		t.Errorf("the refresh asked the Keychain %d times", p.s.asked-asked)
	}
}
