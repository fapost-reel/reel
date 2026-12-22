package jigformat

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The samples are put together at run time, so that neither this file nor a secret scanner of the
// repository sees a secret in it.
func TestScanFindsPlantedSamples(t *testing.T) {
	long := strings.Repeat("a1B2", 9)
	planted := map[string]string{
		"GitHub token":      "token: gh" + "p_" + long,
		"GitHub PAT":        "github_" + "pat_" + long,
		"API key":           "key=s" + "k-ant-" + long,
		"Slack token":       "xo" + "xb-1234567890-" + long,
		"AWS key id":        "AK" + "IA" + strings.Repeat("Q7", 8),
		"private key":       "-----BEGIN OPENSSH " + "PRIVATE KEY-----",
		"e-mail address":    "write to someone" + "@" + "mail.invalid today",
		"home path (macOS)": "cd /Us" + "ers/someone/project",
		"home path (Linux)": "/ho" + "me/someone",
	}
	for kind, sample := range planted {
		if got := scan([]byte("line\n" + sample + "\n")); len(got) != 1 {
			t.Errorf("%s: scan found %q", kind, got)
		}
	}
}

func TestScanAllowsLookalikes(t *testing.T) {
	for _, s := range []string{
		"task-classification-of-every-change", "a risk-based-route-for-the-task", "someone@example.com",
		"/Users/<name> and /home/<name>", "@types/node", "uses: actions/checkout@v4", "sk-short",
	} {
		if got := scan([]byte(s)); len(got) != 0 {
			t.Errorf("scan(%q) = %q", s, got)
		}
	}
}

// The repository will be public: no fixture may carry a secret or name a person's machine.
func TestFixturesHoldNothingPrivate(t *testing.T) {
	var scanned []string
	err := filepath.WalkDir("testdata", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		scanned = append(scanned, filepath.ToSlash(path))
		for _, kind := range scan(b) {
			t.Errorf("%s: %s", path, kind)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(scanned, func(p string) bool { return strings.HasPrefix(p, corpusDir+"/") }) {
		t.Fatalf("no fixture was scanned: %q", scanned)
	}
}
