package claudecode

import (
	"io/fs"
	"syscall"
	"time"
)

// touched is when a file was last written, renamed or made. Unlike the time of its content no program sets it.
func touched(info fs.FileInfo) time.Time {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Ctimespec.Unix())
	}
	return time.Now()
}
