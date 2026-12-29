package keychain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/secrets"
)

// bot is a made up token, put together so that no scanner takes this file for holding one.
func bot(word string) string { return "123456789" + ":" + strings.Repeat(word, 7) }

// AC-03, AC-05: the token of the bot alone is written, what is read afterwards is what was given, and the
// token of the nodes is never touched. On a keychain of the test.
func TestTheKeeperWritesTheBotsTokenAndNoOther(t *testing.T) {
	ctx := context.Background()
	k := Keeper{Store{keychain: testKeychain(t)}}
	if err := k.Remove(ctx, secrets.TelegramBot); err != nil {
		t.Errorf("nothing to remove: %v", err)
	}
	for _, value := range []string{bot("aB3_-"), bot("Zy9-_")} {
		if err := k.Save(ctx, secrets.TelegramBot, []byte(value)); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Read(ctx, secrets.TelegramBot); err != nil || string(got) != value {
			t.Fatalf("read %q, %v", got, err)
		}
	}
	for _, name := range []secrets.Name{secrets.ClaudeCode, "", "other"} {
		if err := k.Save(ctx, name, []byte(bot("aB3_-"))); err == nil {
			t.Errorf("saved under %q", name)
		}
		if err := k.Remove(ctx, name); err == nil {
			t.Errorf("removed %q", name)
		}
	}
	if _, err := k.Read(ctx, secrets.ClaudeCode); !errors.Is(err, secrets.ErrMissing) {
		t.Errorf("the token of the nodes: %v", err)
	}
	// What is not of a token's form never reaches security, where it would be read as a command.
	for _, value := range []string{"", "abc", "1:a b", "1:a\ndelete-keychain x", `1:a" -s other`, bot("aB3_-") + "\n"} {
		err := k.Save(ctx, secrets.TelegramBot, []byte(value))
		if err == nil || value != "" && strings.Contains(err.Error(), value) {
			t.Errorf("%q: %v", value, err)
		}
	}
	if err := k.Remove(ctx, secrets.TelegramBot); err != nil {
		t.Fatal(err)
	}
	if _, err := k.SavedAt(ctx, secrets.TelegramBot); !errors.Is(err, secrets.ErrMissing) {
		t.Errorf("after the removal: %v", err)
	}
}

// The value goes on stdin alone, and a write that failed without saying so is found by reading back.
func TestTheKeeperTellsNoValueAndBelievesNoExitCode(t *testing.T) {
	ctx := context.Background()
	value := bot("aB3_-")
	said := filepath.Join(t.TempDir(), "said")
	// security -i ends with 0 whatever its commands came to.
	record := `if [ "$1" = -i ]; then echo "$@" >> '` + said + `.args'; /usr/bin/env >> '` + said + `.env'; /bin/cat > '` + said + `'; exit 0; fi
echo "$@" >> '` + said + `.args'
`
	for name, c := range map[string]struct {
		rest string
		ok   bool
	}{
		"saved":           {`echo '` + value + `'`, true},
		"nothing written": {`exit 44`, false},
		"another value":   {`echo '` + bot("Zy9-_") + `'`, false},
		"cannot be asked": {`echo '` + value + `' >&2; exit 51`, false},
	} {
		_ = os.Remove(said + ".args")
		k := Keeper{stub(t, record+c.rest)}
		err := k.Save(ctx, secrets.TelegramBot, []byte(value))
		if (err == nil) != c.ok || err != nil && strings.Contains(err.Error(), "123456789") {
			t.Errorf("%s: %v", name, err)
		}
		args, _ := os.ReadFile(said + ".args")
		env, _ := os.ReadFile(said + ".env")
		in, _ := os.ReadFile(said)
		if strings.Contains(string(args), value) || strings.Contains(string(env), value) {
			t.Errorf("%s: the value is in the arguments or the environment: %s", name, args)
		}
		if want := `add-generic-password -U -s reel.telegram-bot -a telegram-bot -w ` + value + ` "no.keychain"` + "\n"; string(in) != want {
			t.Errorf("%s: on stdin %q", name, in)
		}
	}

	// A locked keychain waits for the person.
	k := Keeper{stub(t, `exec sleep 30`)}
	k.bound = 500 * time.Millisecond
	start := time.Now()
	if err := k.Save(ctx, secrets.TelegramBot, []byte(value)); err == nil || strings.Contains(err.Error(), "123456789") || time.Since(start) > 5*time.Second {
		t.Errorf("after %v: %v", time.Since(start), err)
	}
	// An item that is still there after its removal is not removed.
	k = Keeper{stub(t, `case "$1" in delete-generic-password) exit 0;; esac; printf "%s\n" '    "mdat"<timedate>=0x00  "20300102030405Z\000"'`)}
	if err := k.Remove(ctx, secrets.TelegramBot); err == nil {
		t.Error("removed, though it is there")
	}
}

