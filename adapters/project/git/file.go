package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/fapost-reel/reel/domain/nodes"
)

// prefixes are the folders of a name and the name itself, from the top; a name that is not a plain
// relative one is refused.
func prefixes(name string) ([]string, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
		return nil, fmt.Errorf("%w: %q is not a file of the project", nodes.ErrRefused, name)
	}
	var out []string
	for i, c := range name {
		if c == '/' {
			out = append(out, name[:i])
		}
	}
	return append(out, name), nil
}

func tooBig(name string) error {
	return fmt.Errorf("%w: %s is over %d MB", nodes.ErrRefused, name, nodes.MaxCheckedFile>>20)
}

// AtCommit is a file as a commit holds it (nodes.Files).
func (s Source) AtCommit(ctx context.Context, root, commit, name string) ([]byte, bool, error) {
	parts, err := prefixes(name)
	if err != nil {
		return nil, false, err
	}
	root, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return nil, false, err
	}
	var found entry
	for i, part := range parts {
		// Literal: a name with a star is that name.
		entries, err := list(ctx, root, sha, "--", ":(literal)"+part)
		if err != nil || len(entries) == 0 {
			return nil, false, err
		}
		if found = entries[0]; i < len(parts)-1 && found.mode != "040000" {
			return nil, false, fmt.Errorf("%w: %s is not a folder", nodes.ErrRefused, part)
		}
	}
	if !found.regular() {
		return nil, false, fmt.Errorf("%w: %s is not a regular file", nodes.ErrRefused, name)
	}
	out, err := git(ctx, root, nil, "cat-file", "-s", found.object)
	if err != nil {
		return nil, false, err
	}
	if size, err := strconv.Atoi(strings.TrimSpace(string(out))); err != nil {
		return nil, false, err
	} else if size > nodes.MaxCheckedFile {
		return nil, false, tooBig(name)
	}
	contents, err := read(ctx, root, []entry{found})
	return contents[found.path], err == nil, err
}

// TopFiles are the regular files at the top of a commit (nodes.Files).
func (s Source) TopFiles(ctx context.Context, root, commit string) ([]string, error) {
	root, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	entries, err := list(ctx, root, sha)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.regular() {
			out = append(out, e.path)
		}
	}
	return out, nil
}

// FilesIn are the regular files right in a folder of a commit (nodes.Files).
func (s Source) FilesIn(ctx context.Context, root, commit, dir string) ([]string, error) {
	parts, err := prefixes(dir)
	if err != nil {
		return nil, err
	}
	root, sha, err := s.Copies.holding(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		entries, err := list(ctx, root, sha, "--", ":(literal)"+part)
		if err != nil || len(entries) == 0 {
			return nil, err
		}
		if entries[0].mode != "040000" {
			return nil, fmt.Errorf("%w: %s is not a folder", nodes.ErrRefused, part)
		}
	}
	// With the slash git lists what the folder holds.
	entries, err := list(ctx, root, sha, "--", ":(literal)"+dir+"/")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.regular() {
			out = append(out, e.path)
		}
	}
	return out, nil
}

// InTree is a file as it lies in a tree (nodes.Files).
func (Source) InTree(_ context.Context, tree, name string) ([]byte, bool, error) {
	parts, err := prefixes(name)
	if err != nil {
		return nil, false, err
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	// A root keeps a link from leading out of the tree; one that stays inside is looked for here.
	for i, part := range parts {
		info, err := root.Lstat(filepath.FromSlash(part))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		} else if err != nil {
			return nil, false, err
		}
		if i < len(parts)-1 && !info.IsDir() {
			return nil, false, fmt.Errorf("%w: %s is not a folder", nodes.ErrRefused, part)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return nil, false, fmt.Errorf("%w: %s is not a regular file", nodes.ErrRefused, name)
		}
	}
	file, err := root.OpenFile(filepath.FromSlash(name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%w: %s is not a regular file", nodes.ErrRefused, name)
	}
	content, err := io.ReadAll(io.LimitReader(file, nodes.MaxCheckedFile+1))
	if err != nil {
		return nil, false, err
	}
	if len(content) > nodes.MaxCheckedFile {
		return nil, false, tooBig(name)
	}
	return content, true, nil
}
