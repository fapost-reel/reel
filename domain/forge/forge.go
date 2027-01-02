// Package forge is the way to the place where a project's pull requests live. It is the only port
// through which Reel changes anything outside this machine.
package forge

import (
	"context"
	"errors"
	"slices"
	"time"
)

var (
	// ErrAccount reports an account that is not known here or may not write to the repository.
	ErrAccount = errors.New("the account cannot be used for this repository")
	// ErrUnknown reports a request whose outcome nobody knows: it may have taken effect.
	ErrUnknown = errors.New("the outcome of the request is unknown")
	// ErrNoRepository reports a checkout whose origin is on no forge that Reel works with.
	ErrNoRepository = errors.New("origin is no repository of the forge")
)

// Repository is a repository on a forge. Owner may hold slashes, where the forge nests groups.
type Repository struct {
	Host, Owner, Name string
	// Kind tells the forge's adapters apart. The one that read the address sets it. Besides them only
	// the module of a tracker that lives on a forge looks into it, to know whose the host is.
	Kind string
}

// Words are what a forge calls its own things, for a sentence a person reads.
type Words struct {
	// Service is the forge's name, Request what it calls a pull request, SignIn the command that
	// signs an account in.
	Service, Request, SignIn string
}

// PullRequest is one that is on the forge.
type PullRequest struct {
	URL    string
	Number int
}

// NewPullRequest is what to open. Head is a branch of the same repository.
type NewPullRequest struct{ Title, Body, Head, Base string }

