package terminal

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/executors"
)

const (
	// atOnce is how many terminals a daemon holds, tickets not yet used counted.
	atOnce     = 4
	ticketLife = 30 * time.Second
)

var full = fmt.Sprintf("Reel holds %d terminals at once. Close one, then try again.", atOnce)

// What is what one terminal is opened for: a dialog about a new task of a project, or a conversation
// about a step of a run.
type What struct {
	Project string
	// Opening is the text a dialog's agent reads first, Previous the name of an earlier dialog of the
	// same form to go on from, "" for none.
	Opening, Previous string
	// Run and Node are the step talked about, "" for a dialog.
	Run, Node string
	// Name is the conversation's, made with its ticket.
	Name string
	// Conversation says that the terminal is the project's conversation, of which one is open at a time.
	Conversation bool
}

// ticket is what one terminal is opened for. Nothing is started for it until it is used.
type ticket struct {
	what  What
	until time.Time
}

// form is what the New task form holds when the person asks to talk.
type form struct {
	Title string `json:"title"`
	ID    string `json:"id"`
	Goal  string `json:"goal"`
	// Talk is the name of the dialog held before about this form, "" for none.
	Talk string `json:"talk"`
}

// opening is the text the agent is given to read first.
func (f form) opening() string {
	if strings.TrimSpace(f.Title+f.ID+f.Goal) == "" {
		return "The form of the new task is empty.\n"
	}
	return fmt.Sprintf("The form of the new task holds this now.\n\nTitle: %s\nId: %s\n\nWhat and why:\n\n%s\n", f.Title, f.ID, f.Goal)
}

// answer is what the page is told when it asks for a terminal: the ticket and the name of the
// conversation, or why there is none.
type answer struct {
	ID    string `json:"id"`
	Talk  string `json:"talk"`
	Error string `json:"error"`
}

// Talk answers the page with a ticket for a terminal about a step of a run.
func (t *Terminals) Talk(r *web.Request) *web.Response {
	var out answer
	form, err := r.Bind[struct {
		Node string `json:"node"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	what := What{Project: r.PathValue("project"), Run: r.PathValue("run"), Node: form.Node}
	switch {
	case t.Open == nil || t.Can == nil:
		out.Error = t.No
	default:
		if out.Error = t.Can(r, what.Project, what.Run, what.Node); out.Error == "" {
			t.issue(&out, what)
		}
	}
	return web.JSON(out)
}

func (t *Terminals) issue(out *answer, what What) {
	what.Name = executors.ConversationPrefix + rand.Text()
	id, err := t.Issue(what)
	if err != nil {
		out.Error = err.Error()
		return
	}
	out.ID, out.Talk = id, what.Name
}

// Conversation answers the page with a ticket for a terminal of the project's conversation, one that
// goes on from an earlier one where the page names it.
func (t *Terminals) Conversation(r *web.Request) *web.Response {
	var out answer
	holds, err := r.Bind[struct {
		Continue string `json:"continue"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	project := r.PathValue("project")
	switch {
	case t.Open == nil:
		out.Error = t.No
	case t.Known(r, project) != nil:
		out.Error = "Reel does not know this project."
	default:
		t.issue(&out, What{Project: project, Previous: holds.Continue, Conversation: true})
	}
	return web.JSON(out)
}

// Full says why no further terminal can be opened, "" when one can.
func (t *Terminals) Full() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.drop()
	if t.open+len(t.tickets) >= atOnce {
		return full
	}
	return ""
}

// drop takes away the tickets nobody used in time. The caller holds mu.
func (t *Terminals) drop() {
	for id, old := range t.tickets {
		if time.Now().After(old.until) {
			delete(t.tickets, id)
		}
	}
}

// Dialog answers the page with a ticket for a terminal, or with why there is none. The route is a
// change, so the door and the token of the page stand before it.
func (t *Terminals) Dialog(r *web.Request) *web.Response {
	var out answer
	holds, err := r.Bind[form]()
	if err != nil {
		return web.Fail(err)
	}
	project := r.PathValue("project")
	switch {
	case t.Open == nil:
		out.Error = t.No
	case t.Known(r, project) != nil:
		out.Error = "Reel does not know this project."
	default:
		t.issue(&out, What{Project: project, Opening: holds.opening(), Previous: holds.Talk})
	}
	return web.JSON(out)
}

// Issue makes a ticket for one terminal, or says why there is no place for it.
func (t *Terminals) Issue(what What) (string, error) {
	life := t.Life
	if life == 0 {
		life = ticketLife
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.drop()
	if what.Conversation {
		if why := t.taken(what.Project); why != "" {
			return "", errors.New(why)
		}
	}
	if t.open+len(t.tickets) >= atOnce {
		return "", errors.New(full)
	}
	if t.tickets == nil {
		t.tickets = map[string]ticket{}
	}
	id := rand.Text()
	t.tickets[id] = ticket{what, time.Now().Add(life)}
	return id, nil
}

// take uses a ticket up: whatever comes of it, it serves no other request.
func (t *Terminals) take(id string) (ticket, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, ok := t.tickets[id]
	delete(t.tickets, id)
	if !ok || time.Now().After(tk.until) || t.stopped || t.Stop.Err() != nil {
		return ticket{}, false
	}
	t.open++
	t.served.Add(1)
	return tk, true
}

func (t *Terminals) release() {
	t.mu.Lock()
	t.open--
	t.mu.Unlock()
	t.served.Done()
}
