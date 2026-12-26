package workspace

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ErrNoHomeTool reports a tool that cannot be opened: no version of that name lies there, or it is not
// a plain folder of its own.
var ErrNoHomeTool = errors.New("there is no such version in the home folder")

// HomeManager is a program that keeps versions of a tool in the person's home folder.
type HomeManager struct {
	// Name is the manager's, Program what its versions are versions of, Place their folder under the
	// home folder.
	Name, Program, Place string
}

// homeManagers are all whose versions a person can allow. A manager whose folder holds logins beside its
// versions, or whose tool needs more of the home folder than its own version, is not added as a line.
var homeManagers = []HomeManager{
	{Name: "nvm", Program: "Node", Place: ".nvm/versions/node"},
	{Name: "pyenv", Program: "Python", Place: ".pyenv/versions"},
}

// HomeManagers are the managers in the order they are shown.
func HomeManagers() []HomeManager { return slices.Clone(homeManagers) }

// HomeTool is one version that a manager keeps in the home folder: names, never a path.
type HomeTool struct{ Manager, Version string }

func (t HomeTool) String() string { return t.Manager + "/" + t.Version }

// homeVersion has no separator and does not begin with a dot, so it names nothing but an entry of the
// manager's folder.
var homeVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,79}$`)

// Of is the tool's manager. Its error says that the names cannot be those of a tool.
func (t HomeTool) Of() (HomeManager, error) {
	at := slices.IndexFunc(homeManagers, func(m HomeManager) bool { return m.Name == t.Manager })
	switch {
	case at < 0:
		return HomeManager{}, fmt.Errorf("%q is no manager Reel knows", t.Manager)
	case !homeVersion.MatchString(t.Version):
		return HomeManager{}, fmt.Errorf("%q is no name of a version", t.Version)
	}
	return homeManagers[at], nil
}

// HomeTools are the tools a project's record names, parted by spaces, one of each manager at the most.
func HomeTools(record string) ([]HomeTool, error) {
	var out []HomeTool
	for _, word := range strings.Fields(record) {
		manager, version, _ := strings.Cut(word, "/")
		t := HomeTool{Manager: manager, Version: version}
		if _, err := t.Of(); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(out, func(o HomeTool) bool { return o.Manager == manager }) {
			return nil, fmt.Errorf("two versions of %s are named", manager)
		}
		out = append(out, t)
	}
	return out, nil
}

// HomeFolder is what a tool is opened by: real folders of its own version alone.
type HomeFolder struct {
	// Bin is where its programs lie, one of Read.
	Bin string
	// Read are for Limits.Tools.
	Read []string
}

// HomeShelf finds the tools of the managers in the person's home folder.
//
// It may find fewer than there are. It gives only folders inside the version's own, with no link on the
// way from the home folder, and reads nothing but the names of folders. It never gives the home folder,
// one above it or the manager's own.
type HomeShelf interface {
	// Versions are the versions of a manager that Open would open, the newest first; none where the
	// manager is not there.
	Versions(manager string) ([]string, error)
	// Open checks a tool as it lies now. An error of a tool that cannot be opened wraps ErrNoHomeTool.
	Open(HomeTool) (HomeFolder, error)
}