// The token of Slack stands beside that of the bot, each in a form of its own and in a place of its own.
func TestTheKeeperWritesTwoTokensAndNoThird(t *testing.T) {
	ctx := context.Background()
	k := Keeper{Store{keychain: testKeychain(t)}}
	slack := "xox" + "p-1234567890-" + strings.Repeat("aB3", 7)
	for name, value := range map[secrets.Name]string{secrets.TelegramBot: bot("aB3_-"), secrets.Slack: slack} {
		if err := k.Save(ctx, name, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range map[secrets.Name]string{secrets.TelegramBot: bot("aB3_-"), secrets.Slack: slack} {
		if got, err := k.Read(ctx, name); err != nil || string(got) != value {
			t.Errorf("%s: %v", name, err)
		}
	}
	for what, err := range map[string]error{
		"a third name":               k.Save(ctx, "other", []byte(slack)),
		"the token of the nodes":     k.Save(ctx, secrets.ClaudeCode, []byte(slack)),
		"a bot's in Slack's place":   k.Save(ctx, secrets.Slack, []byte(bot("aB3_-"))),
		"Slack's in the bot's":       k.Save(ctx, secrets.TelegramBot, []byte(slack)),
		"another command":            k.Save(ctx, secrets.Slack, []byte(slack+"\ndelete-keychain x")),
		"another argument":           k.Save(ctx, secrets.Slack, []byte(slack+" -s other")),
		"a Slack bot":                k.Save(ctx, secrets.Slack, []byte(strings.Replace(slack, "xoxp", "xoxb", 1))),
		"removing a third":           k.Remove(ctx, "other"),
		"removing that of the nodes": k.Remove(ctx, secrets.ClaudeCode),
	} {
		if err == nil || strings.Contains(err.Error(), "1234567890") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := k.Remove(ctx, secrets.Slack); err != nil {
		t.Fatal(err)
	}
	if _, err := k.SavedAt(ctx, secrets.Slack); !errors.Is(err, secrets.ErrMissing) {
		t.Errorf("after the removal: %v", err)
	}
	if _, err := k.SavedAt(ctx, secrets.TelegramBot); err != nil {
		t.Errorf("the bot's token went with it: %v", err)
	}
}

// AC-06: the token of a tracker stands under its address, each beside the others. What has not the form of an address
// or of a token never reaches security, where it would be another command.
func TestTheKeeperWritesATokenForEachTracker(t *testing.T) {
	ctx := context.Background()
	k := Keeper{Store{keychain: testKeychain(t)}}
	one, other := secrets.Tracker("https://team.youtrack.cloud"), secrets.Tracker("https://it.example.com:8443/you_track")
	// As long as a token may be, and with each character it may hold.
	values := map[secrets.Name]string{one: "perm" + ":aB3-_.~+/=@" + strings.Repeat("x", 984), other: "aB3" + "xyz12"}
	for name, value := range values {
		if err := k.Remove(ctx, name); err != nil {
			t.Errorf("nothing to remove: %v", err)
		}
		if err := k.Save(ctx, name, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range values {
		if got, err := k.Read(ctx, name); err != nil || string(got) != value {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := k.SavedAt(ctx, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	value := values[other]
	for what, err := range map[string]error{
		"no address":            k.Save(ctx, secrets.Tracker(""), []byte(value)),
		"an address in quotes":  k.Save(ctx, secrets.Tracker(`https://a.example" -s other`), []byte(value)),
		"another command":       k.Save(ctx, secrets.Tracker("https://a.example\ndelete-keychain x"), []byte(value)),
		"a blank in it":         k.Save(ctx, secrets.Tracker("https://a.example -s"), []byte(value)),
		"in the clear":          k.Save(ctx, secrets.Tracker("http://a.example"), []byte(value)),
		"a token with a blank":  k.Save(ctx, one, []byte(value+" -s other")),
		"a token of two lines":  k.Save(ctx, one, []byte(value+"\ndelete-keychain x")),
		"a token in quotes":     k.Save(ctx, one, []byte(`"`+value+`"`)),
		"a token that is short": k.Save(ctx, one, []byte("aB3xyz1")),
		"a token too long":      k.Save(ctx, one, []byte(strings.Repeat("aB3xyz12", 126))),
		"removing no address":   k.Remove(ctx, secrets.Tracker("x")),
	} {
		if err == nil || strings.Contains(err.Error(), "aB3xyz1") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := k.Read(ctx, secrets.Tracker(`https://a.example" -s other`)); err == nil || errors.Is(err, secrets.ErrMissing) {
		t.Errorf("read under no address: %v", err)
	}
	if err := k.Remove(ctx, one); err != nil {
		t.Fatal(err)
	}
	if _, err := k.SavedAt(ctx, one); !errors.Is(err, secrets.ErrMissing) {
		t.Errorf("after the removal: %v", err)
	}
	if _, err := k.SavedAt(ctx, other); err != nil {
		t.Errorf("the token of the other tracker went with it: %v", err)
	}
}
