package ship

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	know "github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
)

// LeaveOut puts documents the knowledge stage wrote back as the base has them: first in its tree and
// patch, where what remains is judged, and then in the run's tree at dir.
func (r *Runtime) LeaveOut(ctx context.Context, root, dir string, change, written artifacts.ChangeContent, documents []string,
	judge func(after know.Base) error) (artifacts.ChangeContent, error) {
	no := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{nodes.ErrRefused}, args...)...)
	}
	if len(documents) == 0 {
		return written, no("name what is to be left out")
	}
	out := written
	err := r.apart(ctx, root, written.Base, func(ctx context.Context, bare repo) error {
		if err := rebuild(ctx, bare, written.Base, "change", change); err != nil {
			return err
		}
		if err := rebuild(ctx, bare, written.Base, "knowledge", written); err != nil {
			return err
		}
		verified, err := differing(ctx, bare, written.Base+"^{tree}", change.Tree)
		if err != nil {
			return err
		}
		wrote, err := differing(ctx, bare, written.Base+"^{tree}", written.Tree)
		if err != nil {
			return err
		}
		blob := func(object string) ([]byte, error) {
			content, err := bare.run(ctx, nil, "cat-file", "blob", object)
			if err != nil {
				return nil, refuse(executors.Validation, "%w", err)
			}
			return append([]byte{}, content...), nil
		}
		was, back := map[string][]byte{}, know.Edits{}
		var set strings.Builder
		for _, path := range documents {
			at := func(d difference) bool { return d.path == path }
			i := slices.IndexFunc(wrote, at)
			switch {
			case !strings.HasPrefix(path, knowledge):
				return no("%s is not under %s: only a document is left out, other work is sent back", path, knowledge)
			case slices.ContainsFunc(verified, at):
				return no("%s was verified with the change: send the work back instead", path)
			case i < 0:
				return no("%s is not among what is sent", path)
			}
			d := wrote[i]
			if d.status == "D" {
				// The mode a file that is put back is written with.
				d.mode = "100644"
			}
			if d.status != "A" && (!ordinary(d.mode) || d.mode != d.oldMode) {
				return no("%s is not a regular file, or its mode was changed: send the work back instead", path)
			}
			if d.status != "D" {
				if was[path], err = blob(d.object); err != nil {
					return err
				}
			}
			if d.status == "A" {
				back[path] = nil
				set.WriteString(indexLine("0", strings.Repeat("0", len(written.Base)), path))
				continue
			}
			if back[path], err = blob(d.oldObject); err != nil {
				return err
			}
			set.WriteString(indexLine(d.oldMode, d.oldObject, path))
		}
		if _, err := bare.run(ctx, nil, "read-tree", written.Tree); err != nil {
			return refuse(executors.Validation, "%w", err)
		}
		if out, err = restated(ctx, bare, written, set.String()); err != nil {
			return err
		}
		tree, _, _, added, err := compose(ctx, bare, written.Base, change, out)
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
		if err := judge(after); err != nil {
			return err
		}
		moved, err := fill(dir, was, back)
		if err == nil && moved != "" {
			return no("%s in the run's tree is not as the run left it: put it back, or send the work back", moved)
		}
		return err
	})
	if err != nil {
		return written, err
	}
	return out, nil
}
