package jig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Unstarted refuses a task Jig has started, holds in a live session or does not call active: what
// stands in its brief is then somebody's work.
func (a Tasks) Unstarted(root, id string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		return notFound(err)
	}
	state := jigformat.ParseFlat(b)
	ttl, err := busyTTL(root)
	if err != nil {
		return err
	}
	switch {
	case value(state, "status") != "active":
		return fmt.Errorf("%w: the status of %s is %q in Jig, and only an active task is one nobody has started", nodes.ErrRefused, id, value(state, "status"))
	case value(state, "paused") == "true":
		return fmt.Errorf("%w: %s is paused in Jig", nodes.ErrRefused, id)
	case value(state, "branch") != "" && value(state, "base_commit") != "":
		return fmt.Errorf("%w: %s was started in Jig on the branch %s", nodes.ErrRefused, id, value(state, "branch"))
	case a.holder(root, id, ttl) != nil:
		return fmt.Errorf("%w: a session of Jig works on %s", nodes.ErrRefused, id)
	}
	return nil
}

// EditBrief changes the title and the named sections of a task's brief and keeps every other line.
func (a Tasks) EditBrief(root, id string, edit nodes.BriefEdit, expected string) (before, after []byte, err error) {
	if err := a.Unstarted(root, id); err != nil {
		return nil, nil, err
	}
	dir, err := filed(root, id)
	if err != nil {
		return nil, nil, err
	}
	if before, err = os.ReadFile(filepath.Join(dir, briefFile)); err != nil {
		return nil, nil, notFound(err)
	}
	if digest(before) != expected {
		return nil, nil, fmt.Errorf("%w: the brief of %s is not the one that was read: read it again", nodes.ErrFileChanged, id)
	}
	after = before
	if edit.Title != nil {
		title := strings.TrimSpace(*edit.Title)
		if title == "" || strings.ContainsAny(title, "\n\r") {
			return nil, nil, fmt.Errorf("%w: a task needs a title of one line", nodes.ErrInvalidTask)
		}
		after = jigformat.SetTitle(after, title)
	}
	for _, s := range []struct {
		name string
		body *string
	}{{"Goal", edit.Goal}, {"Scope", edit.Scope}, {"Acceptance", edit.Acceptance}, {"Notes", edit.Notes}} {
		if s.body == nil {
			continue
		}
		// A heading of the same level or above would end the section and begin another.
		for _, line := range strings.Split(*s.body, "\n") {
			if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
				return nil, nil, fmt.Errorf("%w: a section holds no heading of its own level: %q", nodes.ErrInvalidTask, line)
			}
		}
		after = jigformat.SetSection(after, s.name, *s.body)
	}
	if edit == (nodes.BriefEdit{}) {
		return nil, nil, fmt.Errorf("%w: the edit changes nothing", nodes.ErrInvalidTask)
	}
	if !hasGoal(after) {
		return nil, nil, nodes.ErrNoGoal
	}
	was, err := levelOf(root, before)
	if err != nil {
		return nil, nil, err
	}
	now, err := levelOf(root, after)
	if err != nil {
		return nil, nil, err
	}
	if was != now {
		return nil, nil, fmt.Errorf("%w: the edit would move %s to another part of the queue: keep its Spec: line", nodes.ErrRefused, id)
	}
	if err := replace(filepath.Join(dir, briefFile), after); err != nil {
		return nil, nil, err
	}
	return before, after, nil
}

// ReplaceBrief puts content in place of the brief that has the expected digest.
func (a Tasks) ReplaceBrief(root, id string, content []byte, expected string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, briefFile)
	now, err := os.ReadFile(path)
	if err != nil {
		return notFound(err)
	}
	if digest(now) != expected {
		return fmt.Errorf("%w: %s", nodes.ErrFileChanged, path)
	}
	return replace(path, content)
}

// LinkSpec adds the line "Spec: <spec>" under the title of a task's brief and keeps every other byte.
func (a Tasks) LinkSpec(root, id, spec, expected string) error {
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	if !specValue(spec) {
		return fmt.Errorf("%w: %q is not what a Spec: line says", nodes.ErrInvalidTask, spec)
	}
	path := filepath.Join(dir, briefFile)
	before, err := os.ReadFile(path)
	if err != nil {
		return notFound(err)
	}
	if digest(before) != expected {
		return fmt.Errorf("%w: the brief of %s is not the one that was read: read it again", nodes.ErrFileChanged, id)
	}
	line := "Spec: " + spec
	for text := range strings.SplitSeq(string(before), "\n") {
		if strings.TrimRight(text, "\r") == line {
			return nil
		}
	}
	if linked, conflict := jigformat.SpecLink(before); linked != "" || conflict {
		return fmt.Errorf("%w: %s has another Spec: line", nodes.ErrRefused, id)
	}
	if err := a.Unstarted(root, id); err != nil {
		return err
	}
	after := jigformat.AddSpecLine(before, spec)
	was, err := levelOf(root, before)
	if err != nil {
		return err
	}
	now, err := levelOf(root, after)
	if err != nil {
		return err
	}
	if was != now {
		return fmt.Errorf("%w: the line would move %s to another part of the queue", nodes.ErrRefused, id)
	}
	if err := a.sharedIssue(root, id, after); err != nil {
		return err
	}
	return replace(path, after)
}
