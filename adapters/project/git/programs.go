package git

import (
	"context"
	"path"
	"slices"

	"github.com/fapost-reel/reel/domain/verify"
)

// Programs are verify.Programs of the commit.
func (s Source) Programs(ctx context.Context, root, commit string, profiles []string) ([]verify.Asked, error) {
	root, err := s.Copies.Holding(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	sha, err := resolve(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	entries, err := list(ctx, root, slices.Concat([]string{"-r", sha, "--", ".ai/profiles"}, verify.ProgramFiles, verify.ProgramLocks)...)
	if err != nil {
		return nil, err
	}
	var wanted []entry
	for _, e := range entries {
		if e.regular() && (path.Base(e.path) == "profile.yaml" || slices.Contains(verify.ProgramFiles, e.path)) {
			wanted = append(wanted, e)
		}
	}
	contents, err := read(ctx, root, wanted)
	if err != nil {
		return nil, err
	}
	return verify.Programs(profiles, profileFiles{entries, contents})
}
