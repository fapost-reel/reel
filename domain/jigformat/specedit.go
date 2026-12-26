package jigformat

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// SpecEditRefused says why an edit of a specification's two files is not one Reel sends: Jig's format
// and what the roadmap says is done stay. It is given the spec.md as it is to be and the roadmap as it
// was and as it is to be. Items get a task id and a check mark from a set of roadmap edits alone.
func SpecEditRefused(spec, before, after []byte) error {
	switch {
	case SpecTitle(spec) == "":
		return errors.New("spec.md would have no title: its first \"# \" heading names the specification")
	case !slices.Equal(progress(before), progress(after)):
		return errors.New("the edit would change an item that names a task or is checked, or add a task id or a check mark: items get those on the specs page")
	case !slices.Equal(declared(before), declared(after)):
		return errors.New("the Epic: and Issue: lines of the roadmap stay as they are")
	}
	was, is := ParseRoadmap(before).Plan().Problems, ParseRoadmap(after).Plan().Problems
	if len(is) > len(was) {
		p := is[len(is)-1]
		return fmt.Errorf("the waves would have an entry that names no item or more than one: wave %d, %q", p.Wave, p.Entry)
	}
	return nil
}

// progress are the items of a roadmap that name a task or are checked, each with all that says so.
func progress(roadmap []byte) (out []string) {
	for _, s := range ParseRoadmap(roadmap).Count(nil) {
		for _, i := range s.Items {
			if i.Task != "" || i.Checked {
				out = append(out, fmt.Sprintf("%d %q %q %t", s.Phase, i.Text, i.Task, i.Checked))
			}
		}
	}
	slices.Sort(out)
	return out
}

// declared are the lines by which a roadmap says where its work is built and which issue it shares.
func declared(roadmap []byte) (out []string) {
	for line := range strings.SplitSeq(string(roadmap), "\n") {
		if epicLine.MatchString(line) || strings.HasPrefix(line, "Issue:") {
			out = append(out, strings.TrimRight(line, asciiBlanks))
		}
	}
	return out
}
