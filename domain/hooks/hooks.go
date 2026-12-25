// Package hooks is a project's scripts that run once a pull request is opened or merged: what
// .reel/hooks.yaml may say, and the digest of what a person allows of it. The adapter reads the file and
// the scripts from a commit.
package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// File is the list of a project's scripts, Folder holds them.
	File   = ".reel/hooks.yaml"
	Folder = ".reel/hooks"
	// Merged is the moment Reel recorded that a run's pull request is merged, Opened the one a run of
	// Reel opened it.
	Merged = "merged"
	Opened = "opened"
	// DefaultTimeout is how long a script may run when its entry says nothing, MaxTimeout the most
	// an entry may ask for.
	DefaultTimeout = 10 * time.Minute
	MaxTimeout     = time.Hour
	// maxBytes bounds the scripts a person is shown and Reel keeps in memory.
	maxBytes = 1 << 20
)

// ErrInvalid is a hooks file or a folder of scripts that Reel does not take.
var ErrInvalid = errors.New("hooks: the project's scripts cannot be taken")

// Declared is File as it is written.
type Declared struct {
	Schema int                `yaml:"schema"`
	After  map[string][]Entry `yaml:"after"`
}

// Entry is one script of the list.
type Entry struct {
	Run     string `yaml:"run"`
	Timeout string `yaml:"timeout"`
	Ask     bool   `yaml:"ask"`
}

// Source is a file under Folder, as git holds it.
type Source struct {
	Path, Mode string
	Content    []byte
}

// Executable reports whether git holds the file as one.
func (s Source) Executable() bool { return s.Mode == "100755" }

// Hook is a script to run at a moment.
type Hook struct {
	Moment  string
	Run     string
	Timeout time.Duration
	// Ask has a person press before every start.
	Ask bool
}

// moments are those there are, in the order a set holds their scripts.
var moments = []string{Merged, Opened}

// Set is what a commit declares: the lists in their order, that of the merge first, every file under
// Folder by path, and the digest of both.
type Set struct {
	Hooks  []Hook
	Files  []Source
	Digest string
}

// Build checks what a commit declares against the files under Folder, and names what was checked by a
// digest. What it refuses says what to put right.
func Build(declared Declared, files []Source) (Set, error) {
	refused := func(format string, args ...any) (Set, error) {
		return Set{}, fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
	}
	if declared.Schema != 1 {
		return refused("%s: write \"schema: 1\", the only form there is", File)
	}
	for moment := range declared.After {
		if !slices.Contains(moments, moment) {
			return refused("%s: there is no moment %q; those there are: after, %s and %s", File, moment, Merged, Opened)
		}
	}
	set := Set{Files: slices.Clone(files)}
	slices.SortFunc(set.Files, func(a, b Source) int { return strings.Compare(a.Path, b.Path) })
	size := 0
	// A disk that folds case would keep one of two such files, maybe not the one that was read.
	folded := map[string]string{}
	there := map[string]bool{}
	for _, f := range set.Files {
		if f.Mode != "100644" && f.Mode != "100755" {
			return refused("%s is not a regular file; a link would run what was not shown", f.Path)
		}
		if other, twice := folded[strings.ToLower(f.Path)]; twice {
			return refused("%s and %s differ in case alone; rename one of them", other, f.Path)
		}
		folded[strings.ToLower(f.Path)], there[f.Path] = f.Path, true
		if size += len(f.Content); size > maxBytes {
			return refused("%s is too large: the files hold more than 1 MiB together", Folder)
		}
		if bytes.IndexByte(f.Content, 0) >= 0 || !utf8.Valid(f.Content) {
			return refused("%s is not a text, so nobody could read what they allow; keep it outside %s", f.Path, Folder)
		}
		// Such a character orders the letters on the page otherwise than they run.
		if strings.ContainsFunc(string(f.Content), reorders) || strings.ContainsFunc(f.Path, reorders) {
			return refused("%s holds a character that changes the direction of text; take it out", f.Path)
		}
	}
	for _, moment := range moments {
		listed := map[string]bool{}
		for _, e := range declared.After[moment] {
			if e.Run == "" {
				return refused("%s: an entry has no \"run\"", File)
			}
			if !strings.HasPrefix(e.Run, Folder+"/") || path.Clean(e.Run) != e.Run {
				return refused("%s: %q: a script is a file inside %s/, written without \"..\"", File, e.Run, Folder)
			}
			if listed[e.Run] {
				return refused("%s: %s stands twice; a script stands once under a moment", File, e.Run)
			}
			if listed[e.Run] = true; !there[e.Run] {
				return refused("%s: %s is not there; commit it", File, e.Run)
			}
			limit := DefaultTimeout
			if e.Timeout != "" {
				var err error
				if limit, err = time.ParseDuration(e.Timeout); err != nil || limit <= 0 || limit > MaxTimeout {
					return refused("%s: %s: timeout %q: write a time such as 30m, at most 1h", File, e.Run, e.Timeout)
				}
			}
			set.Hooks = append(set.Hooks, Hook{Moment: moment, Run: e.Run, Timeout: limit, Ask: e.Ask})
		}
	}
	set.Digest = digest(set)
	return set, nil
}

func reorders(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }

// digest names the list and every file. Each text stands behind its length, so that no two sets read
// alike.
func digest(set Set) string {
	all := sha256.New()
	put := func(texts ...string) {
		for _, text := range texts {
			fmt.Fprintf(all, "%d:%s", len(text), text)
		}
	}
	list := func(moment string) (of []Hook) {
		for _, h := range set.Hooks {
			if h.Moment == moment {
				of = append(of, h)
			}
		}
		return of
	}
	entries := func(of []Hook) {
		put(fmt.Sprint(len(of)))
		for _, h := range of {
			put(h.Run, h.Timeout.String(), fmt.Sprint(h.Ask))
		}
	}
	put("hooks 1")
	entries(list(Merged))
	// A list of the merge alone is named as it was before there was a second moment: a yes stands.
	if opened := list(Opened); len(opened) > 0 {
		put(Opened)
		entries(opened)
	}
	put(fmt.Sprint(len(set.Files)))
	for _, f := range set.Files {
		put(f.Path, f.Mode, string(f.Content))
	}
	return hex.EncodeToString(all.Sum(nil))
}
