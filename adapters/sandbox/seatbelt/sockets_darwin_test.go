package seatbelt

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// socketAt listens on a unix socket in a folder of its own, short enough for the name of a socket,
// and answers each call with its word.
func socketAt(t *testing.T, name, word string) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "reel")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, word+"\n")
			_ = c.Close()
		}
	}()
	return path
}

// A conversation is let to one unix socket, its own, and no other: not to the daemon's.
func TestOneUnixSocketIsOpened(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	own, daemon, tools := socketAt(t, "own.sock", "own"), socketAt(t, "reel.sock", "daemon"), socketAt(t, "tools.sock", "tools")
	connect := `/usr/bin/nc -U -w 2 "$1" </dev/null`

	for _, path := range []string{own, daemon, tools} {
		if out, err := f.plain(connect, path); err != nil {
			t.Fatalf("control: %s cannot be reached: %v %s", filepath.Base(path), err, out)
		}
		if out, err := f.inside(f.limits(), connect, path); err == nil {
			t.Errorf("with no socket named, %s was reached: %s", filepath.Base(path), out)
		}
	}

	limits := f.limits()
	limits.Sockets = []string{own}
	if out, err := f.inside(limits, connect, own); err != nil || string(out) != "own\n" {
		t.Errorf("the named socket was not reached: %v %q", err, out)
	}
	for _, path := range []string{daemon, tools} {
		if out, err := f.inside(limits, connect, path); err == nil {
			t.Errorf("%s was reached beside the named socket: %s", filepath.Base(path), out)
		}
	}
}
