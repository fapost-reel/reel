package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/internal/putfile"
)

// lastGood is where the program that last served the data directory is kept, so that records that
// were put back after a failed migration have something to open them with: "make build" writes over
// the program the person had.
func lastGood(data string) string { return filepath.Join(data, "last-good", "reel") }

// keepLastGood puts a copy of the program at path in place of the one kept, unless it is the same
// build already. On APFS the copy is a clone, which takes next to no room and time.
func keepLastGood(data, program string) (err error) {
	if program, err = filepath.EvalSymlinks(program); err != nil {
		return err
	}
	kept := lastGood(data)
	// Commits tell two builds of a changed tree apart no more than their names do, the bytes do.
	if same, err := sameContent(program, kept); err != nil || same {
		return err
	}
	dir := filepath.Dir(kept)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return putfile.Program(program, kept)
}

// sameContent reports whether two files hold the same bytes; a second one that is not there holds
// none.
func sameContent(a, b string) (bool, error) {
	second, err := os.Open(b)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer second.Close()
	first, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer first.Close()
	one, err := first.Stat()
	if err != nil {
		return false, err
	}
	two, err := second.Stat()
	if err != nil || one.Size() != two.Size() {
		return false, err
	}
	x, y := make([]byte, 1<<16), make([]byte, 1<<16)
	for {
		n, err := io.ReadFull(first, x)
		if _, other := io.ReadFull(second, y[:n]); other != nil && n > 0 {
			return false, other
		}
		if !bytes.Equal(x[:n], y[:n]) {
			return false, nil
		}
		switch {
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return true, nil
		case err != nil:
			return false, err
		}
	}
}

// withLastGood adds to a failed migration the program that can open the records as they were.
func withLastGood(o options, err error) error {
	var failed *sqlite.MigrationError
	if !errors.As(err, &failed) || failed.Copy == "" || failed.Return != nil {
		return err
	}
	kept := lastGood(o.data)
	if _, missing := os.Stat(kept); missing != nil {
		return fmt.Errorf("%w\nNo Reel that worked on them is kept yet: build the commit you ran before.", err)
	}
	line := ""
	if o.line == daemon.Next {
		line = " --next"
	}
	return fmt.Errorf("%w\nThe last Reel that worked on them is kept: run %q serve%s --data %q", err, kept, line, o.data)
}