// Forge acts on a repository as the named account.
//
// It may refuse (ErrAccount) an account that cannot write there. It tells a request that failed
// from one whose outcome is unknown (ErrUnknown). It merges only as Merge says, closes only as Close
// says, never approves, never changes which account is active on this machine, and puts no token into
// an error, an argument, an environment or a file.
type Forge interface {
	// Parse reads a remote's address and drops any name and password in it. It reports false for an
	// address that is not this forge's, and an error, which may pass by itself, where that could not be
	// told. It may ask the person's programs, for some seconds, about the host or what an alias stands
	// for.
	Parse(ctx context.Context, remote string) (Repository, bool, error)
	// Words are the forge's own for the repository. Of one that no forge read, only the host is set.
	Words(r Repository) Words
	// Accounts are the logins known on this machine for the repository's forge.
	Accounts(ctx context.Context, r Repository) ([]string, error)
	// Owns reports whether the address of a pull request is one of the repository's.
	Owns(r Repository, address string) bool
	// Defuse breaks what the forge would act on in a text that is sent to it, unseen. It leaves a text
	// as it is where the forge needs no more than what every forge does.
	Defuse(r Repository, text string) string
	// Check proves that the account may write, as far as the forge shows it, and returns the
	// repository's default branch.
	Check(ctx context.Context, r Repository, account string) (defaultBranch string, err error)
	// Remote is the address to push to, with no name in it, and the git settings ("-c", "name=value",
	// ...) by which git itself asks for the account's token. Neither holds a secret.
	Remote(r Repository, account string) (address string, settings []string)
	// Find returns the open pull request of a branch.
	Find(ctx context.Context, r Repository, account, head string) (PullRequest, bool, error)
	// All returns every pull request of a branch, open or not.
	All(ctx context.Context, r Repository, account, head string) ([]PullRequest, error)
	Open(ctx context.Context, r Repository, account string, p NewPullRequest) (PullRequest, error)
	// State is how a pull request stands now, with the checks of its last commit, and which of the
	// required names no check of it proves. It may refuse
	// (ErrRefused) an open one that Reel can never merge there, and fails with ErrMerging while the forge
	// is merging it.
	State(ctx context.Context, r Repository, account string, number int, required []string) (State, error)
	// Ending is whether a pull request is over and, of a merged one, what was merged: whether its
	// commits hold the commit, where it went and when. An open one takes one request, beside what
	// proves the account, and reads no check. It fails with ErrMerging while the forge is merging it.
	Ending(ctx context.Context, r Repository, account string, number int, commit string) (Ending, error)
	// Reviews is what the forge holds of the review of a pull request, open or not, with no text of it. It
	// reads every list to its end or fails; only the pushes may be missing, and then it says so. It fails
	// with ErrNoReviews where Reel does not read reviews. It changes nothing.
	Reviews(ctx context.Context, r Repository, account string, number int) (Reviews, error)
	// Asked are the pull requests that a person may have to review: the open ones that ask the account by name, never only a
	// team it is in, those it reviewed that are still open, and those of the numbers, open or not. A number that is no
	// pull request is left out. It reads every list to its end or fails, with ErrNoReviews as Reviews does. It changes
	// nothing.
	Asked(ctx context.Context, r Repository, account string, numbers []int) ([]Asked, error)
	// Number is the number of the pull request that an address of the repository leads to, false for any other.
	Number(r Repository, address string) (int, bool)
	// ChecksRun looks whether checks run on the pull requests of the repository's own branches into base,
	// open or not: at the newest ones, NewestPulls at the most, until one is found on whose last commit
	// a check ran or runs. A skipped check is none, and so is a run of base itself. It changes nothing.
	ChecksRun(ctx context.Context, r Repository, account, base string) (ChecksRun, error)
	// CheckNames are the names of the checks that ran on the newest pull requests of the repository's
	// own branches into base, NewestPulls of them at the most, sorted, each once. A skipped or neutral
	// check is none, and so is a run of base itself. It changes nothing.
	CheckNames(ctx context.Context, r Repository, account, base string) ([]string, error)
	// Signed reports whether a rule takes only signed commits on the branch, which need not be there. What the account
	// may not see is an error, never a no; a rule that is shown only to those who administer the repository may be
	// missed on a branch that is not there. It changes nothing.
	Signed(ctx context.Context, r Repository, account, branch string) (bool, error)
	// Merge merges a pull request as the commit and as no other, in the way the repository sets, or
	// where it leaves the choice with a merge commit, else squashed, else rebased. It passes by no
	// protection of the branch. It returns nil only when the forge says that the commit is merged; any
	// other success is ErrUnknown.
	// A refusal of the forge is ErrRefused and says why, but a conflict with the base, seen before
	// it asks for the merge or after the refusal, which is ErrConflict, and one that passes by itself, such as a main
	// branch that moved a moment before or a branch that is behind its base, which is a failure to be
	// tried again.
	// Right before it merges it reads the required names again (see Missing), and refuses where one is not
	// proven on the commit; while a check still runs that is a failure to be tried again.
	Merge(ctx context.Context, r Repository, account string, number int, commit string, required []string) error
	// MergeUnchecked is Merge for a change the person saw in full before they said yes to it, of the
	// team's file or of decisions on knowledge and never the work of a run: a commit on which no check
	// ran at all is merged too. A check that failed or has not ended holds it as in Merge, and so does
	// everything else.
	MergeUnchecked(ctx context.Context, r Repository, account string, number int, commit string) error
	// Touching returns every open pull request whose head is the branch of this repository, or whose
	// base is it, one from a fork too. It reads the list to its end or fails.
	Touching(ctx context.Context, r Repository, account, branch string) ([]PullRequest, error)
	// Close closes an open pull request whose last commit is commit, without a merge. A closed one is
	// done. A merged one, or one with another commit, is ErrRefused. It returns nil only when the forge
	// says that it is closed; an answer that is lost, or says otherwise, is ErrUnknown.
	Close(ctx context.Context, r Repository, account string, number int, commit string) error
}

// NewestPulls is how many pull requests at the most are looked at to tell whether checks run on them.
const NewestPulls = 3

// NewestListed is how many of the newest are listed to find those among: forks' are passed over.
const NewestListed = 20

// ChecksRun is what a look at the newest pull requests found.
type ChecksRun struct {
	// Seen says that a check ran or runs on one of them, Looked how many were looked at. None seen on none
	// says nothing.
	Seen   bool
	Looked int
}

// Signing is what the rules of a repository say of signed commits: whether its default branch, Base, takes only those
// (Into), and which of the other branches that were asked about do (On).
type Signing struct {
	Base string
	Into bool
	On   []string
}

// Preview is what a run would send, word for word.
type Preview struct {
	// Title and Body are empty when no pull request would be opened.
	Title, Body    string
	Branch, Commit string
	// Base is the branch the pull request goes into, "" when none would be opened.
	Base string
	// Repository is where it goes, as "host/owner/name", and Account who sends it.
	Repository, Account string
	// Files are the paths the commit changes, LeftOut the new ones it does not hold.
	Files, LeftOut []string
	// Digest names all of the above: what is sent after a yes has the same.
	Digest string
	// Changes are what the commit does to each of Files, in their order, for a person to look at. The
	// commit says it all, so the digest does not name them.
	Changes []FileChange
	// Words are the title, before the tracker's number, and the text, without Reel's last lines, as a
	// person edits them; Own names Reel's own text, and Reworded says that the words are a person's.
	Words    PullText
	Own      string
	Reworded bool
}

