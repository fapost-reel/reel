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
	// atOnce is how many agents of terminals a daemon holds, tickets not yet used for a new one
	// counted: those of open dialogs and steps and of live conversations about projects.
	atOnce     = 4
	ticketLife = 30 * time.Second
)

var (
	full     = fmt.Sprintf("Reel holds %d terminals at once. Close a terminal or end a conversation, then try again.", atOnce)
	liveFull = fmt.Sprintf("Reel holds %d conversations about projects at once. End one, then try again.", liveLimit)
)

// What is what one terminal is opened for: a dialog about a new task of a project, a conversation
// about a step of a run, or the agent that reads a folder being connected.
type What struct {
	Project string
	// Opening is the text a dialog's agent reads first, Previous the name of an earlier dialog of the
	// same form to go on from, "" for none.
	Opening, Previous string
	// Run and Node are the step talked about, "" for a dialog.
	Run, Node string
	// Folder is the real path of a folder being connected that an agent reads.
	Folder string
	// Name is the conversation's, made with its ticket.
	Name string
	// Conversation says that the terminal is the project's conversation, which lives in the daemon.
	Conversation bool
	// Attach says that the page returns to the live conversation of that name: nothing is started.
	Attach bool
	// Short asks for the view that hides what the agent writes between its answers.
	Short bool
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
	// Short asks for the short view. It is no part of the form.
	Short bool `json:"short"`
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
	// Short is the view the conversation really has.
	Short bool `json:"short"`
}

// Talk answers the page with a ticket for a terminal about a step of a run.
func (t *Terminals) Talk(r *web.Request) *web.Response {
	var out answer
	form, err := r.Bind[struct {
		Node  string `json:"node"`
		Short bool   `json:"short"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	what := What{Project: r.PathValue("project"), Run: r.PathValue("run"), Node: form.Node, Short: form.Short}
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
	out.ID, out.Talk, out.Short = id, what.Name, what.Short
}

// Reading answers the page with a ticket for the agent that reads a folder being connected. The path
// is looked up here: the socket carries the ticket alone.
func (t *Terminals) Reading(r *web.Request) *web.Response {
	var out answer
	holds, err := r.Bind[struct {
		Path  string `json:"path"`
		Short bool   `json:"short"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case t.Open == nil || t.Readable == nil:
		out.Error = t.No
	default:
		folder, err := t.Readable(r, holds.Path)
		if err != nil {
			out.Error = err.Error()
			break
		}
		t.issue(&out, What{Folder: folder, Short: holds.Short})
	}
	return web.JSON(out)
}

// Conversation answers the page with a ticket for a terminal of a conversation about the project: a
// new one, one that goes on from an earlier one, or the way back to a live one.
func (t *Terminals) Conversation(r *web.Request) *web.Response {
	var out answer
	holds, err := r.Bind[struct {
		Continue string `json:"continue"`
		Attach   string `json:"attach"`
		Short    bool   `json:"short"`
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
	case holds.Attach != "":
		id, err := t.Issue(What{Project: project, Name: holds.Attach, Attach: true, Conversation: true})
		if err != nil {
			out.Error = err.Error()
		} else {
			out.ID, out.Talk = id, holds.Attach
			// The view it was started with, whatever the page has chosen since.
			if l := t.find(holds.Attach); l != nil {
				out.Short = l.short
			}
		}
	default:
		t.issue(&out, What{Project: project, Previous: holds.Continue, Conversation: true, Short: holds.Short})
	}
	return web.JSON(out)
}

// End ends a live conversation about the project. The route is a change, so the door and the token of
// the page stand before it.
func (t *Terminals) End(r *web.Request) *web.Response {
	var out struct {
		Error string `json:"error"`
	}
	if !t.endOf(r.PathValue("project"), r.PathValue("name")) {
		out.Error = over
	}
	return web.JSON(out)
}

// Full says why no further terminal can be opened, "" when one can.
func (t *Terminals) Full() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.drop()
	if t.agents() >= atOnce {
		return full
	}
	return ""
}

// agents are those held and those the unused tickets will start. The caller holds mu.
func (t *Terminals) agents() int {
	n := t.open + len(t.lives)
	for _, tk := range t.tickets {
		if !tk.what.Attach {
			n++
		}
	}
	return n
}

// conversations are the live ones and those the unused tickets will start. The caller holds mu.
func (t *Terminals) conversations() int {
	n := len(t.lives)
	for _, tk := range t.tickets {
		if tk.what.Conversation && !tk.what.Attach {
			n++
		}
	}
	return n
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
		t.issue(&out, What{Project: project, Opening: holds.opening(), Previous: holds.Talk, Short: holds.Short})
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
	switch {
	case what.Attach:
		// The way back to a live one starts nothing and takes no place.
		l := t.lives[what.Name]
		switch {
		case l == nil || l.project != what.Project:
			return "", errors.New(over)
		case l.isClosing():
			return "", errors.New(stillClosing)
		}
	case what.Conversation && t.conversations() >= liveLimit:
		return "", errors.New(liveFull)
	case t.agents() >= atOnce:
		return "", errors.New(full)
	}
	if t.tickets == nil {
		t.tickets = map[string]ticket{}
	}
	id := rand.Text()
	t.tickets[id] = ticket{what, time.Now().Add(life)}
	return id, nil
}

// take uses a ticket up: whatever comes of it, it serves no other request. A new conversation about a
// project has its place from here on, and one that returns to a live one gets it, nil when it ended.
func (t *Terminals) take(id string) (ticket, *live, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, ok := t.tickets[id]
	delete(t.tickets, id)
	if !ok || time.Now().After(tk.until) || t.stopped || t.Stop.Err() != nil {
		return ticket{}, nil, false
	}
	t.served.Add(1)
	var l *live
	switch {
	case tk.what.Attach:
		l = t.lives[tk.what.Name]
	case tk.what.Conversation:
		lasts := t.Limit
		if lasts == 0 {
			lasts = executors.ConversationLimit
		}
		l = &live{t: t, name: tk.what.Name, project: tk.what.Project, short: tk.what.Short, ends: time.Now().Add(lasts),
			ending: make(chan struct{}), started: make(chan struct{})}
		if t.lives == nil {
			t.lives = map[string]*live{}
		}
		t.lives[l.name] = l
		// For its run.
		t.served.Add(1)
	default:
		t.open++
	}
	return tk, l, true
}

func (t *Terminals) release(what What) {
	if !what.Conversation {
		t.mu.Lock()
		t.open--
		t.mu.Unlock()
	}
	t.served.Done()
}
