//go:build !darwin

package claudecode

import (
	"io/fs"
	"time"
)

// touched is when a file was last written. Off macOS no run is made, and a file counts as new.
func touched(fs.FileInfo) time.Time { return time.Now() }
