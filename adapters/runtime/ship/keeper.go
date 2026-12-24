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
		if inTree, err = fill(dir, after.Docs, edits); err != nil {
			return fmt.Errorf("ship: the knowledge could not be written into the tree: %w", err)
		}
		return nil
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
	if _, err := bare.run(ctx, strings.NewReader(set.String()), "update-index", "-z", "--index-info"); err != nil {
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
// is sent. Every one has to be a regular file, reached through no link, that holds what was judged,
// with its line ends or with those of Windows; else none is written and false comes back.
func fill(dir string, judged map[string][]byte, edits know.Edits) (bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	temps, suffix := map[string]string{}, ".reel-"+rand.Text()
	defer func() {
		// What was renamed is gone by now.
		for temp := range temps {
			_ = root.Remove(temp)
		}
	}()
	for path, content := range edits {
		var info fs.FileInfo
		for i := range len(path) + 1 {
			if i < len(path) && path[i] != '/' {
				continue
			}
			info, err = root.Lstat(path[:i])
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return false, nil
			case err != nil:
				return false, err
			case i < len(path) && !info.IsDir(), i == len(path) && !info.Mode().IsRegular():
				return false, nil
			}
		}
		have, err := root.ReadFile(path)
		switch {
		case err != nil:
			return false, err
		case bytes.Equal(have, content), bytes.Equal(have, windows(content)):
			continue // written already, where the judging is repeated
		case bytes.Equal(have, windows(judged[path])):
			content = windows(content)
		case !bytes.Equal(have, judged[path]):
			return false, nil
		}
		temp, mode := path+suffix, info.Mode().Perm()
		temps[temp] = path
		// The umask may take bits of the mode as the file is made.
		if err := errors.Join(root.WriteFile(temp, content, mode), root.Chmod(temp, mode)); err != nil {
			return false, err
		}
	}
	for temp, path := range temps {
		if err := root.Rename(temp, path); err != nil {
			return false, err
		}
	}
	return true, nil
}

func windows(text []byte) []byte {
	return bytes.ReplaceAll(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
}
