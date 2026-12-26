package terminal

import (
	"io"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/executors"
)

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
