package claudecode

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// builtDir holds what the tests of this package build once for all of them.
var builtDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "reel-built")
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	builtDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
