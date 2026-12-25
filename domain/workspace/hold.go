package workspace

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
)

// ErrGitHeld reports a project whose files under git were changed by checks in a container: nothing
// of Reel's starts git there outside a sandbox until a person has looked.
var ErrGitHeld = errors.New("git is held off the project: what git runs changed while its checks ran; look at the files in the project's settings, then press \"I have looked\"")

// held are the projects' folders, as they really lie, that git is held off. It is one of the
// process, since everything that starts git has to ask it; the daemon fills it from its store.
var held = struct {
	sync.RWMutex
	roots map[string]bool
}{roots: map[string]bool{}}

// HoldGit holds git off a project's folder and off the trees beside it.
func HoldGit(root string) {
	held.Lock()
	defer held.Unlock()
	held.roots[lies(root)] = true
}

// ReleaseGit is a person's word that they have looked.
func ReleaseGit(root string) {
	held.Lock()
	defer held.Unlock()
	delete(held.roots, lies(root))
}

// GitHeld fails with ErrGitHeld for dir in a held project, or in a tree beside one. Whoever starts
// git outside a sandbox asks it first.
func GitHeld(dir string) error {
	held.RLock()
	defer held.RUnlock()
	if len(held.roots) == 0 {
		return nil
	}
	dir = lies(dir)
	for root := range held.roots {
		for _, in := range []string{root, root + ".worktrees"} {
			if dir == in || strings.HasPrefix(dir, in+string(filepath.Separator)) {
				return fmt.Errorf("%s: %w", root, ErrGitHeld)
			}
		}
	}
	return nil
}

// lies is a path as it really lies: what of it is there with its links resolved, the rest as written.
func lies(at string) string {
	at = filepath.Clean(at)
	if real, err := filepath.EvalSymlinks(at); err == nil {
		return real
	}
	parent := filepath.Dir(at)
	if parent == at {
		return at
	}
	return filepath.Join(lies(parent), filepath.Base(at))
}
