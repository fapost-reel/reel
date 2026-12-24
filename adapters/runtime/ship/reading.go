package ship

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

var _ nodes.ChangeReader = (*Runtime)(nil)

// Neither counts as the change a review read: consolidation writes both after it.
var (
	unread  = []string{".ai/knowledge", ".ai/specs"}
	ownOnly = []string{"--", ".", ":(exclude).ai/knowledge", ":(exclude).ai/specs"}
)

// Reading is what a review of a change read, as Jig counts it for its receipt. It is taken from the
// patch in a repository of Reel's own, never from the tree a node wrote in, and leaves nothing.
func (r *Runtime) Reading(ctx context.Context, root, base, tree, patch string) (nodes.Reading, error) {
	var none nodes.Reading
	if err := checkout(root); err != nil {
		return none, err
	}
	git, err := program()
	if err != nil {
		return none, err
	}
	dir, err := r.scratchDir("reading-")
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	bare, err := r.bareAt(ctx, git, dir, root, base)
	if err != nil {
		return none, err
	}
	if err := rebuild(ctx, bare, base, "change", artifacts.ChangeContent{Tree: tree, Patch: patch}); err != nil {
		return none, err
	}
	out := nodes.Reading{Objects: map[string]string{}, Edited: map[string][]byte{}}
	documents := func(filter string) ([]string, error) {
		listed, err := bare.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", "--diff-filter="+filter, base, tree, "--", unread[0])
		return strings.FieldsFunc(string(listed), func(c rune) bool { return c == 0 }), err
	}
	if out.Gone, err = documents("D"); err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	edited, err := documents("M")
	if err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	for _, path := range edited {
		if out.Edited[path], err = bare.run(ctx, nil, "cat-file", "blob", tree+":"+path); err != nil {
			return none, refuse(executors.Validation, "%w", err)
		}
	}
	// The index holds the change: what is not its own is taken out of it.
	listed, err := bare.run(ctx, nil, append([]string{"ls-files", "-z", "--"}, unread...)...)
	if err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	var removed strings.Builder
	for path := range strings.SplitSeq(string(listed), "\x00") {
		if path != "" {
			removed.WriteString("0 " + strings.Repeat("0", len(base)) + "\t" + path + "\x00")
		}
	}
	if _, err := bare.run(ctx, strings.NewReader(removed.String()), "update-index", "-z", "--index-info"); err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	if out.Tree, err = bare.text(ctx, "write-tree"); err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	// Jig hashes the difference as git prints it to the person, so their quoting of names counts.
	var quoting []string
	value, err := person(git, root).text(ctx, "config", "--get", "core.quotePath")
	var exit *exec.ExitError
	switch {
	case err == nil:
		quoting = []string{"-c", "core.quotePath=" + value}
	// git says 1 when no setting matches; anything else is a setting that could not be read.
	case !errors.As(err, &exit) || exit.ExitCode() != 1 || ctx.Err() != nil:
		return none, refuse(executors.Configuration, "%w", err)
	}
	diff := func(args ...string) ([]byte, error) {
		return bare.run(ctx, nil, append(append(append(quoting, "diff-tree", "-r", "--no-renames"), args...), ownOnly...)...)
	}
	printed, err := diff(base, out.Tree)
	if err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	out.Diff = jigformat.BlobHash(base, printed)
	raw, err := diff("-z", "--no-abbrev", base, out.Tree)
	if err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		entry, path := strings.Fields(fields[i]), filepath.ToSlash(fields[i+1])
		if len(entry) != 5 {
			return none, refuse(executors.Unknown, "git listed the difference in a form of its own")
		}
		out.Files = append(out.Files, path)
		if entry[4] != "D" {
			out.Objects[path] = entry[3]
		} else {
			out.Objects[path] = ""
		}
	}
	return out, nil
}
