// Package builds says which build of Reel may take over the records: what builds.json holds, how it
// moves from one build to the next and back, and which builds are kept. It reads no file.
package builds

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Check is what a check of a build came to. Unknown is never passed.
type Check string

const (
	Passed  Check = "passed"
	Failed  Check = "failed"
	Unknown Check = "unknown"
)

// Build is what build.json says of one build.
type Build struct {
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
	// GitHub is the check named "checks" for exactly this commit, Mac the tests of the packages that
	// Linux does not build, run on this Mac.
	GitHub Check `json:"github"`
	Mac    Check `json:"mac"`
}

// State is what builds.json holds.
type State struct {
	Version  int      `json:"version"`
	Current  string   `json:"current"`
	Previous string   `json:"previous,omitempty"`
	Back     Back     `json:"back,omitzero"`
	Trying   *Trying  `json:"trying,omitempty"`
	Failed   *Failure `json:"failed,omitempty"`
}

// Back is what going back to the previous build takes.
type Back struct {
	Copy  string `json:"copy,omitempty"`
	Event int64  `json:"event,omitempty"`
}

// Trying is a switch that is not confirmed.
type Trying struct {
	Commit string `json:"commit"`
	Back   bool   `json:"back,omitempty"`
	Return string `json:"return,omitempty"`
}

// Failure is a build that did not start.
type Failure struct {
	Commit    string    `json:"commit"`
	Why       string    `json:"why"`
	At        time.Time `json:"at"`
	Dismissed bool      `json:"dismissed,omitempty"`
}

// kept is how many of the newest builds stay beside the current and the previous one.
const kept = 3

// Missing names the checks of a build that did not pass, none when it may take over.
func Missing(b Build) (out []string) {
	say := func(check Check, what string) {
		switch check {
		case Passed:
		case Failed:
			out = append(out, what+" failed")
		default:
			out = append(out, what+" is not known to have passed")
		}
	}
	say(b.GitHub, "the check “checks” on GitHub")
	say(b.Mac, "the tests on this Mac")
	return out
}

func find(list []Build, commit string) (Build, bool) {
	i := slices.IndexFunc(list, func(b Build) bool { return b.Commit == commit })
	if i < 0 {
		return Build{}, false
	}
	return list[i], true
}

// newestFirst orders builds by the time of their commits.
func newestFirst(list []Build) []Build {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b Build) int { return b.At.Compare(a.At) })
	return list
}

// newer reports whether b was made of a later commit than the current build.
func newer(s State, list []Build, b Build) bool {
	current, ok := find(list, s.Current)
	return b.Commit != s.Current && (!ok || b.At.After(current.At))
}

// Offer is the newest build past the current one, which the page offers. It may lack a check.
func Offer(s State, list []Build) (Build, bool) {
	for _, b := range newestFirst(list) {
		if newer(s, list, b) {
			return b, true
		}
	}
	return Build{}, false
}

var errUnderWay = errors.New("A switch is already under way.")

// MaySwitch is the build of the commit where the current one may be switched to it.
func MaySwitch(s State, list []Build, commit string) (Build, error) {
	b, ok := find(list, commit)
	switch {
	case s.Trying != nil:
		return b, errUnderWay
	case !ok:
		return b, errors.New("There is no such build.")
	case !newer(s, list, b):
		return b, errors.New("That build is not newer than the one that runs.")
	}
	if missing := Missing(b); len(missing) > 0 {
		return b, fmt.Errorf("That build is not checked: %s.", strings.Join(missing, ", and "))
	}
	return b, nil
}

// Kept are the commits whose builds stay: the current one, the previous one, the one being tried and
// the newest few.
func Kept(s State, list []Build) []string {
	out := []string{}
	add := func(commit string) {
		if commit != "" && !slices.Contains(out, commit) {
			out = append(out, commit)
		}
	}
	add(s.Current)
	add(s.Previous)
	if s.Trying != nil {
		add(s.Trying.Commit)
	}
	for i, b := range newestFirst(list) {
		if i < kept {
			add(b.Commit)
		}
	}
	return out
}

// GoBack says whether the previous build may take over again, and whether that takes putting the
// copy of the records back. last is the number of the last event of the journal now.
func GoBack(s State, last int64) (returns bool, err error) {
	switch {
	case s.Trying != nil:
		return false, errUnderWay
	case s.Previous == "":
		return false, errors.New("There is no earlier build to go back to.")
	case s.Back.Copy == "":
		return false, nil
	}
	return true, s.MayReturn(last)
}

// MayReturn says why the copy of the records may not be put back: the journal went on since it was made.
func (s State) MayReturn(last int64) error {
	if last > s.Back.Event {
		return errors.New("This build changed how the records are kept and has worked since: going back would lose that work and the trees of those runs. Mend it with a newer build.")
	}
	return nil
}

// Try begins a switch, which only Confirm makes final.
func (s State) Try(commit string, back bool) (State, error) {
	if s.Trying != nil {
		return s, errUnderWay
	}
	s.Trying = &Trying{Commit: commit, Back: back}
	return s, nil
}

// Confirm makes the build that was tried the current one. copied is the copy made before its
// migrations, "" for none, and event the last one of its journal. After going back there is nothing
// further to go back to: the newer build is offered again.
func (s State) Confirm(copied string, event int64) State {
	if s.Trying == nil {
		return s
	}
	previous, back := s.Current, Back{Copy: copied, Event: event}
	if s.Trying.Back {
		previous, back = "", Back{}
	}
	s.Previous, s.Current, s.Back, s.Trying, s.Failed = previous, s.Trying.Commit, back, nil, nil
	return s
}

// GiveUp ends a switch that did not happen, with why.
func (s State) GiveUp(why string, at time.Time) State {
	if s.Trying == nil {
		return s
	}
	s.Failed, s.Trying = &Failure{Commit: s.Trying.Commit, Why: why, At: at}, nil
	return s
}
