package foldergit

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoRepository reports a folder that stands in no git repository.
var ErrNoRepository = errors.New("no git repository")

// Layout is where the parts of a repository lie, each as a real path.
type Layout struct {
	// Top is the folder of the files, "" for a bare repository.
	Top string
	// Git holds HEAD and the index of this checkout, Common what all checkouts share. They are one
	// folder unless this is a linked worktree.
	Git, Common string
}

// Find reads the layout of the repository root stands in, as git would, and starts nothing: git
// could not be asked without reading the folder's settings.
func Find(root string) (Layout, error) {
	at, err := filepath.Abs(root)
	if err == nil {
		at, err = filepath.EvalSymlinks(at)
	}
	if err != nil {
		return Layout{}, fmt.Errorf("%w at %s: %w", ErrNoRepository, root, err)
	}
	for dir := at; ; dir = filepath.Dir(dir) {
		dot := filepath.Join(dir, ".git")
		info, err := os.Stat(dot)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return Layout{}, err
		case info.IsDir():
			// One that is no repository is passed over, as git passes it.
			if isGitDir(dot) {
				return layout(dir, dot)
			}
		default:
			named, err := pointed(dot, "gitdir: ")
			if err != nil {
				return Layout{}, err
			}
			if !isGitDir(named) {
				return Layout{}, fmt.Errorf("%s names no repository: %s", dot, named)
			}
			return layout(dir, named)
		}
		// Reel's own bare repositories are read at their top, never from below.
		if dir == at && has(dir, "HEAD") && has(dir, "objects") && has(dir, "refs") {
			return layout("", dir)
		}
		if dir == filepath.Dir(dir) {
			return Layout{}, fmt.Errorf("%w at %s", ErrNoRepository, root)
		}
	}
}

func layout(top, git string) (Layout, error) {
	git, err := filepath.EvalSymlinks(git)
	if err != nil {
		return Layout{}, err
	}
	common := git
	if has(git, "commondir") {
		if common, err = pointed(filepath.Join(git, "commondir"), ""); err == nil {
			common, err = filepath.EvalSymlinks(common)
		}
		if err != nil {
			return Layout{}, err
		}
	}
	return Layout{Top: top, Git: git, Common: common}, nil
}

// has reports an entry that is there, also one that cannot be looked at: git then says why.
func has(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return !errors.Is(err, fs.ErrNotExist)
}

func isGitDir(dir string) bool {
	return has(dir, "HEAD") && (has(dir, "commondir") || has(dir, "objects") && has(dir, "refs"))
}

// pointed is the path a file of one line names, relative to the file's folder.
func pointed(file, prefix string) (string, error) {
	content, err := readSmall(file)
	if err != nil {
		return "", err
	}
	path, found := strings.CutPrefix(strings.TrimRight(string(content), "\r\n"), prefix)
	if !found || path == "" {
		return "", fmt.Errorf("%s names no folder", file)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(file), path)
	}
	return path, nil
}

// readSmall reads a file of a folder a person chose: not one that never ends, as a pipe or a device
// would not.
func readSmall(file string) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, fmt.Errorf("%s is not a file of settings: it is no plain file, or over 1 MB", file)
	}
	return os.ReadFile(file)
}
