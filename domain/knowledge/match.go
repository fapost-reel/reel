package knowledge

import (
	"path"
	"slices"
	"strings"
)

// globals are the documents every stage is given whole, in Jig's order. Their front matter
// decides nothing.
var globals = []string{".ai/knowledge/GLOSSARY.md", ".ai/knowledge/ARCHITECTURE.md", ".ai/knowledge/RULES.md"}

// inForce reports whether a status is that of a document somebody accepted.
func inForce(status string) bool { return status == "active" || status == "accepted" }

// globMatch is Jig's reading of a "paths" glob: "*" is the one wildcard and crosses "/", "**/"
// and "**" are "*", and a trailing "/" is everything below.
func globMatch(glob, file string) bool {
	glob = strings.ReplaceAll(strings.ReplaceAll(glob, "**/", "*"), "**", "*")
	if strings.HasSuffix(glob, "/") {
		glob += "*"
	}
	parts := strings.Split(glob, "*")
	if len(parts) == 1 {
		return file == glob
	}
	rest, ok := strings.CutPrefix(file, parts[0])
	if !ok {
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		at := strings.Index(rest, part)
		if at < 0 {
			return false
		}
		rest = rest[at+len(part):]
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}

// matchesAny reports whether a glob matches one of the files. An empty line is no file.
func matchesAny(glob string, files []string) bool {
	return slices.ContainsFunc(files, func(f string) bool { return f != "" && globMatch(glob, f) })
}

// sourceReadable reports whether the file a stub links is a regular file of the commit. A path
// that could leave the repository is not, and neither is one under a link.
func (b Base) sourceReadable(source string) bool {
	if strings.HasPrefix(source, "/") || strings.HasPrefix(source, "../") || strings.Contains(source, "/../") ||
		strings.HasSuffix(source, "..") || strings.HasSuffix(source, "/") {
		return false
	}
	return b.Tree[path.Clean(source)].Regular
}

// blob is the hash of the source in the commit.
func (b Base) blob(source string) string { return b.Tree[path.Clean(source)].Object }

// sourceProblem is why a path cannot be linked, "" when it can.
func sourceProblem(source string) string {
	const aiDir = ".ai"
	slashed := "/" + source + "/"
	switch {
	case source == "":
		return "empty path"
	case strings.HasPrefix(source, "/"):
		return "must be repository-relative"
	case strings.ContainsAny(source, "\n\t#\"\\()[]"):
		return "may not contain '#', '\"', a backslash, brackets, parentheses, a tab or a newline"
	case strings.Contains(slashed, "/../") || strings.Contains(slashed, "/./") || strings.Contains(slashed, "//"):
		return "must be a plain file path without dot segments"
	case source == aiDir || strings.HasPrefix(source, aiDir+"/"):
		return "may not point inside " + aiDir + "/"
	case strings.Contains(strings.ToLower(slashed), "/.git/"):
		return "may not point inside .git/"
	case strings.ToLower(path.Base(source)) == "claude.local.md":
		return "CLAUDE.local.md is never linked"
	}
	return ""
}
