package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/journal"
)

// Draft is a brief as the agent of a dialog wrote it: what fills the form of a new task. The
// person reads it, changes it and creates the task.
type Draft struct {
	Title string `json:"title"`
	ID    string `json:"id"`
	Goal  string `json:"goal"`
}

const (
	draftLimit = 64 << 10
	titleLimit = 200
)

// ParseDraft reads what the agent wrote, which is untrusted. An error says what to mend in words of
// its own and quotes nothing of the content: it is shown while the agent still works.
func ParseDraft(content []byte) (Draft, error) {
	var d Draft
	if len(content) > draftLimit {
		return Draft{}, fmt.Errorf("the brief is over %d KiB", draftLimit>>10)
	}
	// By their exact names and as strings: the page reads the same bytes, and Go would take a name in
	// capitals or a null that the page does not.
	var said map[string]*string
	decoder := json.NewDecoder(bytes.NewReader(content))
	err := decoder.Decode(&said)
	for name, value := range said {
		switch {
		case value == nil:
			err = errors.New("null")
		case name == "title":
			d.Title = *value
		case name == "id":
			d.ID = *value
		case name == "goal":
			d.Goal = *value
		default:
			err = errors.New("unknown")
		}
	}
	if err != nil {
		return Draft{}, errors.New(`the brief is not one JSON object with "title", "goal" and perhaps "id" alone, each a string`)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Draft{}, errors.New("the brief holds more than one JSON object")
	}
	goal := strings.TrimSpace(d.Goal)
	switch {
	case strings.TrimSpace(d.Title) == "":
		return Draft{}, errors.New("the brief has no title")
	case utf8.RuneCountInString(d.Title) > titleLimit:
		return Draft{}, fmt.Errorf("the title is over %d characters", titleLimit)
	case strings.ContainsFunc(d.Title+d.ID, unicode.IsControl):
		return Draft{}, errors.New("the title and the id are one line each, with no control characters")
	case goal == "":
		return Draft{}, errors.New("the brief has no goal")
	// Jig reads a goal that begins with a heading of its own as none (the "## Goal" of task.md is
	// left empty), and takes a comment out before it looks.
	case strings.HasPrefix(goal, "#") || strings.HasPrefix(goal, "<!--"):
		return Draft{}, errors.New("the goal must not begin with a heading or a comment: begin it with what and why in plain words")
	case strings.ContainsFunc(d.Goal, func(r rune) bool { return r != '\n' && r != '\t' && unicode.IsControl(r) }):
		return Draft{}, errors.New("the goal holds control characters other than line breaks and tabs")
	}
	return d, nil
}

// DialogStarted writes into the project's journal that a person talks with an agent about a new
// task. Nothing of what is said is written.
func (e *Engine) DialogStarted(ctx context.Context, project string) error {
	return e.dialogEvent(ctx, journal.Person, project, "dialog.started", "")
}

// DialogEnded writes how the conversation ended.
func (e *Engine) DialogEnded(ctx context.Context, project, how string) error {
	return e.dialogEvent(ctx, journal.Reel, project, "dialog.ended", how)
}

func (e *Engine) dialogEvent(ctx context.Context, by journal.Actor, project, kind, reason string) error {
	return e.write(ctx, by, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, kind, reason)
	})
}
