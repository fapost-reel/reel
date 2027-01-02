package builds

import (
	"errors"
	"fmt"
	"strings"
)

// Main is said of a build that was made to follow the one that runs on main: the commit it was made of passed the check on
// GitHub, stands on main's own line and holds the commit named.
type Main struct {
	// Holds is the build that was the current one when this one was made.
	Holds string `json:"holds"`
}

var errMadeForAnother = errors.New("That build of main was made to follow another build than the one that runs. Run `make main` again in Reel's own repository.")

// follows reports whether b was made to follow the build that runs. Its place on main was told from git, so no time of a commit
// is compared.
func (s State) follows(b Build) bool {
	return b.Main != nil && b.Main.Holds == s.Current && b.Commit != s.Current
}

// OfferMain is the newest build of main made to follow the one that runs, or the newest unfit one where there is no other. It may
// lack a check.
func OfferMain(s State, list []Build) (out Build, ok bool) {
	for _, b := range newestFirst(list) {
		switch {
		case !s.follows(b):
		case b.Unfit == "":
			return b, true
		case !ok:
			out, ok = b, true
		}
	}
	return out, ok
}

// MissingOfMain names what keeps a build of main from taking over. The tests of this Mac are not asked for, and one that is known to
// have failed them does not pass.
func MissingOfMain(b Build) []string {
	if b.Mac != Failed {
		b.Mac = Passed
	}
	return Missing(b)
}

// MayMoveToMain is the build of the commit where a person who wants this Mac on main may switch to it.
func MayMoveToMain(s State, list []Build, commit string) (Build, error) {
	b, ok := find(list, commit)
	switch {
	case s.Trying != nil:
		return b, errUnderWay
	case !ok:
		return b, errNoBuild
	case !s.follows(b):
		return b, errMadeForAnother
	}
	if missing := MissingOfMain(b); len(missing) > 0 {
		return b, fmt.Errorf("That build is not checked: %s.", strings.Join(missing, ", and "))
	}
	return b, nil
}

// OnMain reports whether the Mac is past its releases: the person chose main and a build of it that is no release runs. Until then
// releases go on being offered, so that a build of main that does not start leaves nobody without the next release.
func OnMain(chosen bool, s State, list []Build) bool {
	current, ok := find(list, s.Current)
	return chosen && ok && current.Main != nil && current.Release == nil
}
