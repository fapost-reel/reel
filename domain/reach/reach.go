// Package reach says how far Reel takes the work of a run by itself. The person chooses it once for
// a project, and that choice is their yes to acting in their name.
package reach

// Level is one answer to "how far".
type Level string

const (
	// Commit leaves a branch with the commit in the project's own repository; nothing is sent.
	Commit Level = "commit"
	// Branch pushes that branch to the forge.
	Branch Level = "branch"
	// Ask shows what would be sent and waits; after the person's yes it opens the pull request.
	Ask Level = "ask"
	// PullRequest opens the pull request.
	PullRequest Level = "pull_request"
	// Merge also merges it once every check passed.
	Merge Level = "merge"
)

// Default is the level of a project nobody chose one for, and of a run from before there were any.
const Default = PullRequest

// Levels are all of them, as a person is shown them.
func Levels() []Level { return []Level{Ask, Commit, Branch, PullRequest, Merge} }

// Valid reports whether l is one of the levels.
func (l Level) Valid() bool { return l.far() >= 0 }

// far orders the levels by where they end. Ask ends at a pull request.
func (l Level) far() int {
	switch l {
	case Commit:
		return 0
	case Branch:
		return 1
	case Ask, PullRequest:
		return 2
	case Merge:
		return 3
	}
	return -1
}

// Effective is what holds for a run that began under one level while the project stands at another
// now: the nearer end of the two, and shown first when either asks for that and anything leaves the
// machine. A level that is not known counts as the default. to is never Ask.
func Effective(began, now Level) (to Level, show bool) {
	if !began.Valid() {
		began = Default
	}
	if !now.Valid() {
		now = Default
	}
	to = began
	if now.far() < began.far() {
		to = now
	}
	show = (began == Ask || now == Ask) && to != Commit
	if to == Ask {
		to = PullRequest
	}
	return to, show
}
