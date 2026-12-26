// Package release shows what a project's next release holds. It changes nothing.
package release

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Reader is what the leader gives of a project's next release.
type Reader interface {
	ReadRelease(ctx context.Context, project string, known *lead.Release, prefix *string) (lead.Release, error)
}

type Handler struct {
	Store nodes.Store
	// Reader is nil where nothing is read, for the reason NoReader says.
	Reader   Reader
	NoReader string
	Now      func() time.Time
	Log      *slog.Logger

	// last is what was last read of each project's branch, for a live message and for a forge that
	// stops answering.
	mu   sync.Mutex
	last map[choice]kept
}

// choice is what a reading is of: a project and, where its tags have several prefixes, the one the
// person chose.
type choice struct {
	project string
	chosen  bool
	prefix  string
}

// kept is the last reading of the branch, zero when there was none, and why the latest asking brought
// nothing newer, "" when it did.
type kept struct {
	read lead.Release
	why  string
}

// within bounds a request over all, in place of the framework's 30 s.
const within = 2 * time.Minute

type tag struct {
	Name   string    `json:"name"`
	Number string    `json:"number"`
	At     time.Time `json:"at"`
}

type change struct {
	Commit  string    `json:"commit"`
	Title   string    `json:"title"`
	Request int       `json:"request"`
	Task    string    `json:"task"`
	At      time.Time `json:"at"`
}

type task struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Priority string   `json:"priority"`
	Place    int      `json:"place"`
	Queued   bool     `json:"queued"`
	Started  bool     `json:"started"`
	Hold     string   `json:"hold"`
	Run      string   `json:"run"`
	Mode     string   `json:"mode"`
	After    []string `json:"after"`
	// State is that of the release's wait for it, "" for a task it does not wait for.
	State string `json:"state"`
}

type plan struct {
	Task   string   `json:"task"`
	Chosen int      `json:"chosen"`
	Waits  []task   `json:"waits"`
	Others []string `json:"others"`
}

type answer struct {
	// Error says why nothing could be read, Why why the default branch was not.
	Error string `json:"error"`
	Why   string `json:"why"`
	// Stale says that the branch below is as it was read before.
	Stale  bool   `json:"stale"`
	Commit string `json:"commit"`
	// Released is the commit that brought the last release, "" when there is none, and Tag its tag
	// where it has one.
	Released string `json:"released"`
	Tag      *tag   `json:"tag"`
	// Untagged says that the last release is merged and not tagged: Tag is then that of the one before.
	Untagged bool `json:"untagged"`
	// Described says that the branch tells what the last release's notes cover.
	Described  bool     `json:"described"`
	Prefixes   []string `json:"prefixes"`
	Changes    []change `json:"changes"`
	Plan       *plan    `json:"plan"`
	Queue      []task   `json:"queue"`
	QueueError string   `json:"queueError"`
}

// Show is the page. What the release holds comes after it: reading it asks git and the forge.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		f, err = frame.Load(tx, r.PathValue("project"), h.Now())
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	return inertia.Render("Release", f.Props())
}

// Read answers with what the next release holds. With "live" the branch as it was last read is kept,
// with the tasks of its changes, and only the queue and the tasks' files are read anew. "prefix"
// chooses among tags of several prefixes.
func (h *Handler) Read(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		_, err := tx.Project(project)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	out := answer{Prefixes: []string{}, Changes: []change{}, Queue: []task{}}
	if h.Reader == nil {
		out.Error = cmp.Or(h.NoReader, "This Reel reads no releases.")
		return web.JSON(out)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	query := r.URL.Query()
	of := choice{project: project, chosen: query.Has("prefix"), prefix: query.Get("prefix")}
	read, stale, err := h.read(ctx, of, query.Get("live") != "")
	if err != nil {
		h.Log.Warn("the release cannot be read", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	since := read.Since
	out.Stale, out.Commit, out.Released, out.Described, out.Untagged = stale, since.Tip, since.Release, since.Through != "", since.Untagged
	if read.Why != "" {
		out.Why = plain(errors.New(read.Why))
	}
	if since.Tag.Name != "" {
		out.Tag = &tag{since.Tag.Name, since.Tag.Number, since.Tagged}
	}
	out.Prefixes = append(out.Prefixes, since.Prefixes...)
	for _, c := range read.Changes {
		out.Changes = append(out.Changes, change{c.Commit, c.Title, c.Request, c.Task, c.At})
	}
	if p := read.Plan; p != nil {
		out.Plan = &plan{Task: p.Task, Chosen: p.Chosen, Waits: []task{}, Others: append([]string{}, p.Others...)}
		for _, w := range p.Waits {
			out.Plan.Waits = append(out.Plan.Waits, shown(w.ReleaseTask, w.State))
		}
	}
	for _, t := range read.Queue {
		out.Queue = append(out.Queue, shown(t, ""))
	}
	if read.QueueErr != nil {
		out.QueueError = "The queue cannot be read. " + plain(read.QueueErr)
	}
	return web.JSON(out)
}

// read takes the branch from the leader, or from what was read before: for a live message, which
// asks the forge nothing whatever it said, and where the forge no longer answers. A branch that was
// read before is then stale.
func (h *Handler) read(ctx context.Context, of choice, live bool) (lead.Release, bool, error) {
	var prefix *string
	if of.chosen {
		prefix = &of.prefix
	}
	h.mu.Lock()
	last, ok := h.last[of]
	h.mu.Unlock()
	var got lead.Release
	var err error
	if !live || !ok {
		if got, err = h.Reader.ReadRelease(ctx, of.project, nil, prefix); err != nil {
			return got, false, err
		}
		if got.Why == "" {
			h.keep(of, kept{read: got}, got.Since.Prefixes)
			return got, false, nil
		}
		// The branch read before stays; with none there is only why.
		last.why = got.Why
		h.keep(of, last, last.read.Since.Prefixes)
		if last.read.Since.Tip == "" {
			return got, false, nil
		}
	}
	got, err = h.Reader.ReadRelease(ctx, of.project, &last.read, prefix)
	got.Why = last.why
	return got, last.why != "" && last.read.Since.Tip != "", err
}

// keep holds a reading for the next live message. A chosen prefix comes from the address: it is held
// only when some tag has it.
func (h *Handler) keep(of choice, last kept, prefixes []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if of.chosen && !slices.Contains(prefixes, of.prefix) && !slices.Contains(h.last[choice{project: of.project}].read.Since.Prefixes, of.prefix) {
		return
	}
	if h.last == nil {
		h.last = map[choice]kept{}
	}
	h.last[of] = last
}

func shown(t lead.ReleaseTask, state string) task {
	return task{ID: t.ID, Title: t.Title, Priority: t.Priority, Place: t.Place, Queued: t.Queued, Started: t.Started,
		Hold: string(t.Hold), Run: t.Run, Mode: string(t.Mode), After: append([]string{}, t.After...), State: state}
}

// plain is an error as a person reads it, with no known kind of key in it.
func plain(err error) string {
	words := strings.ReplaceAll(err.Error(), "ship: ", "")
	// Before the words are cut: half a key would not be known for one.
	return frame.Said(errors.New(string(artifacts.Redact([]byte(words)))))
}
