package jigformat

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// What Jig installed in a project stands in .ai/manifest: "key: value" lines, "---", then a line
// "<git blob> <path>" for each file. The marked part of AGENTS.md and the hooks are in the header, as
// "<hash> <path>" (core/install/manifest.ts and section.ts of Jig 1.5.0).

// ManifestPath is where Jig keeps its manifest.
const ManifestPath = ".ai/manifest"

// KnownMajor is the major version of Jig whose files this package knows. Jig gives its format no
// version of its own but for the queue, so the version of the Jig that wrote the project stands for it.
const KnownMajor = "1"

// ErrUnknownFormat reports a project written by a Jig of a major version this Reel does not know.
var ErrUnknownFormat = errors.New("jigformat: unknown major version of Jig")

// ManifestFile is a file, or a part of one, as Jig installed it: the hash of its content and its path.
type ManifestFile struct{ Hash, Path string }

// Manifest is what Jig says it installed.
type Manifest struct {
	Version, Mode string
	Adapters      []string
	// Section is Jig's part of the instructions, empty where Jig owns none. Hooks are the groups in the
	// runtimes' own files.
	Section ManifestFile
	Hooks   []ManifestFile
	Files   []ManifestFile
}

var version = regexp.MustCompile(`^([0-9]+)\.[0-9]+\.[0-9]+`)

// ParseManifest reads a manifest, as Jig does with either line ending.
func ParseManifest(b []byte) (m Manifest, err error) {
	body := false
	for _, l := range split(b) {
		text := strings.TrimSuffix(l.text, "\r")
		if body && text != "" {
			f, ok := manifestFile(text)
			if !ok {
				return Manifest{}, fmt.Errorf("jigformat: the manifest has a line that names no file: %q", text)
			}
			m.Files = append(m.Files, f)
		}
		if body {
			continue
		}
		if text == "---" {
			body = true
			continue
		}
		key, value, _ := strings.Cut(text, ":")
		value = strings.TrimSpace(value)
		switch {
		case key == "jig.version":
			m.Version = value
		case key == "jig.mode":
			m.Mode = value
		case key == "adapters":
			m.Adapters = InlineList(value)
		case key == "instructions.section":
			m.Section, _ = manifestFile(value)
		case strings.HasPrefix(key, "hook."):
			if f, ok := manifestFile(value); ok {
				m.Hooks = append(m.Hooks, f)
			}
		}
	}
	if v := version.FindStringSubmatch(m.Version); v == nil || v[1] != KnownMajor {
		return Manifest{}, fmt.Errorf("%w: the project was written by Jig %q, and this Reel knows Jig %s.x", ErrUnknownFormat, m.Version, KnownMajor)
	}
	if !body {
		return Manifest{}, errors.New("jigformat: the manifest is cut off: it has no \"---\"")
	}
	return m, nil
}

func manifestFile(text string) (ManifestFile, bool) {
	hash, path, ok := strings.Cut(text, " ")
	return ManifestFile{hash, path}, ok && hash != "" && path != ""
}

// The lines around Jig's part of the instructions.
const (
	JigBegin = "<!-- jig:begin -->"
	JigEnd   = "<!-- jig:end -->"
)

// ErrBrokenSection reports markers that are not one beginning and one end after it.
var ErrBrokenSection = errors.New("jigformat: the markers are not one beginning and one end after it")

// Marked is a file parted at a marked section. The three parts make the file.
type Marked struct {
	Found bool
	// Whole is the section with its markers.
	Head, Whole, Tail []byte
}

// FindSection finds the section between two marker lines. Like Jig it allows blanks after a marker.
func FindSection(file []byte, begin, end string) (Marked, error) {
	var from, to []int
	ls := split(file)
	for i, l := range ls {
		switch strings.TrimRight(l.text, blanks) {
		case begin:
			from = append(from, i)
		case end:
			to = append(to, i)
		}
	}
	if len(from) == 0 && len(to) == 0 {
		return Marked{Head: file}, nil
	}
	if len(from) != 1 || len(to) != 1 || from[0] > to[0] {
		return Marked{}, fmt.Errorf("%w: %s, %s", ErrBrokenSection, begin, end)
	}
	return Marked{true, ls[:from[0]].bytes(), ls[from[0] : to[0]+1].bytes(), ls[to[0]+1:].bytes()}, nil
}

// Inside is the text between the markers with no carriage return, which is what Jig hashes.
func (s Marked) Inside() []byte {
	ls := split(s.Whole)
	if len(ls) < 2 {
		return nil
	}
	return bytes.ReplaceAll(ls[1:len(ls)-1].bytes(), []byte("\r"), nil)
}
