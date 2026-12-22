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
	for name, text := range map[string]string{
		"a header in code":   "if strings.Contains(s, \"-----BEGIN RSA " + "PRIVATE KEY-----\") {",
		"a long class name":  "sk-circle-fade-dot-before-animation-delay-long",
		"a word ending so":   "task-Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1Ab1",
		"a short example":    "sk-" + "ant-...",
		"an ordinary dotted": "eyJhbGciOiJIUzI1NiJ9 alone",
	} {
		if got := FindSecrets([]byte(text)); got != nil {
			t.Errorf("%s: found %v", name, got)
		}
	}
}

func TestNoSecretInRecordings(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("../../adapters/runtime/*/testdata/*")
	if len(files) == 0 {
		t.Fatal("no recordings")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got := FindSecrets(data); got != nil {
			t.Errorf("%s: %v", file, got)
		}
	}
}
