// Package reach says how far Reel takes the work of a run by itself. The person chooses it once for
// a project; the mode of a run says whether they are asked on the way there.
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

// Default is the level of a project nobody chose one for.
const Default = Merge

// Fallback is what a level nobody knows counts as: one that a newer or an older Reel wrote, or
// none at all. It stops short of a merge, which only a level that says so may lead to.
const Fallback = PullRequest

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
// machine. A level that is not known counts as the Fallback. to is never Ask.
func Effective(began, now Level) (to Level, show bool) {
	if !began.Valid() {
		began = Fallback
	}
	if !now.Valid() {
		now = Fallback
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
