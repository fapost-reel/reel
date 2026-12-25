package notices_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/notices"
)

// bot is a made up token, put together so that no scanner takes this file for holding one.
func bot(id string) string { return id + ":" + strings.Repeat("aB3_-", 7) }

// Jig: notify.test "a token's shape, a cut by characters, a masked one-line outcome"; autopilot 38.
func TestShapesCutsAndMasks(t *testing.T) {
	for token, ok := range map[string]bool{
		bot("123456789"): true, "1:a": true, "": false, "abc": false, ":abc": false, "12:": false,
		"12:a:b": false, "12x:abc": false, "12:ab cd": false, "12:ab\n": false, `12:ab"`: false,
		"12:" + strings.Repeat("a", 200): false,
	} {
		if got := notices.TokenOK([]byte(token)); got != ok {
			t.Errorf("TokenOK(%q) = %v", token, got)
		}
	}
	if got := notices.BotID([]byte(bot("777"))); got != "777" {
		t.Errorf("BotID = %q", got)
	}
	for chat, ok := range map[string]bool{
		"12345": true, "-100123": true, "@channel_name": true, "": false, "@": false, "12a": false, "-": false, "a b": false,
	} {
		if got := notices.ChatOK(chat); got != ok {
			t.Errorf("ChatOK(%q) = %v", chat, got)
		}
	}
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"short", 80, "short"}, {"привет мир", 6, "привет…"}, {"👍👍👍", 3, "👍👍👍"}, {"👍👍👍", 2, "👍👍…"}, {"a\n\n", 5, "a"},
	} {
		if got := notices.Cut(c.in, c.max); got != c.want {
			t.Errorf("Cut(%q, %d) = %q", c.in, c.max, got)
		}
	}
	token := bot("123456789")
	got := notices.OneLine("Unauthorized\tfor\r\nbot"+token+"/sendMessage "+strings.Repeat("é", 300), token)
	if strings.Contains(got, token) || strings.ContainsAny(got, "\t\r\n") || len([]rune(got)) > 201 || !strings.HasPrefix(got, "Unauthorized for") {
		t.Errorf("OneLine = %q", got)
	}
}

// AC-03: what a task says of itself leaves the machine without keys and without paths.
func TestCleanCutsSecretsAndPaths(t *testing.T) {
	key := "ghp_" + strings.Repeat("Ab1", 13)
	for in, gone := range map[string][]string{
		"Fix /Users/ada/work/app/main.go please":                    {"/Users", "ada", "main.go"},
		"the file `~/secret/notes.txt` is read":                     {"secret", "notes.txt"},
		"log at /Users/ada/Library/Application Support/Reel/db now": {"ada", "Support/Reel"},
		"path=/var/folders/x/T and (/private/tmp/y)":                {"/var", "/private", "folders"},
		"file:///Users/ada/a.txt":                                   {"ada"},
		"use " + key + " to push":                                   {key},
		"the bot " + bot("123456789") + " answers":                  {bot("123456789")},
	} {
		got := notices.Clean(in)
		for _, g := range gone {
			if strings.Contains(got, g) {
				t.Errorf("Clean(%q) = %q still has %q", in, got, g)
			}
		}
	}
	for _, kept := range []string{
		"Keep the old links working?", "and/or either way", "see https://github.com/example/shop/pull/7", "at 12:30, port 8080:80",
		"Add /health to the API",
	} {
		if got := notices.Clean(kept); got != kept {
			t.Errorf("Clean(%q) = %q", kept, got)
		}
	}
}

// Jig: autopilot 21 and 29, autopilot-run 187, session 38.
func TestTheMessage(t *testing.T) {
	m := notices.Message{Mark: "✅", Project: "shop", Task: "fix-login", Title: strings.Repeat("т", 90), Body: strings.Repeat("b", 301),
		Open: 2, Deferred: 1, URL: "https://github.com/example/shop/pull/7"}
	want := "✅ shop · fix-login\n" + strings.Repeat("т", 80) + "…\n" + strings.Repeat("b", 300) + "…\n2 open findings\n1 deferred finding\nhttps://github.com/example/shop/pull/7"
	if got := m.Text(); got != want {
		t.Errorf("Text = %q", got)
	}
	if got := (notices.Message{Mark: "⏸", Project: "shop", Body: `say "yes"`}).Text(); got != "⏸ shop\nsay \"yes\"" {
		t.Errorf("Text = %q", got)
	}
	if m.Head() != "shop · fix-login" || m.Line() != strings.Repeat("b", 300)+"…" {
		t.Errorf("head %q, line %q", m.Head(), m.Line())
	}
}

// Jig: autopilot 43 and autopilot-run 187: the heading when it says more than the id, else the goal.
func TestTheTitle(t *testing.T) {
	for _, c := range []struct{ id, brief, want string }{
		{"a", "# Login loses the return address\n\n## Goal\n\nX.\n", "Login loses the return address"},
		{"a", "# a\n\n## Goal\n\n<!-- what should be true -->\n\nPeople \"sign\" in. And more.\n\n## Notes\n", `People "sign" in.`},
		{"a", "## Goal\n\nOne line\nof two\n", "One line of two"},
		{"a", "# a\n\n## Goal\n\n<!-- nothing -->\n", ""},
		{"a", "", ""},
	} {
		if got := notices.Title(c.id, []byte(c.brief)); got != c.want {
			t.Errorf("Title(%q, %q) = %q, want %q", c.id, c.brief, got, c.want)
		}
	}
}
