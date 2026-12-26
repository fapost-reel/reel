// Package reel holds what stands at the root of Reel's repository.
package reel

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var version string

// Version is the number in VERSION: that of the last release, or 0.0.0 before the first. It does not
// say that a build is that release.
func Version() string { return strings.TrimSpace(version) }
