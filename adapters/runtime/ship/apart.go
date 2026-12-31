package ship

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// Apart counts how two commits of the project at root have parted: nothing is fetched and no forge is
// asked, and neither repository is written. Each commit is looked for in the person's repository and
// in Reel's copy, whichever has it.
func (r *Runtime) Apart(ctx context.Context, root, commit, tip string) (forge.Apart, error) {
	var none forge.Apart
	if !filepath.IsAbs(r.Data) || !fullCommit.MatchString(commit) || !fullCommit.MatchString(tip) {
		return none, refuse(executors.Configuration, "the runtime has no data directory, or a run names no commit")
	}
	git, err := opened(root)
	if err != nil {
		return none, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir, err := r.scratchDir("apart-")
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	roots := []string{root}
	if r.Copies != nil {
		if _, err := os.Stat(filepath.Join(r.Copies.Of(root), ".git")); err == nil {
			roots = append(roots, r.Copies.Of(root))
		}
	}
	both, err := borrowing(ctx, git, dir, len(commit), roots...)
	if err != nil {
		return none, err
	}
	counted, err := both.text(ctx, "rev-list", "--left-right", "--count", commit+"..."+tip)
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	var apart forge.Apart
	only, added, found := strings.Cut(counted, "\t")
	if apart.Only, err = strconv.Atoi(only); err == nil {
		apart.New, err = strconv.Atoi(added)
	}
	if !found || err != nil {
		return none, refuse(executors.Unknown, "git did not count the commits")
	}
	return apart, nil
}
