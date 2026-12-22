package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The demo writes runs that never happened, so it must never reach the person's own database,
// under whatever name that is given.

// written are the files and folders of a data directory that the demo writes into. Any of them
// may be a link.
var written = []string{".", "reel.db", "reel.db-wal", "reel.db-shm", "artifacts", "projects", "trees"}

// refuse fails when something the demo would write in dir lies in real.
func refuse(dir, real string) error {
	target, err := resolved(real)
	if err != nil {
		return err
	}
	for _, name := range written {
		path, err := resolved(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if within(path, target) {
			return fmt.Errorf("%s is in the real data directory %s; give the demo a directory of its own", filepath.Join(dir, name), real)
		}
	}
	return nil
}

// within compares without case, because the disk of a Mac usually does, and also asks the system
// whether a folder on the way is the same one, for the spellings a comparison misses.
func within(path, dir string) bool {
	lower, under := strings.ToLower(path), strings.ToLower(dir)
	if lower == under || strings.HasPrefix(lower, under+string(filepath.Separator)) {
		return true
	}
	target, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for {
		if info, err := os.Stat(path); err == nil && os.SameFile(info, target) {
			return true
		}
		up := filepath.Dir(path)
		if up == path {
			return false
		}
		path = up
	}
}

// resolved is where an absolute path leads, links followed, whether or not anything is there yet:
// a link to a directory that does not exist would still be written through.
func resolved(path string) (string, error) {
	const hops = 40
	at := string(filepath.Separator)
	rest := strings.Split(filepath.Clean(path), string(filepath.Separator))
	for followed := 0; len(rest) > 0; {
		next := filepath.Join(at, rest[0])
		rest = rest[1:]
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			at = next
			continue
		}
		if followed++; followed > hops {
			return "", fmt.Errorf("%s: too many links", path)
		}
		to, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(at, to)
		}
		at = string(filepath.Separator)
		rest = append(strings.Split(filepath.Clean(to), string(filepath.Separator)), rest...)
	}
	return at, nil
}
