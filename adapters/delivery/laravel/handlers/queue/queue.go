// Package queue shows a project's queue and takes a person's changes of it. The rules of the queue
// are the core's; the handler says them in words.
package queue

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	Now    func() time.Time
	Log    *slog.Logger
}

type wait struct {
	Ref    string `json:"ref"`
	On     string `json:"on"`
	State  string `json:"state"`
	Stop   string `json:"stop"`
	Reason string `json:"reason"`
}

type item struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Goal       string `json:"goal"`
	Class      string `json:"class"`
	Level      string `json:"level"`
	Priority   string `json:"priority"`
	Hold       string `json:"hold"`
	Why        string `json:"why"`
	Started    bool   `json:"started"`
	Finished   bool   `json:"finished"`
	PauseAsked bool   `json:"pauseAsked"`
	Run        string `json:"run"`
	Mode       string `json:"mode"`
	Waits      []wait `json:"waits"`
}

type blocked struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// View is a project's queue as a page shows it.
type View struct {
	// Error says why the queue cannot be shown, "" when it can.
	Error     string    `json:"error"`
	Revision  int64     `json:"revision"`
	Items     []item    `json:"items"`
	Next      string    `json:"next"`
	Reason    string    `json:"reason"`
	Blocked   []blocked `json:"blocked"`
	Alone     []string  `json:"alone"`
	NotQueued int       `json:"notQueued"`
}

// Show is the page of a project's queue.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	// The frame first: a change after it is in the queue read next, or is told to the page.
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		f, err = frame.Load(tx, r.PathValue("project"), h.Now())
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	props["queue"] = Read(r, h.Engine, h.Log, f.Project)
	return inertia.Render("Queue", props)
}

// Read is the queue of a project for a page. A queue that cannot be read says why in its place.
func Read(ctx context.Context, engine *nodes.Engine, log *slog.Logger, project frame.Project) View {
	out := View{Items: []item{}, Blocked: []blocked{}, Alone: []string{}}
	// To Jig a project without the file has an empty queue, and so would one whose folder is gone.
	if why := missing(project.Path); why != "" {
		out.Error = why
		return out
	}
	q, err := engine.Queue(ctx, project.ID)
	if err != nil {
		log.Warn("the queue cannot be read", "project", project.ID, "error", err)
		out.Error = unreadable(project.Path, err)
		return out
	}
	advice := q.Next()
	out.Revision, out.Reason, out.NotQueued = q.Revision, advice.Reason, q.NotQueued
	out.Alone = append(out.Alone, q.Alone...)
	if advice.Next != nil {
		out.Next = advice.Next.ID
	}
	for _, b := range advice.Blocked {
		out.Blocked = append(out.Blocked, blocked{b.ID, string(b.Kind)})
	}
	for _, i := range q.Items {
		row := item{
			ID: i.ID, Title: i.Title, Goal: i.Goal, Class: string(i.Class), Level: i.Level, Priority: i.Priority,
			Hold: string(i.Hold), Why: i.Why, Started: i.Started, Finished: i.Finished, PauseAsked: i.PauseAsked,
			Run: i.Run, Mode: string(i.Mode), Waits: []wait{},
		}
		for _, w := range i.Waits {
			row.Waits = append(row.Waits, wait{Ref: w.Ref, On: w.On, State: w.State, Stop: string(w.Stop), Reason: w.Reason})
		}
		out.Items = append(out.Items, row)
	}
	return out
}

// missing is why nothing can be read in a project's folder, "" when it is there.
func missing(root string) string {
	info, err := os.Stat(root)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "The folder " + root + " is not there. If it was moved, put it back; if it is on another disk, connect the disk. Then reload the page."
	case err != nil:
		return "The folder of the project cannot be read. " + frame.Said(err) + " Make it readable, then reload the page."
	case !info.IsDir():
		return root + " is not a folder any more. Put the project's folder back, then reload the page."
	}
	return ""
}

// unreadable is why the whole queue cannot be shown, and what to do.
func unreadable(root string, err error) string {
	switch failed := (*fs.PathError)(nil); {
	case errors.Is(err, nodes.ErrUnreadable):
		return "The queue cannot be read: it is in a newer format than this Reel knows. Update Reel, then reload the page."
	case errors.As(err, &failed):
		return "The queue cannot be read: " + file(root, failed) + ". Make it readable, then reload the page."
	}
	return "The queue cannot be read. " + frame.Said(err) + " Mend that, then reload the page."
}

