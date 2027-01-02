// Package local keeps the builds of Reel in the data directory and starts them as child processes.
//
// The folder holds one folder for each build, builds/<commit>/ with its program, build.json,
// release.json where the build is a release, from-main.json where it was made to follow main, and what it said when it was last started (start.log),
// and builds.json, which says which build is the current one. Whoever holds parent.lock alone writes builds.json.
package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/release"
)

const (
	buildsName  = "builds"
	stateName   = "builds.json"
	parentName  = "parent.lock"
	programName = "reel"
	buildName   = "build.json"
	releaseName = "release.json"
	logName     = "start.log"
	version     = 1
)

// ErrHeld says that another process is the parent of this data directory.
var ErrHeld = errors.New("another reel serve runs this data directory's builds")

// Folder are the builds of one data directory.
type Folder struct{ Data string }

// State is the path of builds.json.
func (f Folder) State() string { return filepath.Join(f.Data, stateName) }

// Builds is the folder of the builds.
func (f Folder) Builds() string { return filepath.Join(f.Data, buildsName) }

// Dir is the folder of one build.
func (f Folder) Dir(commit string) string { return filepath.Join(f.Builds(), commit) }

// Log is what a build said when it was last started.
func (f Folder) Log(commit string) string { return filepath.Join(f.Dir(commit), logName) }

var name = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]*$`)

// Program is the program of a build. It is an error when it is not there.
func (f Folder) Program(commit string) (string, error) {
	if !name.MatchString(commit) {
		return "", fmt.Errorf("%q is no commit of a build", commit)
	}
	path := filepath.Join(f.Dir(commit), programName)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("the program of the build %s is missing: %w", commit, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 {
		return "", fmt.Errorf("the program of the build %s is not a program: %s", commit, path)
	}
	return path, nil
}

// Load reads builds.json. ok is false when there is none; a file that cannot be read is an error
// that names it, and nothing is guessed from it.
func (f Folder) Load() (s builds.State, ok bool, err error) {
	content, err := os.ReadFile(f.State())
	if errors.Is(err, fs.ErrNotExist) {
		return builds.State{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal(content, &s)
	}
	switch {
	case err != nil:
		return builds.State{}, false, fmt.Errorf("%s cannot be read: %w", f.State(), err)
	case s.Version != version:
		return builds.State{}, false, fmt.Errorf("%s cannot be read: it is of version %d, this Reel reads %d", f.State(), s.Version, version)
	case !name.MatchString(s.Current):
		return builds.State{}, false, fmt.Errorf("%s cannot be read: it names no current build", f.State())
	}
	return s, true, nil
}

// Save writes builds.json whole or not at all. Only the holder of the parent's lock calls it.
func (f Folder) Save(s builds.State) error {
	s.Version = version
	return writeJSON(f.State(), s)
}

// Read reads the build.json of one build, and the release.json and from-main.json beside it where they are there.
func (f Folder) Read(commit string) (b builds.Build, err error) {
	content, err := os.ReadFile(filepath.Join(f.Dir(commit), buildName))
	if err == nil {
		err = json.Unmarshal(content, &b)
	}
	if err == nil && b.Commit != commit {
		err = fmt.Errorf("%s of %s names the commit %q", buildName, commit, b.Commit)
	}
	if err == nil {
		b.Release, err = readRelease(f.Dir(commit))
	}
	if err == nil {
		b.Main, err = readMain(f.Dir(commit))
	}
	if err == nil {
		// A file that cannot be read keeps no build from being read: the page says it.
		list, _ := f.Unfit()
		for _, u := range list {
			if u.Commit == commit {
				b.Unfit = u.Why
			}
		}
	}
	return b, err
}

// Describe writes the build.json of the build in dir.
func Describe(dir string, b builds.Build) error { return writeJSON(filepath.Join(dir, buildName), b) }

// DescribeRelease writes the release.json of the build in dir. It is a file of its own, since
// "make next", of an older Reel too, writes build.json anew.
func DescribeRelease(dir string, r builds.Release) error {
	return writeJSON(filepath.Join(dir, releaseName), r)
}

// readRelease is nil for a folder with no release.json, and an error for one that says no release.
func readRelease(dir string) (*builds.Release, error) {
	content, err := os.ReadFile(filepath.Join(dir, releaseName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var r builds.Release
	if err == nil {
		err = json.Unmarshal(content, &r)
	}
	if err == nil && (!release.Valid(r.Version) || r.Version == "0.0.0") {
		err = fmt.Errorf("%s of %s names no release: %q", releaseName, dir, r.Version)
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ReleaseBeside is the release number of the program of a build: what the release.json in its
// folder says. ok is false for a program that is not of a build that is a release.
func ReleaseBeside(program string) (string, bool) {
	real, err := filepath.EvalSymlinks(program)
	if err != nil || program == "" {
		return "", false
	}
	dir := filepath.Dir(real)
	if _, err := os.Stat(filepath.Join(dir, buildName)); err != nil {
		return "", false
	}
	r, err := readRelease(dir)
	if err != nil || r == nil {
		return "", false
	}
	return r.Version, true
}

// List are the builds there are. A folder that is not a whole build is left out.
func (f Folder) List() (out []builds.Build, err error) {
	entries, err := os.ReadDir(f.Builds())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || !name.MatchString(e.Name()) {
			continue
		}
		b, err := f.Read(e.Name())
		if err != nil {
			continue
		}
		if _, err := f.Program(b.Commit); err == nil {
			out = append(out, b)
		}
	}
	return out, nil
}

// Prune removes the builds that are not kept. Folders that are not named as a build stay.
func (f Folder) Prune(keep []string) error {
	list, err := f.List()
	if err != nil {
		return err
	}
	var failed error
	for _, b := range list {
		if !slices.Contains(keep, b.Commit) {
			failed = errors.Join(failed, os.RemoveAll(f.Dir(b.Commit)))
		}
	}
	return failed
}

// LockParent makes this process the parent of the data directory, or returns ErrHeld. The system
// gives the lock up when the process ends, however it ends.
func (f Folder) LockParent() (unlock func(), err error) {
	file, err := os.OpenFile(filepath.Join(f.Data, parentName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, fmt.Errorf("cannot lock %s: %w", file.Name(), err)
	}
	return func() { _ = file.Close() }, nil
}

// writeJSON puts a file in place whole, and only once its content would survive a crash.
func writeJSON(path string, v any) (err error) {
	content, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(file.Name())
		}
	}()
	_, err = file.Write(append(content, '\n'))
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	return Sync(filepath.Dir(path))
}

// Sync makes what a file or a folder holds survive a crash.
func Sync(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
