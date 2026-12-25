// Package buildinfo says which build of Reel is running.
package buildinfo

import (
	"runtime/debug"
	"time"
)

// Unknown is the version of a build that carries none; it says so instead of leaving a blank.
const Unknown = "unknown"

// Version returns the version of the running build, or Unknown.
func Version() string {
	return versionOf(debug.ReadBuildInfo())
}

func versionOf(info *debug.BuildInfo, ok bool) string {
	// "(devel)" is the toolchain saying it had no version to stamp.
	if !ok || info == nil || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return Unknown
	}

	return info.Main.Version
}

// Build is the commit the running build was made from.
type Build struct {
	Commit string
	// At is when the commit was made.
	At time.Time
	// Changed says that the build holds changes that are in no commit.
	Changed bool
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
