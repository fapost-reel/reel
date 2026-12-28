package settings_test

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
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/secrets"
)

// slackToken is made up and put together, so that no scanner takes this file for holding one.
var slackToken = "xox" + "p-1234567890-" + strings.Repeat("aB3", 7)

// slack stands for Slack, which knows every token until it is told not to.
type slack struct {
	external.Channel
	unknown bool
}

func (s *slack) Who(context.Context, []byte) (external.ChannelPerson, error) {
	if s.unknown {
		return external.ChannelPerson{}, external.ChannelFault{Why: "Slack does not know this token", Lasts: true}
	}
	return external.ChannelPerson{As: "Olena"}, nil
}

// locker keeps secrets by their names, or fails as kept says.
type locker struct {
	mu   sync.Mutex
	all  map[secrets.Name][]byte
	kept error
}

func (k *locker) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.all[name] == nil {
		return nil, secrets.ErrMissing
	}
	return slices.Clone(k.all[name]), nil
}

func (k *locker) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	_, err := k.Read(ctx, name)
	return time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), err
}

func (k *locker) Save(_ context.Context, name secrets.Name, value []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kept == nil {
		k.all[name] = slices.Clone(value)
	}
	return k.kept
}

func (k *locker) Remove(_ context.Context, name secrets.Name) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.kept == nil {
		delete(k.all, name)
	}
	return k.kept
}

// AC-08: whatever becomes of a token that is pasted, it is in no prop, cookie, answer or log.
func TestTheTokenOfSlackComesBackNowhere(t *testing.T) {
	p := thisMac(t)
	keys, service := &locker{all: map[secrets.Name][]byte{}}, &slack{}
	d := p.Deps()
	d.Tokens = keys
	d.Messages = &lead.Leader{Engine: p.Engine, Keys: keys, Keeper: keys, Channel: service}
	p.Serve(d)
	p.CookiesFit()
	state := func() string {
		var got struct{ State string }
		p.Get(p.at).Prop(t, "slack", &got)
		return got.State
	}
	for what, c := range map[string]struct {
		value   string
		kept    error
		unknown bool
		says    string
	}{
		"another form":        {value: slackToken + " and more", says: "User OAuth Token"},
		"a bot":               {value: strings.Replace(slackToken, "xoxp", "xoxb", 1), says: "token of a bot"},
		"one that runs out":   {value: "xoxe." + slackToken, says: "runs out"},
		"unknown to Slack":    {value: slackToken, unknown: true, says: "Slack does not know this token."},
		"the Keychain failed": {value: slackToken, kept: errors.New("security did not answer: " + slackToken), says: "Not saved"},
		"saved":               {value: " " + slackToken + " "},
		// The session is an encrypted cookie. Were the field flashed into it, this one would not fit.
		"a long one": {value: strings.Repeat(slackToken, 200), says: "User OAuth Token"},
	} {
		keys.all, keys.kept, service.unknown = map[secrets.Name][]byte{}, c.kept, c.unknown
		got := p.post("/machine/slack/token", `{"password":"`+c.value+`"}`)
		if said := underField(p, got, "slack_token"); c.says == "" && said != "" || !strings.Contains(said, c.says) {
			t.Errorf("%s: %q", what, said)
		}
		after := p.Get(p.at)
		props, err := json.Marshal([]any{got.Props, after.Props})
		p.Must(err)
		for where, text := range map[string]string{"the answer": got.HTML + after.HTML, "a prop": string(props), "the log": p.written.String()} {
			if strings.Contains(text, strings.Repeat("aB3", 7)) {
				t.Errorf("%s: %s has the token", what, where)
			}
		}
		if saved := state() == "saved"; saved != (c.says == "") || saved != (string(keys.all[secrets.Slack]) == slackToken) || len(keys.all[secrets.TelegramBot]) != 0 {
			t.Errorf("%s: saved %v, kept %d", what, saved, len(keys.all))
		}
	}
	keys.all, keys.kept, service.unknown = map[secrets.Name][]byte{secrets.Slack: []byte(slackToken)}, errors.New("locked: "+slackToken), false
	if said := underField(p, p.post("/machine/slack/remove", "{}"), "slack_token"); !strings.Contains(said, "still be in the Keychain") || strings.Contains(said, "aB3") || state() != "saved" {
		t.Errorf("not removed: %q", said)
	}
	keys.kept = nil
	if said := underField(p, p.post("/machine/slack/remove", "{}"), "slack_token"); said != "" || state() != "missing" {
		t.Errorf("removed: %q, %s", said, state())
	}
}
