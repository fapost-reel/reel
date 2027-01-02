package forge

import (
	"errors"
	"time"
)

// ErrNoRepository reports an origin that names no repository of a forge Reel knows.
var ErrNoRepository = errors.New("origin is no repository of the forge")

// Since is what Reel's copy of a project's default branch holds that a commit does not.
type Since struct {
	// NoRepository says that origin names no repository of a forge.
	NoRepository bool
	// Copy says that there is a copy of the default branch of that repository. Without one nothing
	// else is told.
	Copy bool
	// At is when the copy was fetched, zero where nobody wrote that down.
	At time.Time
	// Related says that the commit and the branch have a history in common. Without it Commits and
	// Files say nothing.
	Related bool
	// Commits are those of the branch that the commit's history does not hold.
	Commits int
	// Files are those the branch changed since the two parted, removed and renamed ones included.
	Files []string
	// Documents are those of the asked ones that the branch holds otherwise, or not at all.
	Documents []string
}

// Apart is how two commits of a project have parted.
type Apart struct {
	// Only are the commits of the first that the second's history does not hold.
	Only int
	// New are the commits of the second that the first's history does not hold.
	New int
}
