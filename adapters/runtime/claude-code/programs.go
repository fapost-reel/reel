package claudecode

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

var _ workspace.Programs = (*Runtime)(nil)

// programTime is how long a program has to say its version, the start of the sandbox included: a start
// by hand waits for it.
const programTime = 10 * time.Second

// programPrefix begins the name of a question.
const programPrefix = "program-"

var plainProgram = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// versionLine begins with a version, after one word at most, as "PHP 8.4.1" does.
var versionLine = regexp.MustCompile(`^(?:\S+ )?v?\d+\.\d+\.\d+`)

// askVersion tells "not there" from a program that does not start, which ends it with an error.
const askVersion = `at=$(whence -p -- "$1") || { print -r -- absent; exit 0; }; print -r -- found; exec "$at" --version`

// ProgramVersion asks a program for its version in the sandbox, by the shell and the PATH of a check,
// with no project, no network and no token. tools are those of the home folder that the project's checks get.
func (r *Runtime) ProgramVersion(ctx context.Context, program string, tools []workspace.HomeTool) (said string, found bool, err error) {
	if r.Sandbox == nil || !filepath.IsAbs(r.Data) {
		return "", false, misconfigured("the runtime has no sandbox or no data directory")
	}
	if !plainProgram.MatchString(program) {
		return "", false, misconfigured("%q is no name of a program", program)
	}
	folders, err := r.open(tools)
	if err != nil {
		return "", false, misconfigured("%w", err)
	}
	r.asking.Lock()
	defer r.asking.Unlock()
	cli, home, err := r.locate()
	if err != nil && home == "" {
		return "", false, err
	}
	name := program
	switch {
	case err != nil:
		// Without Claude Code the other programs are still there to be asked. A check's PATH begins
		// with the folder of the CLI, so a folder it has anyway stands for it and the order stays.
		cli = "/bin/claude"
	case program == "claude":
		// A stage starts the CLI by its path: an installed one lies under the number of its version,
		// where no search by name finds it.
		name = cli
	}
	all := filepath.Join(r.Data, "programs")
	if err := r.clearPrograms(ctx, all); err != nil {
		return "", false, fmt.Errorf("what an earlier question left cannot be cleared: %w", err)
	}
	id := programPrefix + rand.Text()
	defer func() {
		// What cannot be proved stopped, or removed, the next question meets again.
		err = errors.Join(err, r.clearPrograms(context.WithoutCancel(ctx), all))
	}()
	tree, state := filepath.Join(all, id, "tree"), filepath.Join(all, id, "state")
	for _, dir := range []string{tree, filepath.Join(state, "tmp"), filepath.Join(state, filepath.Dir(loginFile))} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, err
		}
	}
	// The sandbox knows real paths only.
	if tree, err = filepath.EvalSymlinks(tree); err != nil {
		return "", false, err
	}
	state = filepath.Join(filepath.Dir(tree), "state")
	root, err := os.OpenRoot(state)
	if err != nil {
		return "", false, err
	}
	defer root.Close()
	bins, err := toolPath(root, state, folders)
	if err != nil {
		return "", false, err
	}
	if err := root.WriteFile(loginFile, loginText(cli, bins...), 0o600); err != nil {
		return "", false, err
	}

	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.programLimit, programTime))
	defer cancel()
	if err := r.Sandbox.Check(ctx); err != nil {
		return "", false, misconfigured("the sandbox does not work here: %w", err)
	}
	limits := r.limits(id, cli, home, tree, state)
	limits.Hosts = nil
	for _, f := range folders {
		limits.Tools = append(limits.Tools, f.Read...)
	}
	out, err := r.Sandbox.Run(ctx, limits, workspace.Command{
		Path: "/bin/zsh", Args: []string{"-lc", askVersion, "zsh", name}, Env: nodeEnv(cli, home, state, bins...),
	})
	if err != nil {
		return "", false, fmt.Errorf("%s does not say its version: %w", program, err)
	}
	// Some programs warn before they say their version, PHP among them: the answer is the line that
	// begins with one, and where no line does, the first.
	first := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case !found && line == "absent":
			return "", false, nil
		case !found:
			found = line == "found"
		case versionLine.MatchString(line):
			return short(line), true, nil
		case first == "":
			first = line
		}
	}
	if first != "" {
		return short(first), true, nil
	}
	return "", false, fmt.Errorf("%s said nothing of its version", program)
}

// clearPrograms stops and removes what a question left, this one or one of a Reel that was killed.
func (r *Runtime) clearPrograms(ctx context.Context, all string) error {
	entries, err := os.ReadDir(all)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	left := []error{err}
	for _, e := range entries {
		// Finder leaves a file of its own in any folder it shows.
		if !strings.HasPrefix(e.Name(), programPrefix) {
			continue
		}
		if err := r.stop(ctx, e.Name()); err != nil {
			left = append(left, err)
			continue
		}
		left = append(left, removeState(filepath.Join(all, e.Name())))
	}
	return errors.Join(left...)
}
