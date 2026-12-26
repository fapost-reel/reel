// Package hometools finds the versions of tools that a version manager keeps in the person's home
// folder. It reads names and what an entry is, and the content of no file.
package hometools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/workspace"
)

// opened are the folders of a version that are read. What else lies there stays closed: etc holds an
// npmrc for every user of that Node, and a Python looks for a pip.conf beside its bin.
var opened = []string{"bin", "lib", "libexec", "include", "share"}

// Home is a home folder.
type Home struct {
	// Dir is the folder, the person's own when empty.
	Dir string
}

var _ workspace.HomeShelf = Home{}

func (h Home) real() (string, error) {
	dir := h.Dir
	if dir == "" {
		dir = os.Getenv("HOME")
	}
	// A daemon may be started without HOME.
	if dir == "" {
		current, err := user.Current()
		if err != nil {
			return "", err
		}
		dir = current.HomeDir
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("the home folder is not known")
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err == nil && dir == string(filepath.Separator) {
		err = errors.New("the home folder is the whole disk")
	}
	return dir, err
}

// below walks from a real folder down the names and gives the folder they lead to. A link on the way is
// refused wherever it leads: the folder then is not the one that is named.
func below(dir, names string) (string, error) {
	for _, name := range strings.Split(names, "/") {
		dir = filepath.Join(dir, name)
		info, err := os.Lstat(dir)
		switch {
		case err != nil:
			return "", err
		case info.Mode()&fs.ModeSymlink != 0:
			return "", fmt.Errorf("%s is a link, which Reel does not follow", name)
		case !info.IsDir():
			return "", fmt.Errorf("%s is not a folder", name)
		}
	}
	return dir, nil
}

// Versions are what Open would open.
func (h Home) Versions(manager string) ([]string, error) {
	m, err := workspace.HomeManagerOf(manager)
	if err != nil {
		return nil, err
	}
	home, err := h.real()
	if err != nil {
		return nil, err
	}
	place, err := below(home, m.Place)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("~/%s cannot be used: %w", m.Place, plain(err))
	}
	entries, err := os.ReadDir(place)
	if err != nil {
		return nil, fmt.Errorf("~/%s cannot be read: %w", m.Place, plain(err))
	}
	var out []string
	for _, e := range entries {
		if _, err := h.Open(workspace.HomeTool{Manager: manager, Version: e.Name()}); err == nil {
			out = append(out, e.Name())
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return newer(b, a) })
	return out, nil
}

// Open checks the tool's folder, or its one file, from the home folder down.
func (h Home) Open(tool workspace.HomeTool) (workspace.HomeFolder, error) {
	none := workspace.HomeFolder{}
	refused := func(err error) (workspace.HomeFolder, error) {
		return none, fmt.Errorf("%w: %w", workspace.ErrNoHomeTool, plain(err))
	}
	m, err := tool.Of()
	if err != nil {
		return refused(err)
	}
	home, err := h.real()
	if err != nil {
		return refused(err)
	}
	place, err := below(home, m.Place)
	if err != nil {
		return refused(err)
	}
	// The disk may take a name in letters of another case: the version is the one that is listed.
	entries, err := os.ReadDir(place)
	if err != nil {
		return refused(err)
	}
	if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == tool.Version }) {
		return none, workspace.ErrNoHomeTool
	}
	if m.Command != "" {
		file := filepath.Join(place, tool.Version)
		// Lstat: a link is no program of its own, wherever it leads.
		info, err := os.Lstat(file)
		switch {
		case err != nil:
			return refused(err)
		case !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0:
			return refused(fmt.Errorf("%s is not a file of its own that can be run", tool.Version))
		}
		return workspace.HomeFolder{Program: file, Command: m.Command, Read: []string{file}}, nil
	}
	version, err := below(place, tool.Version)
	if err != nil {
		return refused(err)
	}
	var out workspace.HomeFolder
	for _, name := range opened {
		dir, err := below(version, name)
		if err != nil {
			if name == "bin" {
				return refused(err)
			}
			continue
		}
		out.Read = append(out.Read, dir)
	}
	out.Bin = out.Read[0]
	return out, nil
}

// plain is an error without the path of the person's home folder.
func plain(err error) error {
	var at *fs.PathError
	if errors.As(err, &at) {
		return fmt.Errorf("%s: %w", filepath.Base(at.Path), at.Err)
	}
	return err
}

// newer compares two versions number by number.
func newer(a, b string) int {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	}
	return slices.CompareFunc(split(a), split(b), func(x, y string) int {
		// What is too long for a number is compared as no number.
		n, _ := strconv.Atoi(x)
		m, _ := strconv.Atoi(y)
		return n - m
	})
}
