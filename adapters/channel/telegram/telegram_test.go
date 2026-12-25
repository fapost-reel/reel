package telegram

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/notices"
)

// token is made up and put together, so that no scanner takes this file for holding one.
var token = "123456789" + ":" + strings.Repeat("aB3_-", 7)

// server stands for Telegram. No test reaches the real one.
func server(t *testing.T, handle http.HandlerFunc) Bot {
	t.Helper()
	s := httptest.NewServer(handle)
	t.Cleanup(s.Close)
	return Bot{base: s.URL, bound: 5 * time.Second}
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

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
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		_ = conn.Close()
	}
}

// Jig: notify.test 110, the send: one request, the text as a form field, the token in the address alone.
func TestOneMessageIsOneRequest(t *testing.T) {
	var calls atomic.Int64
	b := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/bot"+token+"/sendMessage" || r.FormValue("chat_id") != "-100" ||
			r.FormValue("text") != "✅ shop · a\n@file & \"x\"=1" || len(r.PostForm) != 2 {
			t.Errorf("%s %s %v", r.Method, r.URL.Path, r.PostForm)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	})
	if got := b.Send(context.Background(), []byte(token), "-100", "✅ shop · a\n@file & \"x\"=1"); got != (notices.Ended{Outcome: notices.Sent}) || calls.Load() != 1 {
		t.Errorf("%+v, %d calls", got, calls.Load())
	}
}

// AC-03, AC-04; Jig: notify.test 124, autopilot-run 243: what cannot be proved is unknown, and the token is
// in no answer.
func TestWhatBecameOfAMessage(t *testing.T) {
	long := strings.Repeat("é", 400)
	for name, c := range map[string]struct {
		handle  http.HandlerFunc
		outcome notices.Outcome
		why     string
	}{
		"refused":           {answer(401, `{"ok":false,"error_code":401,"description":"Unauthorized"}`), notices.Failed, "Unauthorized"},
		"echoes the token":  {answer(400, `{"ok":false,"description":"bad bot`+token+`/sendMessage\n`+long+`"}`), notices.Failed, "bad bot"},
		"a refusal unread":  {answer(404, "<html>"+token+"</html>"), notices.Failed, "404"},
		"says no with 200":  {answer(200, `{"ok":false,"description":"chat not found"}`), notices.Failed, "chat not found"},
		"a fault of theirs": {answer(500, token), notices.Unknown, ""},
		"no JSON":           {answer(200, token), notices.Unknown, ""},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere/"+token, http.StatusFound)
		}, notices.Unknown, ""},
		"silent":     {hangs, notices.Unknown, ""},
		"breaks off": {breaks, notices.Unknown, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int64
			b := server(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/bot"+token+"/sendMessage" {
					t.Errorf("followed to %s", r.URL.Path)
				}
				c.handle(w, r)
			})
			b.bound = 500 * time.Millisecond
			start := time.Now()
			got := b.Send(context.Background(), []byte(token), "1", "hello")
			if got.Outcome != c.outcome || !strings.Contains(got.Why, c.why) || got.Why == "" {
				t.Errorf("%+v", got)
			}
			if strings.Contains(got.Why, token) || strings.Contains(got.Why, "123456789") || strings.ContainsAny(got.Why, "\n\r\t") || len([]rune(got.Why)) > 230 {
				t.Errorf("the reason: %q", got.Why)
			}
			if calls.Load() != 1 || time.Since(start) > 3*time.Second {
				t.Errorf("%d calls in %v", calls.Load(), time.Since(start))
			}
		})
	}

	// Nothing left: nobody listens, or the caller has stopped already.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	_ = l.Close()
	done, cancel := context.WithCancel(context.Background())
	cancel()
	for name, got := range map[string]notices.Ended{
		"no connection": Bot{base: closed}.Send(context.Background(), []byte(token), "1", "x"),
		"stopped":       Bot{base: closed}.Send(done, []byte(token), "1", "x"),
		"no token":      server(t, func(http.ResponseWriter, *http.Request) { t.Error("sent") }).Send(context.Background(), []byte("a/b?c"), "1", "x"),
		"no chat":       server(t, func(http.ResponseWriter, *http.Request) { t.Error("sent") }).Send(context.Background(), []byte(token), "a b", "x"),
	} {
		if got.Outcome != notices.Failed || got.Why == "" || strings.Contains(got.Why, "123456789") || strings.Contains(got.Why, "http") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The chats that wrote to the bot, each once; nothing is marked as read, so no offset is sent.
func TestTheChatsThatWrote(t *testing.T) {
	b := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+token+"/getUpdates" || r.URL.Query().Has("offset") {
			t.Errorf("%s", r.URL)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":[
			{"update_id":1,"message":{"chat":{"id":7,"type":"private","first_name":"Ada","last_name":"L"}}},
			{"update_id":2,"message":{"chat":{"id":7,"type":"private","first_name":"Ada"}}},
			{"update_id":3,"channel_post":{"chat":{"id":-100,"type":"channel","title":"News\n\u0007 room"}}},
			{"update_id":4,"my_chat_member":{"chat":{"id":-5,"type":"group","title":"Team"}}},
			{"update_id":5,"edited_message":{"chat":{"id":9,"type":"private"}}}]}`)
	})
	got, err := b.Chats(context.Background(), []byte(token))
	want := []notices.Chat{{ID: "7", Name: "Ada L, private chat"}, {ID: "-100", Name: "News room, channel"}, {ID: "-5", Name: "Team, group"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("%+v, %v", got, err)
	}

	for name, handle := range map[string]http.HandlerFunc{
		"refused": answer(409, `{"ok":false,"description":"Conflict: webhook is active `+token+`"}`),
		"broken":  breaks,
		"no JSON": answer(200, token),
		"silent":  hangs,
	} {
		b := server(t, handle)
		b.bound = 300 * time.Millisecond
		got, err := b.Chats(context.Background(), []byte(token))
		if err == nil || len(got) != 0 || strings.Contains(err.Error(), "123456789") || strings.Contains(err.Error(), "http://") {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
