// Package putfile puts a file in place whole: written under another name, made to survive a crash,
// and only then given its own.
package putfile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Bytes writes content to path.
func Bytes(path string, content []byte, mode fs.FileMode) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	_, err = file.Write(content)
	if err = errors.Join(err, file.Chmod(mode), file.Sync(), file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	return sync(filepath.Dir(path))
}

// Program copies the program at from to path, runnable by its owner alone. On APFS the copy is a
// clone, which takes next to no room and time.
func Program(from, path string) (err error) {
	dir := filepath.Dir(path)
	// A name of this process's own: the page and a command may copy at once.
	partial := filepath.Join(dir, "."+filepath.Base(path)+"."+strconv.Itoa(os.Getpid())+".partial")
	if err := os.Remove(partial); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(partial)
		}
	}()
	if clone(from, partial) != nil {
		if err := Copy(from, partial); err != nil {
			return err
		}
	}
	if err := os.Chmod(partial, 0o700); err != nil {
		return err
	}
	// The name is given only to content that would survive a crash.
	if err := sync(partial); err != nil {
		return err
	}
	if err := os.Rename(partial, path); err != nil {
		return err
	}
	return sync(dir)
}

// Copy writes a copy of from to a file that is not there yet, open to its owner alone.
func Copy(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func sync(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
