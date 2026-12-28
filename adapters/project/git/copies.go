package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/internal/foldergit"
)

// Copies are the copies Reel keeps of the default branches of projects, each a repository of its own
// under Dir, so that a base can be had without writing the person's repository. The zero value keeps
// none.
type Copies struct{ Dir string }

var unfit = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Of is where the copy of the project at root lies, "" when none is kept. The name is for a person to
// read, and the hash of the path keeps two projects of one name apart.
func (c Copies) Of(root string) string {
	if c.Dir == "" {
		return ""
	}
	root = filepath.Clean(root)
	name := unfit.ReplaceAllString(filepath.Base(root), "-")
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(c.Dir, name[:min(len(name), 40)]+"-"+hex.EncodeToString(sum[:16]))
}

// Holding is the repository that has the commit: the person's at root when it does, else Reel's copy
// of it. Everything that reads a run's base commit asks here. ErrNotFound is said only when both
// answered that the commit is not there: a repository that cannot be read is another error.
func (c Copies) Holding(ctx context.Context, root, commit string) (string, error) {
	dir, _, err := c.holding(ctx, root, commit)
	return dir, err
}

// holding is Holding with the hash of the commit, which finding it gives: whoever reads it need not
// ask git again. The hash of a tag gives that of its commit.
func (c Copies) holding(ctx context.Context, root, commit string) (dir, sha string, err error) {
	sha, mine := resolve(ctx, root, commit)
	switch {
	case mine == nil:
		return root, sha, nil
	case c.Dir == "" || errors.Is(mine, nodes.ErrRefused):
		return "", "", mine
	}
	// The copy may have what the person's repository does not give, for whatever reason.
	dir = c.Of(root)
	// Named outright: from a copy that lacks its .git, git would look in the folders above. A copy
	// that is damaged or gone has no commit.
	info, err := os.Stat(filepath.Join(dir, ".git"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", "", err
	case info.IsDir():
		// A .git that is no repository would be passed over for one above, which says nothing of the
		// copy.
		if !own(dir) {
			if err := (Copies{}).Readable(dir, commit); err != nil {
				return "", "", fmt.Errorf("%s cannot be read: %w", dir, err)
			}
			break
		}
		_, err := git(ctx, dir, nil, "cat-file", "-e", commit+"^{commit}")
		var exit *exec.ExitError
		if err == nil {
			sha, err = resolve(ctx, dir, commit)
			return dir, sha, err
		}
		// git said no, as for a commit or a repository that is not there. A signal is no answer.
		if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() < 0 {
			return "", "", errors.Join(ctx.Err(), err)
		}
		if unread := unreadable(dir, commit, err); unread != nil {
			return "", "", unread
		}
	}
	switch {
	case ctx.Err() != nil:
		return "", "", ctx.Err()
	case !errors.Is(mine, nodes.ErrNotFound):
		return "", "", mine
	}
	return "", "", fmt.Errorf("%w: there is no commit %s in %s or in Reel's copy of its default branch", nodes.ErrNotFound, commit, root)
}

// own reports that dir is the top of a repository of its own.
func own(dir string) bool {
	at, err := foldergit.Find(dir)
	real, evaluated := filepath.EvalSymlinks(dir)
	return err == nil && evaluated == nil && at.Top == real
}

// Readable fails when what the repository at dir stores cannot be read: its packs, and the loose
// file of the commit when one is named. git says of those only that an object is not there.
func (Copies) Readable(dir, commit string) error {
	stores := []string{filepath.Join(dir, ".git", "objects")}
	// What it borrows from another repository counts as well.
	borrowed, err := os.ReadFile(filepath.Join(stores[0], "info", "alternates"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(borrowed)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			if !filepath.IsAbs(line) {
				line = filepath.Join(stores[0], line)
			}
			stores = append(stores, line)
		}
	}
	open := func(path string) error {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return f.Close()
	}
	for _, store := range stores {
		entries, err := os.ReadDir(filepath.Join(store, "pack"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range entries {
			if name := e.Name(); strings.HasSuffix(name, ".pack") || strings.HasSuffix(name, ".idx") || name == "multi-pack-index" {
				if err := open(filepath.Join(store, "pack", name)); err != nil {
					return err
				}
			}
		}
		if len(commit) > 2 {
			if err := open(filepath.Join(store, commit[:2], commit[2:])); err != nil {
				return err
			}
		}
	}
	return nil
}

// unreadable is why git's no about a commit of the repository at dir cannot be taken for one, nil when
// it can. A pack it has no right to read it passes over in silence, a broken one it names.
func unreadable(dir, commit string, said error) error {
	if err := (Copies{}).Readable(dir, commit); err != nil {
		return fmt.Errorf("%s cannot be read: %w", dir, err)
	}
	if strings.Contains(said.Error(), "error: ") {
		return said
	}
	return nil
}
