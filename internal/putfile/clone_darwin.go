package putfile

import "golang.org/x/sys/unix"

// clone makes to an APFS clone of from, which shares its blocks until one of them is written.
func clone(from, to string) error { return unix.Clonefile(from, to, 0) }
