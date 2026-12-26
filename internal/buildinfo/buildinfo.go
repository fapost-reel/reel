// Package buildinfo says which build of Reel is running.
package buildinfo

import (
	"runtime/debug"
	"time"

	"github.com/fapost-reel/reel"
)

// Version is the number in VERSION and, past a "+", the commit of the running build. The "+" says
// that it does not promise to be that release: a release is what has a release.json beside it.
func Version() string {
	b, _ := Current()
	return b.Version()
}

// Build is the commit the running build was made from.
type Build struct {
	Commit string
	// At is when the commit was made.
	At time.Time
	// Changed says that the build holds changes that are in no commit.
	Changed bool
}

// Version is what Version says of this build.
func (b Build) Version() string {
	commit := b.Commit
	if commit == "" {
		commit = "unknown"
	}
	if b.Changed {
		commit += ".changed"
	}
	return reel.Version() + "+" + commit
}

// Current is the commit of the running build; ok is false for a build that carries none, such as
// one made outside a checkout.
func Current() (Build, bool) {
	return buildOf(debug.ReadBuildInfo())
}

func buildOf(info *debug.BuildInfo, ok bool) (b Build, known bool) {
	if !ok || info == nil {
		return Build{}, false
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Commit = s.Value
		case "vcs.time":
			b.At, _ = time.Parse(time.RFC3339, s.Value)
		case "vcs.modified":
			b.Changed = s.Value == "true"
		}
	}
	// The length a person reads a commit at.
	b.Commit = b.Commit[:min(len(b.Commit), 7)]
	return b, b.Commit != ""
}
