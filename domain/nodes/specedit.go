package nodes

import (
	"path"
	"strings"
)

// SpecEdit is one replacement an agent asks for in a file of a specification: Old, which stands
// exactly once in it, becomes New. File is "spec.md" or "roadmap.md".
type SpecEdit struct {
	File string `json:"file"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

// DraftFile is a file of a specification whole, as it was on the default branch and as it is to be.
type DraftFile struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// SpecDraft is an edit of a specification laid ready: the files it changes, as they stood at Commit.
type SpecDraft struct {
	ID     string      `json:"id"`
	Commit string      `json:"commit"`
	Files  []DraftFile `json:"files"`
}

// Paths are the files the draft changes.
func (d SpecDraft) Paths() (out []string) {
	for _, f := range d.Files {
		out = append(out, f.Path)
	}
	return out
}

// SpecStanding is how a draft stands against the default branch now. Stale says why it could not be
// compared; then nothing else is known of the files.
type SpecStanding struct {
	// Moved are the files that are no longer as the draft was made on them, Already that every file
	// is as the draft would make it.
	Moved   []string
	Already bool
	Blocked string
	Stale   string
}

// SpecMovedError says that a draft cannot be sent: the default branch is another than it was made on.
type SpecMovedError struct {
	Files   []string
	Already bool
}

func (e *SpecMovedError) Error() string {
	if e.Already {
		return "This edit is on the default branch already."
	}
	names := make([]string, len(e.Files))
	for i, f := range e.Files {
		names[i] = path.Base(f)
	}
	return "The specification changed on the default branch since the agent drafted this (" + strings.Join(names, ", ") +
		"). Nothing was sent: ask the agent to draft it again."
}

func (e *SpecMovedError) Is(target error) bool { return target == ErrFileChanged }

// SpecSentError says that the same edit was sent already and is not done with.
type SpecSentError struct{ Spec string }

func (e *SpecSentError) Error() string {
	return "This edit of the specification " + e.Spec + " was sent already and is not done with. Nothing was sent."
}

func (e *SpecSentError) Is(target error) bool { return target == ErrRefused }