// FileChange is what a commit does to one file.
type FileChange struct {
	Path           string
	Added, Removed int
	// Lines are the changed lines as git prints them, from the first "@@" on and with no known key, and
	// Unshown is the sentence that says why there are none.
	Lines, Unshown string
	// AfterChecks says that it is a document the stage that writes knowledge changed and the verified
	// change did not: without it what is sent is still what was verified.
	AfterChecks bool
	// Unrelated says that only what it is bound to was changed, and not for this change (knowledge.Unrelated).
	Unrelated bool
}

// PullText is what a person may write of a pull request.
type PullText struct {
	Title, Text string
}

// Ending is how a pull request ended, if it has.
type Ending struct {
	// Open says that it has not ended. Merged that it was merged; neither is a closed one.
	Open, Merged bool
	// At is when it was merged, zero when the forge does not say.
	At time.Time
	// Base is the branch it was merged into.
	Base string
	// Holds says that the commit asked about is among the commits of a merged one. It is false too
	// when they cannot all be read.
	Holds bool
}

// ErrNoReviews says that Reel does not read the reviews of this forge.
var ErrNoReviews = errors.New("reviews are not read there")

// Reviews is the review of a pull request as the forge tells it, each list the oldest first. It is kept
// as it is in the contents, so its names in JSON stay.
type Reviews struct {
	Author string `json:"author"`
	// Opened is each time it was put up for review: when it was made, then each time a draft became ready.
	Opened []time.Time `json:"opened"`
	// Ended is when it was merged or closed, Approved since when the rules of the forge count it as
	// approved. Each is zero until then.
	Ended    time.Time `json:"ended,omitzero"`
	Approved time.Time `json:"approved,omitzero"`
	// Requests are those to review it, Asked who is still asked.
	Requests []Request  `json:"requests,omitempty"`
	Asked    []Reviewer `json:"asked,omitempty"`
	Reviews  []Review   `json:"reviews,omitempty"`
	// Pushes are the moves of its branch from one commit to another. PushesUnread says that they were not
	// read; there are none then.
	Pushes       []Push `json:"pushes,omitempty"`
	PushesUnread bool   `json:"pushes_unread,omitempty"`
}

// Asked is a pull request that may wait for a person's review. Whether it does, its Reviews say.
type Asked struct {
	PullRequest
	Title string
	// Mark is another one whenever the pull request changed. Nothing is read out of it.
	Mark string
}

// Found is what a look for the pull requests of a person found: in which repository, as whom, and the number of each
// address that leads to a pull request there.
type Found struct {
	Repository Repository
	Account    string
	Pulls      []Asked
	Numbers    map[string]int
}

// ReviewerKind tells a person from a bot and from a team.
type ReviewerKind string

const (
	ReviewerPerson ReviewerKind = "person"
	ReviewerBot    ReviewerKind = "bot"
	ReviewerTeam   ReviewerKind = "team"
)

// Reviewer is who was asked for a review or gave one. Name is "" for one the forge does not name.
type Reviewer struct {
	Name string       `json:"name"`
	Kind ReviewerKind `json:"kind"`
}

// Request asks somebody for a review.
type Request struct {
	Who Reviewer  `json:"who"`
	At  time.Time `json:"at"`
}

// Verdict is what a review said. One in a word Reel does not know is "".
type Verdict string

const (
	VerdictApproved  Verdict = "approved"
	VerdictChanges   Verdict = "changes_requested"
	VerdictCommented Verdict = "commented"
	// VerdictDismissed is a review that was taken back since, whatever it had said.
	VerdictDismissed Verdict = "dismissed"
)

// Review is one review. Commit is what was reviewed, "" when the forge does not say.
type Review struct {
	Who     Reviewer  `json:"who"`
	At      time.Time `json:"at"`
	Verdict Verdict   `json:"verdict"`
	Commit  string    `json:"commit,omitempty"`
}

// Push moved the branch from the commit Before to After.
type Push struct {
	At     time.Time `json:"at"`
	Before string    `json:"before"`
	After  string    `json:"after"`
}

// ErrRefused says that the forge did not merge and will not as things stand.
var ErrRefused = errors.New("the forge refused")

