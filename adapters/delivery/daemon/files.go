package daemon

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// ErrRunning says that another daemon holds the data directory.
var ErrRunning = errors.New("daemon: another reel serve already runs")

// DemoMark is the file in a data directory that holds a demo's runs. No daemon carries runs out
// there: the demo leads its own, with an executor that is none.
const DemoMark = "demo"

// What the daemon keeps in the data directory besides the database. Being able to enter the
// directory is what lets a program give the daemon commands.
const (
	socketName = "reel.sock"
	// toolsSocketName is the socket of an agent's tools: another file, so that a sandbox can be given
	// it and not the one that gives a way into the page.
	toolsSocketName = "tools.sock"
	lockName        = "reel.lock"
)

// socketPath is where the socket of a data directory is. The system keeps a socket's path in a
// short field, and says only "invalid argument" about a longer one.
func socketPath(dir string) (string, error) { return pathOf(dir, socketName) }

func pathOf(dir, name string) (string, error) {
	path := filepath.Join(dir, name)
	// The size of the field, which a path must be shorter than.
	if most := len(syscall.RawSockaddrUnix{}.Path) - 1; len(path) > most {
		return "", fmt.Errorf("daemon: the path of the socket %s is too long: %d bytes, and a unix socket takes %d; use a shorter data directory", path, len(path), most)
	}
	return path, nil
}

// ownerOnly creates the data directory, or checks that nobody but its owner gets into it.
func ownerOnly(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if open := info.Mode().Perm() & 0o077; open != 0 {
		return fmt.Errorf("daemon: others may get into %s (mode %04o), and whoever gets in can command Reel; run: chmod 700 %q", dir, info.Mode().Perm(), dir)
	}
	return nil
}

// lockDir takes the data directory for this process. The system gives the lock up when the process
// ends, however it ends; the file stays.
func lockDir(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w on %s", ErrRunning, dir)
		}
		return nil, fmt.Errorf("daemon: cannot lock %s: %w", f.Name(), err)
	}
	return func() { _ = f.Close() }, nil
}

// Free returns ErrRunning while a daemon holds the data directory, also one that serves no more and
// is still ending.
func Free(dir string) error {
	// Who holds a directory made the file first, and whoever asks writes nothing there.
	if _, err := os.Stat(filepath.Join(dir, lockName)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := lockDir(dir)
	if err != nil {
		return err
	}
	unlock()
	return nil
}

// listenSocket listens at path, over a socket a daemon that crashed left there. The caller holds
// the lock, so no living daemon owns it.
func listenSocket(path string) (net.Listener, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSocket == 0:
		return nil, fmt.Errorf("daemon: %s is not a socket, so it is not removed; move it away", path)
	default:
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	// Until here the directory alone keeps others out.
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}
