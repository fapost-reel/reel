// Package foldergit runs git in a folder a person chose, outside the sandbox, without git reading
// that folder's settings.
//
// A repository's settings and attributes can name programs for git to start, under keys that grow
// with git's versions. So none is switched off by name. Git reads settings from the folder that the
// checkouts of a repository share: it is given a stand-in of Reel's for it, with links to the refs
// and their history, and a settings file that holds only the few keys that are data. The folder's
// own settings and hooks are not there to be read.
package foldergit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/fapost-reel/reel/domain/workspace"
)

// linked are the entries of the shared folder git reads or writes in the stand-in's place. It is a
// list of what is wanted: an entry nobody thought of is not there.
var linked = []string{"info", "logs", "packed-refs", "refs", "reftable", "shallow", "worktrees"}

// Folder is git's view of a repository for one use. Close removes it.
type Folder struct {
	program, root string
	env           []string
	// stand is the stand-in of the shared folder, "" where there is none.
	stand string
	held  error
	// log is the folder of the refs' history where git is to keep one and there is none yet.
	log string
}

// environment is the whole environment of git: nothing of the person's settings, nothing fetched,
// and nothing of the caller's that could point it elsewhere. It speaks English, since some of its words are read.
func environment() []string {
	return []string{
		"LC_ALL=C", "PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none",
		"GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
	}
}

// Open prepares git for root, a folder of a repository or not. It is made for each use, so that
// nothing of it goes stale.
func Open(ctx context.Context, program, root string) (*Folder, error) {
	f := &Folder{program: program, root: root, env: environment()}
	// Before anything of the folder is read; the command reports it.
	if f.held = workspace.GitHeld(root); f.held != nil {
		return f, nil
	}
	at, err := Find(root)
	if errors.Is(err, ErrNoRepository) {
		// git says so itself, and what needs no repository still works.
		f.env = append(f.env, "GIT_DIR="+os.DevNull)
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	settings, err := settingsOf(ctx, program, at)
	if err != nil {
		return nil, err
	}
	if f.stand, err = os.MkdirTemp("", "reel-git-*"); err != nil {
		return nil, err
	}
	err = os.WriteFile(filepath.Join(f.stand, "config"), written(settings), 0o600)
	for _, name := range linked {
		from := filepath.Join(at.Common, name)
		if _, missing := os.Lstat(from); err == nil && !errors.Is(missing, fs.ErrNotExist) {
			err = os.Symlink(from, filepath.Join(f.stand, name))
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	f.env = append(f.env, "GIT_DIR="+at.Git, "GIT_COMMON_DIR="+f.stand, "GIT_OBJECT_DIRECTORY="+filepath.Join(at.Common, "objects"))
	if at.Top != "" {
		f.env = append(f.env, "GIT_WORK_TREE="+at.Top)
	} else {
		// With a shared folder of its own git takes a bare repository for a linked worktree, and
		// the folder it runs in for the files.
		f.env = append(f.env, "GIT_IMPLICIT_WORK_TREE=0")
	}
	logs := at.Top != ""
	for _, s := range settings {
		if s.key == "core.logallrefupdates" {
			logs = !s.no()
		}
	}
	if logs {
		f.log = filepath.Join(at.Common, "logs")
	}
	return f, nil
}

// Command is git in the folder. A caller may add to its environment.
func (f *Folder) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, f.program, append([]string{"-C", f.root, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = slices.Clone(f.env)
	cmd.Err = cmp.Or(f.held, workspace.GitHeld(f.root), cmd.Err)
	// What git would create in the stand-in would be gone with it.
	if cmd.Err == nil && f.log != "" && len(args) > 0 && args[0] == "update-ref" {
		if err := os.Mkdir(f.log, 0o777); err == nil {
			cmd.Err = os.Symlink(f.log, filepath.Join(f.stand, "logs"))
		} else if !errors.Is(err, fs.ErrExist) {
			cmd.Err = fmt.Errorf("the history of refs cannot be kept: %w", err)
		}
	}
	return cmd
}

// Close removes the stand-in; its links are removed and not followed.
func (f *Folder) Close() {
	if f.stand != "" {
		_ = os.RemoveAll(f.stand)
	}
}