// ErrMerging says that the forge is merging the pull request at this moment: how that ends is not
// known yet, so it is neither open nor merged.
var ErrMerging = errors.New("the forge is merging it now")

// ErrUnpushed reports a commit that is not known to be in the default branch of the forge.
var ErrUnpushed = errors.New("the commit is not in the default branch")

// ErrConflict says that git cannot join a branch with its base by itself.
var ErrConflict = errors.New("the branch conflicts with its base")

// State is a pull request as the forge shows it.
type State struct {
	Merged, Closed, Draft bool
	// Head is the full hash of its last commit, Base the branch it goes into.
	Head, Base string
	// Passed, Failed and Pending count the checks of Head. One that was skipped or says neither yes
	// nor no is in none of them.
	Passed, Failed, Pending int
	// Red are the names of the checks that failed, sorted and each once, though several checks may have
	// one name. They are words of others.
	Red []string
	// Unnamed counts those of Failed that no name in Red speaks for.
	Unnamed int
	// Took is from the first start to the last end of the checks that ended.
	Took Span
	// Conflict says that it cannot be merged into its base as it is, Behind that a rule of the base
	// wants the branch to hold the base's latest commits, Blocked that a rule still asks for something
	// else, such as a review. All are false while the forge does not know.
	Conflict, Behind, Blocked bool
	// Missing are the required names that no check of Head proves, in the order they were asked, nil for a
	// pull request that is over.
	Missing []string
}

// Span is a stretch of time, zero while the forge does not say.
type Span struct{ Began, Done time.Time }

// Add widens the span by a check that ran from began to done. A time that is not known is zero.
func (s *Span) Add(began, done time.Time) {
	if !began.IsZero() && (s.Began.IsZero() || began.Before(s.Began)) {
		s.Began = began
	}
	if done.After(s.Done) {
		s.Done = done
	}
}

// Said is the span when it is one: both ends known and the last after the first.
func (s Span) Said() Span {
	if s.Began.IsZero() || !s.Done.After(s.Began) {
		return Span{}
	}
	return s
}

// Missing are the required names that are not proven. succeeded holds, for each name of a check that ran,
// whether every one of that name succeeded: a skipped, neutral, cancelled or unfinished one did not.
func Missing(required []string, succeeded map[string]bool) (out []string) {
	for _, name := range required {
		if !succeeded[name] && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// Held is what is known of a branch in one place, beside the commit a run made.
type Held string

const (
	// HeldUnknown: the place did not answer, or could not be read. It is never HeldNone.
	HeldUnknown Held = "unknown"
	// HeldNone: there is no branch of that name.
	HeldNone Held = "none"
	// HeldOurs: the branch holds the commit of the run, HeldOther another one.
	HeldOurs  Held = "ours"
	HeldOther Held = "other"
	// HeldThere: the branch is there and nobody can tell which commit the run made.
	HeldThere Held = "there"
	// HeldNoForge: origin names no repository of a forge, so there is nobody to ask.
	HeldNoForge Held = "no_forge"
	// HeldUnasked: Reel could not ask the forge, such as for want of a chosen account.
	HeldUnasked Held = "unasked"
)

// PullState is what is known of a pull request of a run.
type PullState string

const (
	PullUnknown PullState = "unknown"
	PullNone    PullState = "none"
	PullOpen    PullState = "open"
	PullMerged  PullState = "merged"
	PullClosed  PullState = "closed"
	// PullUnattributed: the branch has one and nobody can tell which commit the run made.
	PullUnattributed PullState = "unattributed"
	PullNoForge      PullState = "no_forge"
	PullUnasked      PullState = "unasked"
)

// Taken is what a person was shown of a connection that they take back.
type Taken struct {
	// Commit is the one Reel made on the branch, Sent says that the branch was shown on the forge, and
	// Pull is the address of the open pull request that was shown, "" for none.
	Commit string
	Sent   bool
	Pull   string
}

// Sent is what is out there of a run whose sending has no known outcome.
type Sent struct {
	// Branch is the name the run sends under, "" when it could not be worked out.
	Branch string
	// Local is the branch in the project's own repository, Remote the one on the forge.
	Local, Remote Held
	// Pull is the pull request that holds the run's commit; PullRequest is set for open, merged and
	// closed.
	Pull        PullState
	PullRequest PullRequest
	// NoOrigin says that the checkout has no remote named origin, so there is no forge to hold anything.
	NoOrigin bool
}
