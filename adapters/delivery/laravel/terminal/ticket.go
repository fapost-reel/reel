package terminal

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/web"
)

const (
	// atOnce is how many terminals a daemon holds, tickets not yet used counted.
	atOnce     = 4
	ticketLife = 30 * time.Second
)

// ticket is what one terminal is opened for. Nothing is started for it until it is used.
type ticket struct {
	project, opening string
	until            time.Time
}

// form is what the New task form holds when the person asks to talk.
type form struct {
	Title string `json:"title"`
	ID    string `json:"id"`
	Goal  string `json:"goal"`
}

// opening is the text the agent is given to read first.
func (f form) opening() string {
	if strings.TrimSpace(f.Title+f.ID+f.Goal) == "" {
		return "The form of the new task is empty.\n"
	}
	return fmt.Sprintf("The form of the new task holds this now.\n\nTitle: %s\nId: %s\n\nWhat and why:\n\n%s\n", f.Title, f.ID, f.Goal)
}

// Dialog answers the page with a ticket for a terminal, or with why there is none. The route is a
// change, so the door and the token of the page stand before it.
func (t *Terminals) Dialog(r *web.Request) *web.Response {
	var out struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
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
		if out.ID, err = t.Issue(project, holds.opening()); err != nil {
			out.Error = err.Error()
		}
	}
	return web.JSON(out)
}

// Issue makes a ticket for one terminal, or says why there is no place for it.
func (t *Terminals) Issue(project, opening string) (string, error) {
	life := t.Life
	if life == 0 {
		life = ticketLife
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, old := range t.tickets {
		if time.Now().After(old.until) {
			delete(t.tickets, id)
		}
	}
	if t.open+len(t.tickets) >= atOnce {
		return "", fmt.Errorf("Reel holds %d terminals at once. Close one, then try again.", atOnce)
	}
	if t.tickets == nil {
		t.tickets = map[string]ticket{}
	}
	id := rand.Text()
	t.tickets[id] = ticket{project, opening, time.Now().Add(life)}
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
