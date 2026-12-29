package ship

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Since compares a commit of the project at root with Reel's copy of its default branch, as the copy
// is now: nothing is fetched and no forge is asked. documents are the paths and the hashes of those
// to look up on the branch. The person's repository and the copy are only read, through a repository
// of Reel's own that borrows the objects of both.
func (r *Runtime) Since(ctx context.Context, root, base string, documents map[string]string) (forge.Since, error) {
	var none forge.Since
	if r.Forge == nil || r.Copies == nil || !filepath.IsAbs(r.Data) || !fullCommit.MatchString(base) {
		return none, refuse(executors.Configuration, "the runtime has no forge or keeps no copies, or the run names no commit")
	}
	git, err := opened(root)
	if err != nil {
		return none, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, err := r.origin(ctx, git, root)
	switch {
	case errors.Is(err, ErrNoRepository) && ctx.Err() == nil:
		return forge.Since{NoRepository: true}, nil
	case err != nil:
		return none, err
	}
	tip, at, err := r.fetchedLast(ctx, git, root, repository)
	if err != nil || tip == "" {
		return none, err
	}
	since := forge.Since{Copy: true, At: at}
	dir, err := r.scratchDir("since-")
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	both, err := borrowing(ctx, git, dir, len(base), root, r.Copies.Of(root))
	if err != nil {
		return none, err
	}
	if _, err := both.run(ctx, nil, "cat-file", "-e", base+"^{commit}"); err != nil {
		return none, refuse(executors.Configuration, "neither the project nor Reel's copy has the commit %s", base)
	}
	listed := func(args ...string) ([]string, error) {
		out, err := both.run(ctx, nil, args...)
		if err != nil {
			return nil, refuse(executors.Configuration, "%w", err)
		}
		return strings.FieldsFunc(string(out), func(c rune) bool { return c == 0 }), nil
	}
	if len(documents) > 0 {
		entries, err := listed("ls-tree", "-r", "-z", "--full-tree", tip)
		if err != nil {
			return none, err
		}
		there := map[string]string{}
		for _, entry := range entries {
			head, path, _ := strings.Cut(entry, "\t")
			if f := strings.Fields(head); len(f) == 3 {
				there[path] = f[2]
			}
		}
		for path, object := range documents {
			if there[path] != object {
				since.Documents = append(since.Documents, path)
			}
		}
		slices.Sort(since.Documents)
	}
	parted, err := both.text(ctx, "merge-base", base, tip)
	var exit *exec.ExitError
	// git says 1 when they share no history.
	if errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
		return since, nil
	}
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	count, err := both.text(ctx, "rev-list", "--count", base+".."+tip)
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	since.Related = true
	if since.Commits, err = strconv.Atoi(count); err != nil {
		return none, refuse(executors.Unknown, "git did not count the commits")
	}
	if since.Files, err = listed("diff-tree", "-r", "-z", "--no-renames", "--name-only", parted, tip); err != nil {
		return none, err
	}
	return since, nil
}

// Fetched is the tip of Reel's copy of the default branch of the project at root, as it was fetched last, "" with no
// copy of the repository that is its origin now. Nothing is fetched and no forge is asked.
func (r *Runtime) Fetched(ctx context.Context, root string) (string, error) {
	if r.Forge == nil || r.Copies == nil {
		return "", nil
	}
	git, err := opened(root)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	repository, err := r.origin(ctx, git, root)
	switch {
	case errors.Is(err, ErrNoRepository) && ctx.Err() == nil:
		return "", nil
	case err != nil:
		return "", err
	}
	tip, _, err := r.fetchedLast(ctx, git, root, repository)
	return tip, err
}

// fetchedLast is the tip of the copy of the project at root and when it was fetched, zero where that is not known. The
// tip is "" when there is no copy of the repository.
func (r *Runtime) fetchedLast(ctx context.Context, git, root string, repository forge.Repository) (tip string, at time.Time, err error) {
	kept := r.Copies.Of(root)
	if _, err := os.Stat(filepath.Join(kept, ".git")); errors.Is(err, fs.ErrNotExist) {
		return "", at, nil
	} else if err != nil {
		return "", at, refuse(executors.Configuration, "%w", err)
	}
	mine := ofReel(git, kept)
	// Without the setting, or with that of another repository, what the copy holds counts for nothing.
	setting := func(key string) (string, error) {
		value, err := mine.text(ctx, "config", "--get", key)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
			return "", nil
		}
		return value, err
	}
	from, err := setting(fromKey)
	if err != nil {
		return "", at, refuse(executors.Configuration, "%w", err)
	}
	if !strings.HasPrefix(from, fetchedFrom(repository, "")) {
		return "", at, nil
	}
	when, err := setting(fetchedKey)
	if err != nil {
		return "", at, refuse(executors.Configuration, "%w", err)
	}
	// One that cannot be read is one that was not written.
	at, _ = time.Parse(time.RFC3339, when)
	if tip, err = mine.text(ctx, "rev-parse", "--verify", copyRef+"^{commit}"); err != nil {
		return "", at, refuse(executors.Configuration, "%w", err)
	}
	return tip, at, nil
}

// borrowing makes a bare repository of Reel's under dir that reads the objects of the repositories at
// roots and holds none of its own. hash is the length of their hashes.
func borrowing(ctx context.Context, program, dir string, hash int, roots ...string) (repo, error) {
	format := "sha1"
	if hash == 64 {
		format = "sha256"
	}
	bare := repo{program: program, dir: filepath.Join(dir, "repo"), env: isolated(dir)}
	bare.args = []string{"--git-dir=" + bare.dir}
	start := repo{program: program, dir: dir, env: bare.env}
	if _, err := start.run(ctx, nil, "init", "-q", "--bare", "--template=", "--object-format="+format, bare.dir); err != nil {
		return bare, refuse(executors.Configuration, "%w", err)
	}
	var lines strings.Builder
	for _, root := range roots {
		objects := filepath.Join(root, ".git", "objects")
		// A line of its own names each: a break would name another place.
		if strings.ContainsAny(objects, "\r\n") {
			return bare, refuse(executors.Configuration, "the project's folder has a line break in its name")
		}
		lines.WriteString(objects + "\n")
	}
	info := filepath.Join(bare.dir, "objects", "info")
	err := os.MkdirAll(info, 0o700)
	if err == nil {
		err = os.WriteFile(filepath.Join(info, "alternates"), []byte(lines.String()), 0o600)
	}
	if err != nil {
		return bare, refuse(executors.Configuration, "%w", err)
	}
	return bare, nil
}
