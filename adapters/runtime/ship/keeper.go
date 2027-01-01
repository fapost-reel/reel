package ship

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	know "github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

var _ nodes.KnowledgeKeeper = (*Runtime)(nil)

// apart runs fn in a bare repository of Reel's own that holds the base commit of the project, and
// leaves nothing.
func (r *Runtime) apart(ctx context.Context, root, base string, fn func(context.Context, repo) error) error {
	if err := checkout(root); err != nil {
		return err
	}
	git, err := program()
	if err != nil {
		return err
	}
	dir, err := r.scratchDir("knowledge-")
	if err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	bare, err := r.bareAt(ctx, git, dir, root, base)
	if err != nil {
		return err
	}
	return fn(ctx, bare)
}

// Left is the knowledge and the tree as a change left them.
func (r *Runtime) Left(ctx context.Context, root string, change artifacts.ChangeContent) (left know.Base, err error) {
	err = r.apart(ctx, root, change.Base, func(ctx context.Context, bare repo) error {
		if err := rebuild(ctx, bare, change.Base, "change", change); err != nil {
			return err
		}
		left, err = r.Knows(ctx, bare.dir, change.Tree)
		return err
	})
	return left, err
}

// Settle judges what would be sent and writes what judge decided into the knowledge's own tree,
// with a new patch from the base, and into the run's tree at dir; inTree is false when that was
// left as it is. judge is also given the files outside the knowledge that were
// changed or removed after the change. Nothing is run in the run's tree; only fill reads and writes it.
func (r *Runtime) Settle(ctx context.Context, root, dir string, change, written artifacts.ChangeContent,
	judge func(after know.Base, outside []string) (know.Edits, error)) (out artifacts.ChangeContent, inTree bool, err error) {
	out, inTree = written, true
	err = r.apart(ctx, root, written.Base, func(ctx context.Context, bare repo) error {
		tree, _, changed, added, err := compose(ctx, bare, written.Base, change, written)
		if err != nil {
			return err
		}
		if err := oneCase(ctx, bare, tree, added); err != nil {
			return err
		}
		after, err := r.Knows(ctx, bare.dir, tree)
		if err != nil {
			return err
		}
		edits, err := judge(after, changed)
		if err != nil || len(edits) == 0 {
			return err
		}
		if out, err = amend(ctx, bare, written, edits); err != nil {
			return err
		}
		moved, err := fill(dir, after.Docs, edits)
		inTree = moved == ""
		return err
	})
	return out, inTree, err
}

// amend writes the edited documents into the tree of the knowledge.
func amend(ctx context.Context, bare repo, written artifacts.ChangeContent, edits know.Edits) (artifacts.ChangeContent, error) {
	fail := func(err error) (artifacts.ChangeContent, error) {
		return written, refuse(executors.Validation, "%w", err)
	}
	if _, err := bare.run(ctx, nil, "read-tree", written.Tree); err != nil {
		return fail(err)
	}
	var set strings.Builder
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		entry, err := bare.text(ctx, "ls-files", "-s", "--", ":(literal)"+path)
		if err != nil {
			return fail(err)
		}
		mode, _, ok := strings.Cut(entry, " ")
		if !ok {
			return fail(fmt.Errorf("the knowledge's tree has no %s", path))
		}
		object, err := bare.run(ctx, strings.NewReader(string(edits[path])), "hash-object", "-w", "--stdin")
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(&set, "%s %s\t%s\x00", mode, strings.TrimSpace(string(object)), path)
	}
	return restated(ctx, bare, written, set.String())
}

