package settings

import (
	"path"
	"strings"
)

// Derived is what the profiles of a commit ask a run's tree to be given beside the commit.
type Derived struct {
	// Carry are ignored paths of the project's folder, each once, in the order of the stack.
	Carry []DerivedPath
	// Locks are the files that say whether what is carried is as old as the commit.
	Locks []string
}

// DerivedPath is one path of carry, with the install command of the profile that named it first.
type DerivedPath struct{ Path, Install string }

// CleanDerived is a profile's path without its closing slashes, or why it names nothing a tree may be
// given, by Jig's pathProblem: only the project's own files, and neither Jig's nor git's.
func CleanDerived(p string) (clean, why string) {
	clean = strings.TrimRight(p, "/")
	switch {
	case clean == "":
		return "", "it names nothing"
	case path.IsAbs(p):
		return "", "it is an absolute path"
	case strings.ContainsAny(p, " \t\r\n"):
		return "", "it has a blank in it"
	}
	for part := range strings.SplitSeq(clean, "/") {
		switch {
		case part == "" || part == "." || part == "..":
			return "", "it is not a plain path inside the project"
		// APFS takes .GIT for .git.
		case strings.EqualFold(part, ".ai") || strings.EqualFold(part, ".git"):
			return "", "it lies in " + strings.ToLower(part)
		}
	}
	return clean, ""
}

// HoldsSecrets reports whether a path is a .env file or lies in a folder of that name. No profile
// brings one into a tree: whether an agent reads it is the person's choice.
func HoldsSecrets(p string) bool {
	for part := range strings.SplitSeq(p, "/") {
		if part = strings.ToLower(part); part == ".env" || strings.HasPrefix(part, ".env.") {
			return true
		}
	}
	return false
}
