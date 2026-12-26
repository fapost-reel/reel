package ship

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives the tests a home of their own, with an identity: the git that sends work reads the
// person's, which a sandbox closes and no test is about.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "reel-home")
	if err == nil {
		err = os.Setenv("HOME", home)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Ada Person\n\temail = ada@example.invalid\n"), 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	preparedDir = home
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
