package artifacts

import (
	"strings"
	"testing"
)

// The search for secrets is a gate of every stage: what only looks a little like a bot token must pass.
func TestABotTokenIsFoundAndNothingElseLooksLikeOne(t *testing.T) {
	// Made up and put together, so that no scanner takes this file for holding one.
	token := "123456789" + ":" + strings.Repeat("aB3_-", 7)
	for _, text := range []string{token, "token=" + token + "\n", `"` + token + `"`, "https://api.telegram.org/bot" + token + "/sendMessage", `said\n` + token} {
		if kinds := FindSecrets([]byte(text)); len(kinds) != 1 || kinds[0] != "Telegram bot token" {
			t.Errorf("%q: found %v", text, kinds)
		}
		if got := string(Redact([]byte(text))); strings.Contains(got, token) {
			t.Errorf("Redact(%q) = %q", text, got)
		}
	}
	for _, text := range []string{
		"at 12:30", "ports 8080:80", "file.go:12:5", "12345678:" + strings.Repeat("a", 34), "12345678:" + strings.Repeat("a", 36),
		"1234567:" + strings.Repeat("a", 35), "12345678901:" + strings.Repeat("a", 35), "x" + token, "sha256:" + strings.Repeat("0123456789abcdef", 4),
		"20261225130000:" + strings.Repeat("a", 35), "image@12345678:abc/def",
	} {
		if kinds := FindSecrets([]byte(text)); len(kinds) != 0 {
			t.Errorf("%q: found %v", text, kinds)
		}
	}
}
