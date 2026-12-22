// Package buildinfo says which build of Reel is running.
package buildinfo

import "runtime/debug"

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
