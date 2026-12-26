package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/fapost-reel/reel/domain/workspace"
)

// seenScript prints a file of the container after a word of its own, so that a missing file is told
// from a docker that could not run anything.
const seenScript = `printf 'reel\n'; cat "$1" 2>/dev/null; exit 0`

// Sees compares one file of the tree as this Mac and the container read it: the word Place left in
// a placed tree, and git's index in the project's own folder, where .git is a folder that looks the
// same in every copy.
func (d *Docker) Sees(ctx context.Context, c workspace.Container, folder string, placed bool) error {
	name := ".git/index"
	if placed {
		name = workspace.Probe
	}
	mine, err := plainFile(filepath.Join(folder, filepath.FromSlash(name)))
	if err != nil || len(mine) == 0 {
		return fmt.Errorf("docker: the tree has no %s to compare: %w", name, workspace.ErrOtherCode)
	}
	host, err := d.host(ctx)
	if err != nil {
		return err
	}
	out, err := d.in(ctx, host, c.User, c.ID, seenScript, path.Join(c.Dir, name))
	if err != nil {
		return err
	}
	if theirs, ok := bytes.CutPrefix(out, []byte("reel\n")); !ok || !bytes.Equal(theirs, mine) {
		return fmt.Errorf("docker: the container %s reads another %s than this Mac: %w", c.Name, name, workspace.ErrOtherCode)
	}
	return nil
}

// plainFile reads a file that is no link: the container can write the folders it lies in.
func plainFile(at string) ([]byte, error) {
	info, err := os.Lstat(at)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("docker: %s is no file", filepath.Base(at))
	}
	file, err := os.Open(at)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, answerLimit))
}
