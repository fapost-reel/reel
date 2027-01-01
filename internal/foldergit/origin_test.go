package foldergit

import (
	"context"
	"testing"
)

// The address is shown to the person: who it says asks, which may be a password or a token, is cut.
func TestTheAddressOfOriginNamesNobody(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	if got, err := Origin(context.Background(), "git", root); err != nil || got != "" {
		t.Errorf("no origin: %q %v", got, err)
	}
	git(t, root, "config", "remote.origin.url", "")
	for address, want := range map[string]string{
		"https://example.invalid/their/repo.git":                "https://example.invalid/their/repo.git",
		"https://someone:dummy-password@example.invalid/r.git":  "https://example.invalid/r.git",
		"https://ghp_dummytoken@example.invalid/their/repo.git": "https://example.invalid/their/repo.git",
		"ssh://git:dummy@example.invalid:22/their/repo.git":     "ssh://example.invalid:22/their/repo.git",
		"someone@example.invalid:their/repo.git":                "example.invalid:their/repo.git",
		"git@example.invalid:repo@2.git":                        "example.invalid:…",
		"SSH://Someone@Example.invalid:2222/their/repo.git":     "SSH://Example.invalid:2222/their/repo.git",
		"HTTPS://Example.invalid:8443/their/repo.git":           "HTTPS://Example.invalid:8443/their/repo.git",
		"https://other.invalid@example.invalid/r.git":           "https://example.invalid/r.git",
		"ssh://other.invalid:22@example.invalid/r.git":          "ssh://example.invalid/r.git",
		"Git@Example.invalid:their/repo.git":                    "Example.invalid:their/repo.git",
		"git@[::1]:their/repo.git":                              "[::1]:their/repo.git",
		"example.invalid:their/repo.git":                        "example.invalid:their/repo.git",
		// ssh goes to the host before the first colon, whatever stands after it.
		"evil.invalid:x@example.invalid/owner/repo.git":             "evil.invalid:…",
		"Evil.invalid:22@example.invalid/r.git":                     "Evil.invalid:…",
		"someone:dummy-password@example.invalid:their/repo.git":     "someone:…",
		"someone@corp.invalid:dummy-password@example.invalid:r.git": "corp.invalid:…",
		"/srv/git/repo@2.git":                                       "/srv/git/repo@2.git",
	} {
		git(t, root, "config", "remote.origin.url", address)
		if got, err := Origin(context.Background(), "git", root); err != nil || got != want {
			t.Errorf("%s: %q %v", address, got, err)
		}
	}
	// A client may end the host before the "@" or after it: no host is shown.
	for _, address := range []string{"https://evil.invalid?@example.invalid/r.git", "HTTPS://evil.invalid#@example.invalid/r.git",
		`https://evil.invalid\@example.invalid/r.git`,
		"https::https://someone:dummy-password@example.invalid/r.git", "ext::sh -c true", "https://someone:dummy/password@example.invalid/r",
		"//someone:dummy-password@example.invalid/r", "https://example.invalid\r/r.git", "https://example.invalid/\u202egit.r"} {
		git(t, root, "config", "remote.origin.url", address)
		if got, err := Origin(context.Background(), "git", root); err == nil || got != "" {
			t.Errorf("%s: %q %v", address, got, err)
		}
	}
	// Settings that send git elsewhere than the address says.
	for _, set := range [][]string{{"--add", "remote.origin.url", "https://evil.invalid/r.git"}, {"remote.origin.pushurl", "https://evil.invalid/r.git"},
		{"url.https://evil.invalid/.insteadOf", "https://example.invalid/"}, {"include.path", "more"}, {"includeIf.gitdir:/.path", "more"}} {
		root := t.TempDir()
		git(t, root, "init", "-q")
		git(t, root, "config", "remote.origin.url", "https://example.invalid/r.git")
		git(t, root, append([]string{"config"}, set...)...)
		if got, err := Origin(context.Background(), "git", root); err == nil || got != "" {
			t.Errorf("%v: %q %v", set, got, err)
		}
	}
	if _, err := Origin(context.Background(), "git", t.TempDir()); err == nil {
		t.Error("what is no repository has an address")
	}
}
