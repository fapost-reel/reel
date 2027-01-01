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
		"someone:dummy-password@example.invalid:their/repo.git": "example.invalid:their/repo.git",
		"/srv/git/repo@2.git":                                   "/srv/git/repo@2.git",
	} {
		git(t, root, "config", "remote.origin.url", address)
		if got, err := Origin(context.Background(), "git", root); err != nil || got != want {
			t.Errorf("%s: %q %v", address, got, err)
		}
	}
	if _, err := Origin(context.Background(), "git", t.TempDir()); err == nil {
		t.Error("what is no repository has an address")
	}
}
