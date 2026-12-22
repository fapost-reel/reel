package jigformat

import (
	"path"
	"strings"
)

// classify names the format of a corpus file by its path, or returns "" for a file nothing here
// accounts for. "opaque" is a file Reel passes through and neither reads nor edits.
func classify(p string) string {
	switch name := path.Base(p); name {
	case "state", "receipt":
		return "flat"
	case "queue":
		return "queue"
	case "findings", "autopilot", "gate-answers", "loops", "waivers", "red-first":
		return "table"
	case "roadmap.md":
		return "roadmap"
	case "change":
		return "opaque"
	default:
		if strings.HasSuffix(name, ".md") {
			return "document"
		}
		return ""
	}
}
