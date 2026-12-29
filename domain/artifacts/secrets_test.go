package artifacts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The keys are put together here, so that no file holds one.
func TestFindAndRedact(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQ", 3)
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + body + "\n" + body + "\n-----END RSA " + "PRIVATE KEY-----\n"
	mixed := strings.Repeat("aB3d", 10)
	for kind, key := range map[string]string{
		"Anthropic key":  "sk-" + "ant-oat01-" + mixed,
		"API key":        "sk-" + "proj-" + mixed,
		"GitHub token":   "gh" + "p_" + mixed,
		"Slack token":    "xox" + "b-1234567890-" + mixed,
		"AWS access key": "AK" + "IA" + "ABCDEFGHIJKLMNOP",
		"JSON web token": "ey" + "J" + mixed + ".ey" + "J" + mixed + "." + mixed,
		"private key":    pem,
		"GitLab token":   "gl" + "pat-" + mixed,
	} {
		for _, text := range []string{key, "+" + strings.ReplaceAll(key, "\n", "\n+") + "\n"} {
			if got := FindSecrets([]byte(text)); !slices.Equal(got, []string{kind}) {
				t.Errorf("%s: found %v", kind, got)
			}
		}
		// In a line of a stream the key follows an escaped line break.
		line, _ := json.Marshal(map[string]string{"text": "a\n" + key + "\nb"})
		clean := Redact(line)
		var read map[string]string
		if err := json.Unmarshal(clean, &read); err != nil {
			t.Errorf("%s: the redacted line is no JSON: %v", kind, err)
		}
		if !strings.Contains(read["text"], redacted) || strings.Contains(string(clean), body) || strings.Contains(string(clean), mixed) {
			t.Errorf("%s: left in the line: %s", kind, clean)
		}
	}
	// Keys whose body is one run of small letters and digits.
	hex := strings.Repeat("0a1b2c3d", 8)
	for name, key := range map[string]string{
		"OpenRouter":       "sk-" + "or-v1-" + hex,
		"a bare one":       "sk-" + hex[:32],
		"a project's":      "sk-" + "proj-" + hex[:40],
		"a long small run": "sk-" + "svc-ab_" + strings.Repeat("abcd1234", 4) + "-tail",
	} {
		line := []byte(`{"text":"a\n` + key + `"}`)
		if got := FindSecrets(line); !slices.Equal(got, []string{"API key"}) {
			t.Errorf("%s: found %v", name, got)
		}
		if got := string(Redact(line)); got != `{"text":"a\n[redacted]"}` {
			t.Errorf("%s: %s", name, got)
		}
	}
	// The other tokens of GitLab, one with the routing parts a newer server adds.
	for _, key := range []string{"gl" + "ptt-" + hex[:40], "gl" + "dt-" + mixed[:20], "gl" + "rt-" + mixed[:20], "gl" + "oas-" + hex,
		"gl" + "pat-" + mixed[:27] + ".01." + mixed[:9]} {
		if got := string(Redact([]byte("see " + key + " now"))); got != "see [redacted] now" {
			t.Errorf("%s: %s", key[:6], got)
		}
	}
	// The tokens of trackers, which a person may paste into the description of a board.
	for name, key := range map[string]string{
		"YouTrack":          "perm" + ":b2xlbmE=.UmVlbA==." + mixed[:30],
		"YouTrack, a newer": "perm" + "-b2xlbmE=.NDQtMA==." + mixed[:30],
		"ClickUp":           "pk" + "_12345678_" + strings.ToUpper(hex[:32]),
		"Linear":            "lin" + "_api_" + mixed,
		"Linear, of an app": "lin" + "_oauth_" + hex,
		"Atlassian":         "ATATT" + "3xFfGF0" + mixed + "-" + mixed + "_x=" + "1A2B3C4D",
	} {
		line := []byte(`{"text":"a\n` + key + `"}`)
		if got := FindSecrets(line); !slices.Equal(got, []string{"token of a tracker"}) {
			t.Errorf("%s: found %v", name, got)
		}
		if got := string(Redact(line)); got != `{"text":"a\n[redacted]"}` {
			t.Errorf("%s: %s", name, got)
		}
	}
	for name, text := range map[string]string{
		"a permission":             "perm:read,write and perm-denied.for.everybody-in-the-group",
		"a key of a table":         "pk_users_2024_email_address_unique_constraint",
		"a public Stripe key":      "pk_" + "test_" + strings.Repeat("aB3d", 6),
		"a name in lin":            "lin_api_client_with_a_long_name_of_words_only",
		"a word of ATATT alone":    "ATATT is how it begins",
		"a name that begins gl":    "global-settings-of-the-whole-project-page",
		"a glob":                   "glob-pattern-matching-of-every-single-file",
		"gl inside a word":         "single-glpat-of-" + strings.Repeat("loading", 5),
		"a short glpat":            "gl" + "pat-...",
		"a kebab name with digits": "sk-step-2-of-10-loading-spinner-size-48-variant",
		"a long word":              "sk-" + strings.Repeat("loading", 6),
		"a uuid":                   "sk-123e4567-e89b-12d3-a456-426614174000",
		"a run of 31":              "sk-item-" + hex[:31],
		"a header in code":         "if strings.Contains(s, \"-----BEGIN RSA " + "PRIVATE KEY-----\") {",
		"a long class name":        "sk-circle-fade-dot-before-animation-delay-long",
		"a word ending so":         "task-Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1",
		"a short example":          "sk-" + "ant-...",
		"an ordinary dotted":       "eyJhbGciOiJIUzI1NiJ9 alone",
	} {
		if got := FindSecrets([]byte(text)); got != nil {
			t.Errorf("%s: found %v", name, got)
		}
	}
}

func TestNoSecretInRecordings(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("../../adapters/runtime/*/testdata/*")
	deeper, _ := filepath.Glob("../../adapters/runtime/*/testdata/*/*")
	files = append(files, deeper...)
	if len(files) == 0 {
		t.Fatal("no recordings")
	}
	for _, file := range files {
		if info, err := os.Stat(file); err == nil && info.IsDir() {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := FindSecrets(data); got != nil {
			t.Errorf("%s: %v", file, got)
		}
	}
}
