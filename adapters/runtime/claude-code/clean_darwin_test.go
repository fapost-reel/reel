package claudecode

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// A node may flag what it leaves as unchangeable, or close the state directory itself.
func TestStateLockedByTheNodeIsRemoved(t *testing.T) {
	t.Parallel()
	const unchangeable = 0x2 // UF_IMMUTABLE
	for name, lock := range map[string]func(state string) error{
		"a flagged file":      func(state string) error { return syscall.Chflags(filepath.Join(state, "kept"), unchangeable) },
		"a flagged directory": func(state string) error { return syscall.Chflags(state, unchangeable) },
		"a closed directory":  func(state string) error { return os.Chmod(state, 0) },
	} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		dir := filepath.Join(f.runtime.Data, "state", "attempt-1")
		t.Cleanup(func() {
			_ = syscall.Chflags(dir, 0)
			_ = os.Chmod(dir, 0o700)
			_ = syscall.Chflags(filepath.Join(dir, "kept"), 0)
		})
		f.sandbox.act = func(_, state string) {
			write(t, filepath.Join(state, "kept"), "x")
			if err := lock(state); err != nil {
				t.Error(err)
			}
		}
		result(t, f.start(t))
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Errorf("%s: the state directory stayed: %v", name, err)
		}
	}
}
