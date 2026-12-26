package git

import (
	"context"

	"github.com/fapost-reel/reel/domain/verify"
)

// Programs are verify.Programs of the commit.
func (s Source) Programs(ctx context.Context, root, commit string, profiles []string) ([]verify.Asked, error) {
	files, err := s.profiles(ctx, root, commit, verify.ProgramFiles, verify.ProgramLocks)
	if err != nil {
		return nil, err
	}
	return verify.Programs(profiles, files)
}
