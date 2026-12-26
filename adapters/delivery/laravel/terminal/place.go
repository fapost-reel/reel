package terminal

import (
	"io"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/executors"
)

// What a second conversation of a project is told.
const (
	openElsewhere = "A conversation of this project is open in another tab."
	stillClosing  = "The earlier conversation of this project is still closing. Try again in a moment."
)

// place is the one conversation of a project, from the ticket that was used to the end of its
// cleaning.
type place struct{ closing bool }

// taken says why the project has no place for a conversation, "" when it has. The caller holds mu.
func (t *Terminals) taken(project string) string {
	switch held := t.talks[project]; {
	case held == nil:
		return ""
	case held.closing:
		return stillClosing
	}
	return openElsewhere
}

// hold takes the project's place, or says why it cannot. free gives it up, and closing says that
// whoever has it is being cleaned up; neither touches the place of a later one.
func (t *Terminals) hold(project string) (free, closing func(), why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if why := t.taken(project); why != "" {
		return func() {}, func() {}, why
	}
	mine := &place{}
	if t.talks == nil {
		t.talks = map[string]*place{}
	}
	t.talks[project] = mine
	free = func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.talks[project] == mine {
			delete(t.talks, project)
		}
	}
	closing = func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		mine.closing = true
	}
	return free, closing, ""
}

// name makes a running terminal known under the name of its conversation, nil forgets it.
func (t *Terminals) name(name string, c executors.Conversation) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case name == "":
	case c == nil:
		delete(t.named, name)
	default:
		if t.named == nil {
			t.named = map[string]executors.Conversation{}
		}
		t.named[name] = c
	}
}

// Paste lays an image the person pasted or dropped where the agent of the named terminal reads it,
// and answers with the path the page types. It is the one thing beside typed bytes and a size that
// the page hands to a terminal; the door and the token of the page stand before it, and the route
// takes no body over executors.PasteLimit.
func (t *Terminals) Paste(r *web.Request) *web.Response {
	var out struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	t.mu.Lock()
	c := t.named[r.PathValue("name")]
	t.mu.Unlock()
	if c == nil {
		out.Error = "This conversation is over, so nothing can be pasted into it."
		return web.JSON(out)
	}
	image, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	if out.Path, err = c.Paste(image); err != nil {
		out.Path, out.Error = "", err.Error()
	}
	return web.JSON(out)
}
