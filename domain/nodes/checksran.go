package nodes

import (
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// checksRan is written with each verification of a run: "all", "none", or "part" and the profiles that
// Reel does not run.
const checksRan = "checks.ran"

// OwnChecks is what is known of the checks of the project that Reel itself ran for a run. The checks of
// the forge are none of them.
type OwnChecks struct {
	// Known is false for a run verified by a Reel that did not write it down.
	Known bool
	// Ran says that a check ran and passed, or that a change of documents gave them nothing to do.
	Ran bool
	// Without are the profiles that Reel does not run.
	Without []string
}

// All reports whether the work was checked by Reel. Only such work is merged without a person's yes, but
// by the autopilot without stops, which records what was not.
func (o OwnChecks) All() bool { return o.Known && o.Ran && len(o.Without) == 0 }

// Lack is what Reel says of the checks that it did not run, "" when it ran them all.
func (o OwnChecks) Lack() string {
	switch {
	case !o.Known:
		return "Reel cannot tell whether it ran its own"
	case !o.Ran:
		return "Reel ran none of its own"
	case len(o.Without) > 0:
		return "Reel does not run those of " + strings.Join(o.Without, ", ")
	}
	return ""
}

// OwnChecksOf is what the last verification of a run says of Reel's own checks. A word it does not know
// is as none at all: not known.
func OwnChecksOf(tx Tx, run string) (OwnChecks, error) {
	said, found, err := eventOf(tx, run, checksRan)
	if err != nil || !found {
		return OwnChecks{}, err
	}
	words := strings.Fields(said.Reason)
	switch {
	case len(words) == 1 && words[0] == "all":
		return OwnChecks{Known: true, Ran: true}, nil
	case len(words) == 1 && words[0] == "none":
		return OwnChecks{Known: true}, nil
	case len(words) > 1 && words[0] == "part":
		return OwnChecks{Known: true, Ran: true, Without: words[1:]}, nil
	}
	return OwnChecks{}, nil
}

// ownChecks is the word for a verification. Its text counts only where Reel asked for the checks: else
// an agent wrote all of it.
func ownChecks(res executors.Result) string {
	ran, without := artifacts.RanHere(res.Artifact)
	switch {
	case !res.Checked || !ran:
		return "none"
	case len(without) > 0:
		return "part " + strings.Join(without, " ")
	}
	return "all"
}
