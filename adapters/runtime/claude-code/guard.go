package claudecode

// A check in a container writes what the container mounts, so what git runs and Reel reads is
// compared around it. How those files stood is written down first: a Reel that dies in between
// compares them at its next start.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// guard is how the guarded files stood before the checks of an attempt.
type guard struct {
	Repository string            `json:"repository"`
	Tree       string            `json:"tree"`
	Files      map[string]string `json:"files"`
}

func (r *Runtime) guardPath(attempt string) string {
	return filepath.Join(r.Data, "guards", attempt+".json")
}

// keepGuard writes a record to the disk, whole or not at all.
func (r *Runtime) keepGuard(attempt string, g guard) error {
	content, err := json.Marshal(g)
	if err != nil {
		return err
	}
	dir := filepath.Dir(r.guardPath(attempt))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(content)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), r.guardPath(attempt)); err != nil {
		return err
	}
	folder, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

func (r *Runtime) dropGuard(attempt string) error {
	r.guarding.Delete(attempt)
	if err := os.Remove(r.guardPath(attempt)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// CompareGuards compares what is left written down of earlier attempts, and tells Tampered of a
// difference. A record is removed once that was kept and no process of its attempt is left; one with a
// process that may still run is compared again the next time.
func (r *Runtime) CompareGuards(ctx context.Context) error {
	entries, err := os.ReadDir(filepath.Join(r.Data, "guards"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, entry := range entries {
		attempt, ok := strings.CutSuffix(entry.Name(), ".json")
		// An attempt of this process compares its own.
		if _, live := r.guarding.Load(attempt); !ok || live {
			continue
		}
		var g guard
		content, err := os.ReadFile(r.guardPath(attempt))
		if err == nil {
			err = json.Unmarshal(content, &g)
		}
		if err != nil {
			failed = append(failed, err)
			continue
		}
		// Asked before the comparison: what a process writes after it is compared the next time.
		alive, unknown := r.Sandbox.Alive(ctx, attempt)
		now := guardedFiles(g.Tree, g.Repository)
		// A tree that is gone since is no change: nothing runs git there.
		if _, err := os.Lstat(g.Tree); errors.Is(err, fs.ErrNotExist) {
			maps.DeleteFunc(g.Files, func(name, _ string) bool { return strings.HasPrefix(name, "<tree>/") })
		}
		if changed := changedSince(g.Files, now); len(changed) > 0 {
			if r.Tampered == nil {
				failed = append(failed, errors.New("what git runs changed during a check, and nobody is told"))
				continue
			}
			if err := r.Tampered(ctx, g.Repository, changed); err != nil {
				failed = append(failed, err)
				continue
			}
			// Told once: what is compared from here is what changes from here.
			g.Files = now
			if err := r.keepGuard(attempt, g); err != nil {
				failed = append(failed, err)
				continue
			}
		}
		if !alive && unknown == nil {
			failed = append(failed, r.dropGuard(attempt))
		}
	}
	return errors.Join(failed...)
}
