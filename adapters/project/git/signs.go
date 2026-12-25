package git

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/verify"
)

// Signs are verify.Signs of the commit, so that no agent changes the answer. Of the .env in the
// project's folder one value is read, DB_HOST, and it is kept nowhere.
func (s Source) Signs(ctx context.Context, root, commit string) (string, error) {
	host := dbHost(filepath.Join(root, ".env"))
	repo, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return "", err
	}
	sha, err := resolve(ctx, repo, commit)
	if err != nil {
		return "", err
	}
	entries, err := list(ctx, repo, "-r", sha)
	if err != nil {
		return "", err
	}
	tree := signsTree{files: map[string]bool{}, contents: map[string][]byte{}}
	var compose []entry
	for _, e := range entries {
		tree.files[e.path] = !e.regular()
		if e.regular() && slices.Contains(verify.ComposeFiles, e.path) {
			compose = append(compose, e)
		}
	}
	if tree.contents, err = read(ctx, repo, compose); err != nil {
		return "", err
	}
	return verify.Signs(tree, host)
}

// envLimit bounds what is read of a .env.
const envLimit = 1 << 20

// dbHost is the last DB_HOST a .env sets, "" for none and for a file that cannot be read: the sign is
// one of several, and no link is followed to find it.
func dbHost(at string) string {
	if info, err := os.Lstat(at); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	file, err := os.Open(at)
	if err != nil {
		return ""
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, envLimit))
	if err != nil {
		return ""
	}
	var host string
	for line := range strings.SplitSeq(string(content), "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		value, ok := strings.CutPrefix(line, "DB_HOST=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			host, _, _ = strings.Cut(value[1:], value[:1])
			continue
		}
		host, _, _ = strings.Cut(value, " ")
	}
	return host
}

type signsTree struct {
	files    map[string]bool
	contents map[string][]byte
}

func (t signsTree) Files() map[string]bool           { return t.files }
func (t signsTree) Read(name string) ([]byte, error) { return t.contents[name], nil }
func (signsTree) Shebang(string) string              { return "" }
