package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/builds"
)

const (
	fromMainName = "from-main.json"
	choiceName   = "main.json"
)

// DescribeMain writes the from-main.json of the build in dir, a file of its own as release.json is.
func DescribeMain(dir string, m builds.Main) error {
	return writeJSON(filepath.Join(dir, fromMainName), m)
}

// readMain is nil for a folder with no from-main.json.
func readMain(dir string) (*builds.Main, error) {
	content, err := os.ReadFile(filepath.Join(dir, fromMainName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var m builds.Main
	if err == nil {
		err = json.Unmarshal(content, &m)
	}
	if err == nil && !name.MatchString(m.Holds) {
		err = fmt.Errorf("%s of %s names no build", fromMainName, dir)
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// choice is what main.json holds: whether the person chose that this Mac follows main. It is no record of the database, which
// may be put back as it was, and not in builds.json, from which an older parent drops what it does not know.
type choice struct {
	Version int       `json:"version"`
	Follows bool      `json:"follows"`
	At      time.Time `json:"at"`
}

// Choice is the path of main.json.
func (f Folder) Choice() string { return filepath.Join(f.Data, choiceName) }

// FollowsMain reports whether the person chose main. A file that cannot be read is an error, and no choice.
func (f Folder) FollowsMain() (bool, error) {
	content, err := os.ReadFile(f.Choice())
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	var c choice
	if err == nil {
		err = json.Unmarshal(content, &c)
	}
	if err == nil && c.Version != version {
		err = fmt.Errorf("it is of version %d, this Reel reads %d", c.Version, version)
	}
	if err != nil {
		return false, fmt.Errorf("%s cannot be read: %w", f.Choice(), err)
	}
	return c.Follows, nil
}

// FollowMain writes the person's choice whole or not at all. The build that runs alone calls it.
func (f Folder) FollowMain(follows bool, at time.Time) error {
	return writeJSON(f.Choice(), choice{Version: version, Follows: follows, At: at})
}
