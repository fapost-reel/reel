// Package release says whether a change raises the version a project declares, which Reel never
// merges by itself, and what makes a release of Reel itself: the number a tag names and the notes of
// the change log. It reads the contents it is given and nothing else.
package release

import (
	"bytes"
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Files are the root files a project declares its version in, in Jig's order.
var Files = []string{"VERSION", "package.json", "composer.json", "pyproject.toml", "Cargo.toml", "scripts/VERSION"}

// Sides are one of the Files before and after a change, nil where it is not there. Unreadable says
// that it is something whose content cannot be told, such as a link.
type Sides struct {
	Before, After []byte
	Unreadable    bool
}

// Change is what a change does to the version. File, Old and New are set for a raise. Known is false
// when it cannot be told whether there is one.
type Change struct {
	Known          bool
	File, Old, New string
}

// Compare is what the change of the files, by their names, does to the version. A raise found in one
// file stands, whatever could not be told of another.
func Compare(files map[string]Sides) Change {
	known := true
	for _, file := range Files {
		sides, ok := files[file]
		if !ok {
			continue
		}
		before, readBefore := read(file, sides.Before)
		after, readAfter := read(file, sides.After)
		if sides.Unreadable || !readBefore || !readAfter {
			known = false
			continue
		}
		for i := range after {
			// A version may move from one place to another, so one that is new or gone in its place is
			// compared with what the others say.
			old, now := before[i], after[i]
			if old == "" {
				old = cmp.Or(before...)
			}
			if now == "" {
				now = cmp.Or(after...)
			}
			if raised(old, now) {
				return Change{Known: true, File: file, Old: old, New: now}
			}
		}
	}
	return Change{Known: known}
}

var numbers = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// raised says whether now is a raise of old. Of two numbers only a newer one is; what cannot be
// compared as numbers is raised by any change.
func raised(old, now string) bool {
	if old == "" || now == "" || old == now {
		return false
	}
	from, to := numbers.FindStringSubmatch(strings.TrimPrefix(old, "v")), numbers.FindStringSubmatch(strings.TrimPrefix(now, "v"))
	if from == nil || to == nil {
		return true
	}
	for i := 1; i <= 3; i++ {
		// As digits, so that no number is too long.
		x, y := strings.TrimLeft(from[i], "0"), strings.TrimLeft(to[i], "0")
		if x != y {
			return cmp.Or(cmp.Compare(len(y), len(x)), strings.Compare(y, x)) > 0
		}
	}
	return false
}

var jsonLine = regexp.MustCompile(`^[ \t\n\v\f\r]*"version"[ \t\n\v\f\r]*:[ \t\n\v\f\r]*"([^"]*)"`)

// read is the versions a file declares, one for each place of its kind, "" where it declares none,
// and whether it could be read.
func read(file string, content []byte) ([]string, bool) {
	switch file {
	case "VERSION", "scripts/VERSION":
		for line := range strings.SplitSeq(string(content), "\n") {
			if v := strings.TrimRight(strings.TrimLeft(line, " \t"), " \t\r"); v != "" {
				return []string{v}, true
			}
		}
		return []string{""}, true
	case "package.json", "composer.json":
		return readJSON(content)
	case "pyproject.toml":
		return []string{table(content, "[project]"), table(content, "[tool.poetry]")}, true
	case "Cargo.toml":
		// A workspace's version is the one of the packages that take theirs from it.
		return []string{table(content, "[package]"), table(content, "[workspace.package]")}, true
	}
	return nil, false
}

// readJSON takes the top-level "version" of a JSON file, so that neither a nested one nor a file of
// one line hides it. Where there is none to take, the first line that begins with the key says it,
// as in Jig. A file that is no JSON, says nothing so and yet holds the key cannot be told.
func readJSON(content []byte) ([]string, bool) {
	// A map, since a struct would take the key in any case of letters.
	var top map[string]json.RawMessage
	var v *string
	if json.Unmarshal(content, &top) == nil && json.Unmarshal(top["version"], &v) == nil && v != nil {
		return []string{*v}, true
	}
	for line := range strings.SplitSeq(string(content), "\n") {
		if m := jsonLine.FindStringSubmatch(line); m != nil {
			return []string{m[1]}, true
		}
	}
	return []string{""}, json.Valid(content) || !bytes.Contains(content, []byte(`"version"`))
}

var (
	header   = regexp.MustCompile(`^[ \t]*\[`)
	assigned = regexp.MustCompile(`^[ \t]*version[ \t]*=[ \t]*["']`)
)

// table is the first version = "…" inside the named table of a TOML file, or "".
func table(content []byte, named string) string {
	in := false
	for line := range strings.SplitSeq(string(content), "\n") {
		switch {
		case header.MatchString(line):
			// A header is read up to its first "]", its spaces aside.
			name, _, closed := strings.Cut(line, "]")
			name = strings.NewReplacer(" ", "", "\t", "", "\r", "").Replace(name)
			in = closed && name+"]" == named
		case in && assigned.MatchString(line):
			_, v, _ := strings.Cut(line, "=")
			v = strings.TrimLeft(v, " \t")
			v, _, _ = strings.Cut(v[1:], v[:1])
			return v
		}
	}
	return ""
}

// Of is the version a release tag names: "vX.Y.Z" and nothing beside it. 0.0.0 says that there is no
// release yet, so no tag names it.
func Of(tag string) (string, bool) {
	version, ok := strings.CutPrefix(tag, "v")
	if !ok || !Valid(version) || version == "0.0.0" {
		return "", false
	}
	return version, true
}

var written = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// Valid says whether a version is X.Y.Z, without leading zeros.
func Valid(version string) bool { return written.MatchString(version) }

// Step is which part of X.Y.Z next raises by one over last, "" where it is no such step.
func Step(last, next string) string {
	if !Valid(last) || !Valid(next) {
		return ""
	}
	from := strings.Split(last, ".")
	for part, name := range []string{"major", "minor", "patch"} {
		n, err := strconv.Atoi(from[part])
		if err != nil {
			return ""
		}
		want := slices.Clone(from)
		want[part] = strconv.Itoa(n + 1)
		for i := part + 1; i < len(want); i++ {
			want[i] = "0"
		}
		if next == strings.Join(want, ".") {
			return name
		}
	}
	return ""
}

// Later says whether b is a later number than a. What is no number is later than nothing.
func Later(a, b string) bool { return Valid(a) && Valid(b) && raised(a, b) }