// file names what could not be read from the project's root, with what the system answered.
func file(root string, err *fs.PathError) string {
	path := err.Path
	if rel, fails := filepath.Rel(root, path); fails == nil {
		path = rel
	}
	return path + ": " + err.Err.Error()
}

type change struct {
	Op       string `json:"op"`
	Task     string `json:"task"`
	Place    string `json:"place"`
	Anchor   string `json:"anchor"`
	Priority *int   `json:"priority"`
	On       string `json:"on"`
	Reason   string `json:"reason"`
	// Revision is the one the page read; a change without it is refused.
	Revision *int64 `json:"revision"`
}

// ops are the changes the page makes; taking a task out is not one of them.
var ops = []string{"move", "depend", "undepend", "request", "cancel"}

const noRevision = "Nothing was changed: the page did not say which queue it read. Reload the page."

// Change makes one change of the queue.
func (h *Handler) Change(r *web.Request) *web.Response {
	form, err := r.Bind[change]()
	if err != nil {
		return web.Fail(err)
	}
	switch {
	case !slices.Contains(ops, form.Op):
		return refused("Nothing was changed: the page has no such change.")
	case form.Revision == nil:
		return refused(noRevision)
	case form.Op == "depend" && strings.TrimSpace(form.Reason) == "":
		return refused("Say why it waits. The next person reads it here.")
	}
	return h.act(r, func(project string) error {
		return h.Engine.ChangeQueue(r, project, nodes.QueueChange{
			Op: form.Op, Ref: form.Task, Place: form.Place, Anchor: form.Anchor, Priority: form.Priority,
			On: form.On, Reason: form.Reason, Revision: form.Revision,
		})
	})
}

// Prune takes the finished tasks out of the queue.
func (h *Handler) Prune(r *web.Request) *web.Response {
	form, err := r.Bind[change]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Revision == nil {
		return refused(noRevision)
	}
	return h.act(r, func(project string) error {
		_, err := h.Engine.PruneQueue(r, project, false, form.Revision)
		return err
	})
}

func refused(words string) *web.Response { return web.Invalid("action", words) }

// act makes a change in a project that is there, and sends the page back with why it was refused.
func (h *Handler) act(r *web.Request, do func(project string) error) *web.Response {
	var project nodes.Project
	// First, so that what the queue has not is not taken for a project that is not there.
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		project, err = tx.Project(r.PathValue("project"))
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	err := do(project.ID)
	switch {
	case err == nil:
		return web.Back()
	case errors.Is(err, nodes.ErrFileChanged):
		return refused("Nothing was changed: the queue was changed elsewhere in the meantime. This is how it stands now. Do it again if you still want to.")
	case errors.Is(err, nodes.ErrUnreadable):
		return refused(unreadable(project.Path, err))
	}
	for kind, words := range said {
		if errors.Is(err, kind) {
			return refused(words)
		}
	}
	switch failed := (*fs.PathError)(nil); {
	// Before the file's own error, which a task that is gone carries too.
	case errors.Is(err, nodes.ErrNotFound):
		return refused("Nothing was changed: that task is not there any more. This is how the queue stands now.")
	case errors.As(err, &failed):
		return refused("Nothing was changed: " + file(project.Path, failed) + ". Make it readable, then try again.")
	case errors.Is(err, nodes.ErrRefused):
		return refused(frame.Said(errors.New(strings.ReplaceAll(err.Error(), "jigformat: ", ""))))
	}
	return frame.Fail(err)
}

// said are the refusals of the queue's file, which its own words do not say to a person.
var said = map[error]string{
	jigformat.ErrCycle:      "They would wait for each other. Choose another task.",
	jigformat.ErrItself:     "A task cannot wait for itself or be moved beside itself.",
	jigformat.ErrOtherLevel: "The two stand in different parts of the queue: a task of an epic moves among its own.",
	jigformat.ErrNotQueued:  "Nothing was changed: that is not in the queue any more. This is how it stands now.",
	jigformat.ErrNotThere:   "Nothing was changed: it was taken back already. This is how the queue stands now.",
	jigformat.ErrAsked:      "A pause is asked for already.",
}
