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
	// Command is set where a version is one program and not a folder of its own: the name it is started
	// by. A version is then that name and the two or three digits of its number.
	Command string
}

// homeManagers are all whose versions a person can allow. A manager whose folder holds logins beside its
// versions, or whose tool needs more of the home folder than its own version, is not added as a line.
// Herd keeps each PHP as one file beside composer, a mail server and coding tools: the file alone is
// opened.
var homeManagers = []HomeManager{
	{Name: "nvm", Program: "Node", Place: ".nvm/versions/node"},
	{Name: "pyenv", Program: "Python", Place: ".pyenv/versions"},
	{Name: "herd", Program: "PHP", Place: "Library/Application Support/Herd/bin", Command: "php"},
}

// HomeManagers are the managers in the order they are shown.
func HomeManagers() []HomeManager { return slices.Clone(homeManagers) }

// HomeTool is one version that a manager keeps in the home folder: names, never a path.
type HomeTool struct{ Manager, Version string }

func (t HomeTool) String() string { return t.Manager + "/" + t.Version }

// homeVersion has no separator and does not begin with a dot, so it names nothing but an entry of the
// manager's folder.
var homeVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,79}$`)

// versionNumber is what follows the command in the name of a single program.
var versionNumber = regexp.MustCompile(`^[0-9]{2,3}$`)

// HomeManagerOf is the manager of a name, for what asks about no version of its.
func HomeManagerOf(name string) (HomeManager, error) {
	at := slices.IndexFunc(homeManagers, func(m HomeManager) bool { return m.Name == name })
	if at < 0 {
		return HomeManager{}, fmt.Errorf("%q is no manager Reel knows", name)
	}
	return homeManagers[at], nil
}

// Of is the tool's manager. Its error says that the names cannot be those of a tool.
func (t HomeTool) Of() (HomeManager, error) {
	m, err := HomeManagerOf(t.Manager)
	if err != nil {
		return HomeManager{}, err
	}
	if !homeVersion.MatchString(t.Version) {
		return HomeManager{}, fmt.Errorf("%q is no name of a version", t.Version)
	}
	if number, is := strings.CutPrefix(t.Version, m.Command); m.Command != "" && (!is || !versionNumber.MatchString(number)) {
		return HomeManager{}, fmt.Errorf("%q is no name of a version of %s", t.Version, m.Name)
	}
	return m, nil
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

// HomeFolder is what a tool is opened by: real folders of its own version alone, or its one file.
type HomeFolder struct {
	// Bin is where its programs lie, one of Read, "" for a version that is one program.
	Bin string
	// Program is the file of a version that is one program, one of Read, and Command the name it is
	// started by.
	Program, Command string
	// Read are for Limits.Tools.
	Read []string
}

// HomeShelf finds the tools of the managers in the person's home folder.
//
// It may find fewer than there are. It gives only folders inside the version's own, or the one file of a
// version that is a single program, with no link on the way from the home folder, and reads nothing but
// names and what an entry is. It never gives the home folder, one above it or the manager's own.
type HomeShelf interface {
	// Versions are the versions of a manager that Open would open, the newest first; none where the
	// manager is not there.
	Versions(manager string) ([]string, error)
	// Open checks a tool as it lies now. An error of a tool that cannot be opened wraps ErrNoHomeTool.
	Open(HomeTool) (HomeFolder, error)
}
