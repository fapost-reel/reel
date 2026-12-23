package settings_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/secrets"
)

// canary stands for the token. No test reads a real one.
const canary = "lantern-under-the-stairs"

// keychain stands for the Keychain: it holds a value, and nothing may ask for it.
type keychain struct {
	t     *testing.T
	saved time.Time
	err   error
}

func (k keychain) SavedAt(context.Context, secrets.Name) (time.Time, error) { return k.saved, k.err }

func (k keychain) Read(context.Context, secrets.Name) ([]byte, error) {
	k.t.Error("the page read the token")
	return []byte(canary), nil
}

type machine struct {
	Parallel int
	Token    struct {
		State, Reason string
		Saved, Until  *time.Time
		Commands      []string
	}
	Address, Data string
}

// log is what the daemon would write, safe for the server's goroutines.
type log struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// AC-06: the page says how the token stands and never has its value: not in a prop, not in the
// log, not in an error.
func TestThePageNeverHasTheToken(t *testing.T) {
	saved := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	for name, c := range map[string]struct {
		store keychain
		state string
	}{
		"saved":   {keychain{saved: saved}, "saved"},
		"expired": {keychain{saved: saved.Add(-secrets.ClaudeCodeLife)}, "expired"},
		"missing": {keychain{err: secrets.ErrMissing}, "missing"},
		// A store that broke its promise and put the value into its error.
		"locked": {keychain{err: errors.New("security did not answer: " + canary)}, "unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			c.store.t = t
			d := e.Deps()
			var written log
			d.Log = slog.New(slog.NewTextHandler(io.MultiWriter(&written, t.Output()), nil))
			d.Tokens, d.Data = c.store, e.Dir
			e.Serve(d)

			page := e.Get("/projects/" + e.Project.ID + "/machine")
			var got machine
			page.Prop(t, "machine", &got)
			if got.Token.State != c.state || got.Parallel != 16 || got.Data != e.Dir || got.Address == "" {
				t.Errorf("%+v", got)
			}
			if c.state == "saved" && (got.Token.Saved == nil || !got.Token.Saved.Equal(saved) || !got.Token.Until.Equal(saved.Add(secrets.ClaudeCodeLife))) {
				t.Errorf("saved %v, until %v", got.Token.Saved, got.Token.Until)
			}
			if c.state != "saved" && (got.Token.Reason == "" || len(got.Token.Commands) != 2) {
				t.Errorf("no reason or command: %+v", got.Token)
			}
			props, err := json.Marshal(page.Props)
			e.Must(err)
			for what, text := range map[string]string{"the page": page.HTML, "a prop": string(props), "the log": written.String()} {
				if strings.Contains(text, canary) {
					t.Errorf("%s has the token", what)
				}
			}
		})
	}

	t.Run("no Keychain", func(t *testing.T) {
		e := reeltest.New(t)
		d := e.Deps()
		d.NoTokens = "Runs need macOS."
		e.Serve(d)
		var got machine
		e.Get("/projects/"+e.Project.ID+"/machine").Prop(t, "machine", &got)
		if got.Token.State != "unknown" || got.Token.Reason != "Runs need macOS." || len(got.Token.Commands) != 0 {
			t.Errorf("%+v", got.Token)
		}
	})
}
