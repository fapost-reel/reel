package ship

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

const (
	titlesShown = 10
	// titlesRead leaves room for the commits that say nothing of how work is named.
	titlesRead = 50
)

// Titles are those of what was merged last into the branch of the project at root up to commit, newest
// first: a merge gives the first line of its text, which names the work where its subject names
// branches. A release says nothing of how work is named. The person's repository and Reel's copy are
// only read, as by Since.
func (r *Runtime) Titles(ctx context.Context, root, commit string) ([]string, error) {
	if !filepath.IsAbs(r.Data) || !fullCommit.MatchString(commit) {
		return nil, refuse(executors.Configuration, "the runtime has no data directory, or no commit is named")
	}
	git, err := opened(root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	dir, err := r.scratchDir("titles-")
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	roots := []string{root}
	if r.Copies != nil {
		if kept := r.Copies.Of(root); isDir(filepath.Join(kept, ".git", "objects")) {
			roots = append(roots, kept)
		}
	}
	both, err := borrowing(ctx, git, dir, len(commit), roots...)
	if err != nil {
		return nil, err
	}
	out, err := both.run(ctx, nil, "log", "-z", "--first-parent", "--max-count="+strconv.Itoa(titlesRead), "--format=%P%x00%s%x00%b", commit, "--")
	if err != nil {
		return nil, refuse(executors.Configuration, "%w", err)
	}
	var titles []string
	for record := range slices.Chunk(strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), 3) {
		if len(record) != 3 {
			return nil, refuse(executors.Unknown, "git did not list the commits")
		}
		parents, title, body := strings.Fields(record[0]), record[1], record[2]
		if len(parents) > 1 {
			title, _, _ = strings.Cut(strings.TrimSpace(body), "\n")
		}
		title = strings.Join(strings.Fields(title), " ")
		if title == "" || strings.HasPrefix(title, "Release ") || saidThrough.MatchString(body) {
			continue
		}
		titles = append(titles, cut(strings.ToValidUTF8(string(artifacts.Redact([]byte(title))), ""), titleLimit))
		if len(titles) == titlesShown {
			break
		}
	}
	return titles, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