// restated is written with the entries set in its tree, in the form of update-index, and with the
// patch of that tree. The index of bare holds written's tree.
func restated(ctx context.Context, bare repo, written artifacts.ChangeContent, set string) (artifacts.ChangeContent, error) {
	fail := func(err error) (artifacts.ChangeContent, error) {
		return written, refuse(executors.Validation, "%w", err)
	}
	if _, err := bare.run(ctx, strings.NewReader(set), "update-index", "-z", "--index-info"); err != nil {
		return fail(err)
	}
	out := written
	var err error
	if out.Tree, err = bare.text(ctx, "write-tree"); err != nil {
		return fail(err)
	}
	diff := func(config ...string) ([]byte, error) {
		return bare.run(ctx, nil, append(config, "diff-tree", "-p", "-r", "--no-renames", "--binary", "--full-index",
			"--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", written.Base, out.Tree)...)
	}
	patch, err := diff()
	if err == nil && !utf8.Valid(patch) {
		// Text in another encoding is kept the way binary files are, which is ASCII.
		attributes := filepath.Join(bare.dir, "attributes-binary")
		if err = os.WriteFile(attributes, []byte("* -diff\n"), 0o600); err == nil {
			patch, err = diff("-c", "core.attributesFile="+attributes)
		}
	}
	if err != nil {
		return fail(err)
	}
	out.Patch = string(patch)
	// Ship never repeats itself, so a patch it could not apply is refused here.
	if err := rebuild(ctx, bare, written.Base, "knowledge", out); err != nil {
		return written, err
	}
	return out, nil
}

// fill writes the edited documents into the run's tree, which the gate of a sending holds to what
// is sent; one that is nil is removed. Each has to be there as was holds it, and one was does not hold
// has to be absent: a regular file, reached through no link, with its line ends or with those of
// Windows. Else none is written and the name of the first that is not so comes back.
func fill(dir string, was map[string][]byte, edits know.Edits) (moved string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("ship: the knowledge could not be written into the tree: %w", err)
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	type file struct {
		path, temp string
		content    []byte
		mode       fs.FileMode
	}
	var files []file
	suffix := ".reel-" + rand.Text()
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		content := edits[path]
		have, mode, ok, err := standing(root, path)
		before, held := was[path]
		switch {
		case err != nil:
			return "", err
		case !ok:
			return path, nil
		case have == nil && content == nil, have != nil && content != nil && (bytes.Equal(have, content) || bytes.Equal(have, windows(content))):
			continue // written already, where the judging is repeated
		case held != (have != nil):
			return path, nil
		case !held || bytes.Equal(have, before):
		case !bytes.Equal(have, windows(before)):
			return path, nil
		case content != nil:
			content = windows(content)
		}
		files = append(files, file{path, path + suffix, content, mode})
	}
	defer func() {
		// What was renamed is gone by now.
		for _, f := range files {
			_ = root.Remove(f.temp)
		}
	}()
	for _, f := range files {
		if f.content == nil {
			continue
		}
		// The umask may take bits of the mode as the file is made.
		if err := errors.Join(root.MkdirAll(filepath.Dir(f.path), 0o755), root.WriteFile(f.temp, f.content, f.mode), root.Chmod(f.temp, f.mode)); err != nil {
			return "", err
		}
	}
	for _, f := range files {
		if f.content == nil {
			err = root.Remove(f.path)
		} else {
			err = root.Rename(f.temp, f.path)
		}
		if err != nil {
			return "", err
		}
	}
	return "", nil
}

// standing reads the file at path, nil where there is none. ok is false where anything but a regular
// file reached through no link stands there.
func standing(root *os.Root, path string) (have []byte, mode fs.FileMode, ok bool, err error) {
	for i := range len(path) + 1 {
		if i < len(path) && path[i] != '/' {
			continue
		}
		info, err := root.Lstat(path[:i])
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, 0o644, true, nil
		case err != nil:
			return nil, 0, false, err
		case i < len(path) && !info.IsDir(), i == len(path) && !info.Mode().IsRegular():
			return nil, 0, false, nil
		}
		mode = info.Mode().Perm()
	}
	have, err = root.ReadFile(path)
	return append([]byte{}, have...), mode, err == nil, err
}

func windows(text []byte) []byte {
	return bytes.ReplaceAll(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
}
