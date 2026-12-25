package git

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

const specsDir = ".ai/specs"

// specID is a folder Jig takes for a specification, by the grammar of a task's id.
var specID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Specs are the specifications of a commit, by id. What is wrong with one is said on it, so that
// it hides no other.
func (s Source) Specs(ctx context.Context, root, commit string) ([]jigformat.SpecFiles, error) {
	root, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	entries, err := list(ctx, root, "-r", sha, "--", ".ai")
	if err != nil {
		return nil, err
	}
	specs, wanted := map[string]*jigformat.SpecFiles{}, []entry{}
	of := func(id string) *jigformat.SpecFiles {
		if specs[id] == nil {
			specs[id] = &jigformat.SpecFiles{ID: id}
		}
		return specs[id]
	}
	for _, e := range entries {
		// A link in place of the folders above would otherwise leave nothing to list, and say nothing.
		if e.path == ".ai" || e.path == specsDir {
			return nil, fmt.Errorf("%w: %s is not a folder", nodes.ErrRefused, e.path)
		}
		rest, ok := strings.CutPrefix(e.path, specsDir+"/")
		if !ok {
			continue
		}
		id, name, inside := strings.Cut(rest, "/")
		switch {
		case !specID.MatchString(id):
		case !inside:
			// A plain file beside the folders is no specification.
			if !e.regular() {
				of(id).Broken = e.path + " is a link, not a folder."
			}
		default:
			file, _, deeper := strings.Cut(name, "/")
			spec := of(id)
			switch {
			case file != "spec.md" && file != "roadmap.md":
			case deeper:
				spec.Broken = specsDir + "/" + id + "/" + file + " is a folder, not a file."
			case !e.regular():
				spec.Broken = e.path + " is not a regular file."
			default:
				wanted = append(wanted, e)
			}
		}
	}
	contents, err := read(ctx, root, wanted)
	if err != nil {
		return nil, err
	}
	for path, content := range contents {
		id, name, _ := strings.Cut(strings.TrimPrefix(path, specsDir+"/"), "/")
		if name == "spec.md" {
			specs[id].Spec = content
		} else {
			specs[id].Roadmap = content
		}
	}
	var out []jigformat.SpecFiles
	for _, id := range slices.Sorted(maps.Keys(specs)) {
		out = append(out, *specs[id])
	}
	return out, nil
}
