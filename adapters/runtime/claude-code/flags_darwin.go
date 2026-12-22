package claudecode

import "syscall"

// clearFlags lets a file flagged as unchangeable be removed.
func clearFlags(path string) { _ = syscall.Chflags(path, 0) }
