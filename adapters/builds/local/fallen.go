package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/fapost-reel/reel/domain/builds"
)

// fallenName is a file of the parent's own beside builds.json, from which an older parent drops what it does not know.
const fallenName = "main-parent.json"

// fallen is what it holds: the unfit builds, and how often the start of each commit was cut off.
type fallen struct {
	Version int            `json:"version"`
	Unfit   []builds.Unfit `json:"unfit,omitempty"`
	Cuts    map[string]int `json:"cuts,omitempty"`
}

func (f Folder) readFallen() (r fallen, err error) {
	path := filepath.Join(f.Data, fallenName)
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fallen{}, nil
	}
	if err == nil {
		err = json.Unmarshal(content, &r)
	}
	if err == nil && r.Version != version {
		err = fmt.Errorf("it is of version %d, this Reel reads %d", r.Version, version)
	}
	if err != nil {
		return fallen{}, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	return r, nil
}

// changeFallen writes the file with the change. One that cannot be read is begun anew. Only the holder of the parent's lock calls it.
func (f Folder) changeFallen(change func(*fallen)) error {
	r, _ := f.readFallen()
	if r.Cuts == nil {
		r.Cuts = map[string]int{}
	}
	change(&r)
	r.Version = version
	return writeJSON(filepath.Join(f.Data, fallenName), r)
}

// Unfit are the builds Reel takes no longer by itself.
func (f Folder) Unfit() ([]builds.Unfit, error) {
	r, err := f.readFallen()
	return r.Unfit, err
}

// without leaves out the mark of a commit.
func without(list []builds.Unfit, commit string) []builds.Unfit {
	return slices.DeleteFunc(list, func(u builds.Unfit) bool { return u.Commit == commit })
}

// Mark writes that a build is unfit.
func (f Folder) Mark(u builds.Unfit) error {
	return f.changeFallen(func(r *fallen) { r.Unfit = append(without(r.Unfit, u.Commit), u) })
}

// Cut counts one more start of the commit that was cut off, and says how many there were.
func (f Folder) Cut(commit string) (n int, err error) {
	err = f.changeFallen(func(r *fallen) {
		r.Cuts[commit]++
		n = r.Cuts[commit]
	})
	return n, err
}

// Clear forgets the mark and the cut off starts of a commit, which a person took and which works.
func (f Folder) Clear(commit string) error {
	return f.changeFallen(func(r *fallen) {
		r.Unfit = without(r.Unfit, commit)
		delete(r.Cuts, commit)
	})
}
