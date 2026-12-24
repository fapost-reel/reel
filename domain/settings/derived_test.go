package settings

import "testing"

// Jig's pathProblem: what a profile may name is a path of the project's own files.
func TestAPathOfAProfile(t *testing.T) {
	for path, clean := range map[string]string{
		"node_modules": "node_modules", "node_modules/": "node_modules", "web/vendor//": "web/vendor", ".env": ".env",
		"data/data": "data/data", ".aid/x": ".aid/x", ".github": ".github",
	} {
		if got, why := CleanDerived(path); got != clean || why != "" {
			t.Errorf("%q: %q, %q", path, got, why)
		}
	}
	for _, path := range []string{
		"", "/", "/etc", "/Users/x/cache", "a b", "a\tb", "a\nb", ".", "..", "../x", "a/../b", "./a", "a/./b", "a//b",
		".ai", ".AI/knowledge", "web/.ai", ".git", ".GIT/config", "a/.git/hooks",
	} {
		if got, why := CleanDerived(path); why == "" {
			t.Errorf("%q: taken as %q", path, got)
		}
	}
}

func TestWhatMayHoldSecrets(t *testing.T) {
	for _, path := range []string{".env", ".ENV", "web/.env.local", ".env.d/x", "a/.Env.Testing"} {
		if !HoldsSecrets(path) {
			t.Errorf("%q holds none", path)
		}
	}
	for _, path := range []string{"env", ".envrc", "a.env", "node_modules", ".environment"} {
		if HoldsSecrets(path) {
			t.Errorf("%q holds secrets", path)
		}
	}
}
