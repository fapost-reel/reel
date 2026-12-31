package nodes

import "context"

// MaxCheckedFile is the greatest file a check reads.
const MaxCheckedFile = 8 << 20

// Files reads one file of a project for a check that nothing of a run may talk round.
//
// name is slash separated and relative: to the root of a run's tree for InTree, of the commit for
// AtCommit, which reads it from the person's repository or Reel's copy and not from a tree's git, which
// a run can change. An implementation MUST follow no link, at any part of the name, refuse a name that
// leaves the root and what is no regular file, and refuse a file over MaxCheckedFile rather than cut
// it. It MUST keep "not there" (found false, no error) apart from "could not be read" (an error), since
// whoever checks takes the first as an answer and the second as none. It MUST write nothing and run
// nothing the project names: no hook, filter or setting of its git.
type Files interface {
	InTree(ctx context.Context, tree, name string) (content []byte, found bool, err error)
	AtCommit(ctx context.Context, root, commit, name string) (content []byte, found bool, err error)
	// TopFiles are the names of the regular files at the top of the commit.
	TopFiles(ctx context.Context, root, commit string) ([]string, error)
	// FilesIn are the paths of the regular files right in the folder dir of the commit, none where it
	// has no such folder.
	FilesIn(ctx context.Context, root, commit, dir string) ([]string, error)
}
