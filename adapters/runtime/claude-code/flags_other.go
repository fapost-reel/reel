//go:build !darwin

package claudecode

// clearFlags does nothing: only macOS lets a file's owner flag it.
func clearFlags(string) {}
