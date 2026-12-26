package jig

import "github.com/fapost-reel/reel/domain/jigformat"

// SetNotesThrough writes how far a release's notes go, as "jig task set" does.
func (a Tasks) SetNotesThrough(root, id, commit string) error {
	return a.rewrite(root, id, "notes_through", commit, func(string, *jigformat.Flat) error { return nil })
}
