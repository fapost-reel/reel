// Package specs shows a project's specifications with their roadmaps and takes a person's edits of a
// roadmap. The rules are the core's; the handler says them in words.
package specs

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/proposals"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// Reader is what the leader gives of a project's specifications: it reads them and sends a person's
// edits of a roadmap.
type Reader interface {
	ReadSpecs(ctx context.Context, project string) (lead.Specs, error)
	SendRoadmap(ctx context.Context, project string, s lead.RoadmapSet) (nodes.FileChange, error)
}

type Handler struct {
	Store  nodes.Store
	Engine *nodes.Engine
	// Reader is nil where nothing is read or sent, for the reason NoReader says.
	Reader   Reader
	NoReader string
	Now      func() time.Time
	Log      *slog.Logger

	// last is the latest reading of each project, so that a live message asks neither git nor the
	// forge.
	mu   sync.Mutex
	last map[string]kept
}

// kept is a reading; fetched says that its files are of a commit the forge gave.
type kept struct {
	read    lead.Specs
	fetched bool
}

// within bounds a request over all, in place of the framework's 30 s.
const within = 2 * time.Minute

// held is the earlier set that keeps an item from being edited, with what it does to the item.
type held struct {
	Action   string `json:"action"`
	Task     string `json:"task"`
	URL      string `json:"url"`
	Number   int    `json:"number"`
	Branch   string `json:"branch"`
	UnderWay bool   `json:"underWay"`
}

type item struct {
	Handle string `json:"handle"`
	// Text is the item as a sending gives it back, "" where it is no text and so cannot be.
	Text    string   `json:"text"`
	Title   string   `json:"title"`
	Goal    string   `json:"goal"`
	Task    string   `json:"task"`
	After   []string `json:"after"`
	Wave    int      `json:"wave"`
	Checked bool     `json:"checked"`
	Done    bool     `json:"done"`
	Fog     bool     `json:"fog"`
	Next    string   `json:"next"`
	There   bool     `json:"there"`
	// Unreadable says why the state of a task that is there cannot be read.
	Unreadable string `json:"unreadable"`
	Status     string `json:"status"`
	Started    bool   `json:"started"`
	Paused     bool   `json:"paused"`
	Autopilot  string `json:"autopilot"`
	Answered   bool   `json:"answered"`
	Run        string `json:"run"`
	// Queued says that the item's task is in the queue, so that the queue can hold another back for it.
	Queued bool  `json:"queued"`
	Held   *held `json:"held"`
}

type phase struct {
	Phase int    `json:"phase"`
	Title string `json:"title"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Filed int    `json:"filed"`
	Fog   int    `json:"fog"`
	Items []item `json:"items"`
}

type wave struct {
	Number int    `json:"number"`
	State  string `json:"state"`
}

type problem struct {
	Wave  int    `json:"wave"`
	Why   string `json:"why"`
	Entry string `json:"entry"`
}

type spec struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// Broken says why the specification cannot be shown, "" when it can.
	Broken   string    `json:"broken"`
	Text     string    `json:"text"`
	HasText  bool      `json:"hasText"`
	Epic     bool      `json:"epic"`
	HasWaves bool      `json:"hasWaves"`
	Waves    []wave    `json:"waves"`
	Problems []problem `json:"problems"`
	Phases   []phase   `json:"phases"`
	// Blocked says why the roadmap is not Reel's to edit now.
	Blocked string `json:"blocked"`
	// Unnamed are the tasks filed for this roadmap that no item of it names.
	Unnamed []string `json:"unnamed"`
}

type answer struct {
	// Error says why nothing could be read.
	Error string `json:"error"`
	Stale bool   `json:"stale"`
	Why   string `json:"why"`
	// NoForge says that origin is of no forge Reel knows, which leaves the branch stale.
	NoForge bool   `json:"noForge"`
	Commit  string `json:"commit"`
	// Level is how far a set of roadmap edits would go, and Unsendable why none can be sent now.
	Level      reach.Level `json:"level"`
	Unsendable string      `json:"unsendable"`
	// Holding are the earlier sets that are under way or still hold an item.
	Holding []string `json:"holding"`
	Specs   []spec   `json:"specs"`
}

// edit is an edit of a set, as the page shows it.
type edit struct {
	Spec   string `json:"spec"`
	Handle string `json:"handle"`
	Action string `json:"action"`
	Task   string `json:"task"`
}

// set is the last set of roadmap edits, as the page shows it.
type set struct {
	ID       string            `json:"id"`
	State    nodes.ChangeState `json:"state"`
	UnderWay bool              `json:"underWay"`
	Reason   string            `json:"reason"`
	URL      string            `json:"url"`
	Number   int               `json:"number"`
	Branch   string            `json:"branch"`
	// Command merges a branch that stayed in the project's own repository, "" for any other.
	Command   string    `json:"command"`
	At        time.Time `json:"at"`
	ChangedAt time.Time `json:"changedAt"`
	Edits     []edit    `json:"edits"`
}

func last(all []nodes.FileChange) *set {
	if len(all) == 0 {
		return nil
	}
	c := all[len(all)-1]
	out := &set{ID: c.ID, State: c.State, UnderWay: c.State.UnderWay(), Reason: c.Reason, URL: c.PullURL, Number: c.PullNumber,
		Branch: c.Branch, At: c.At, ChangedAt: c.UpdatedAt, Edits: []edit{}}
	if c.State == nodes.ChangeKept {
		// The name is one git took, and holds no blank.
		out.Command = "git merge " + c.Branch
	}
	for _, e := range c.Edits {
		out.Edits = append(out.Edits, edit{e.Spec, e.Handle, e.Action, e.Task})
	}
	return out
}

// Show is the page. The specifications come after it: reading them asks git and the forge.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var sets, specSets []nodes.FileChange
	var asked []proposals.Proposal
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), h.Now()); err != nil {
			return err
		}
		if asked, err = proposals.Of(tx, f.Project.ID, acts.OnSpecs); err != nil {
			return err
		}
		if sets, err = tx.FileChanges(f.Project.ID, nodes.RoadmapEdits); err != nil {
			return err
		}
		specSets, err = tx.FileChanges(f.Project.ID, nodes.SpecEdits)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := f.Props()
	props["set"], props["proposals"] = last(sets), asked
	// Where the last edit of each specification's text went: they come oldest first.
	texts := map[string]*set{}
	for _, c := range specSets {
		texts[c.SpecID()] = last([]nodes.FileChange{c})
	}
	props["specSets"] = texts
	return inertia.Render("Specs", props)
}

// Documents answers with the specifications of the main branch. With "live" the latest reading of
// the branch is kept and only what the tasks' files and Reel's records say is read anew.
func (h *Handler) Documents(r *web.Request) *web.Response {
	project := r.PathValue("project")
	at, err := h.project(r, project)
	if err != nil {
		return frame.Fail(err)
	}
	out := answer{Specs: []spec{}, Holding: []string{}}
	if h.Reader == nil {
		out.Error = cmp.Or(h.NoReader, "This Reel reads no specifications.")
		return web.JSON(out)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	read, specs, err := h.read(ctx, project, r.URL.Query().Get("live") != "")
	if err != nil {
		h.Log.Warn("the specifications cannot be read", "project", project, "error", err)
		out.Error = plain(err)
		return web.JSON(out)
	}
	out.Stale, out.Commit, out.Level = read.Stale, read.Commit, read.Level
	out.NoForge = read.NoForge
	if read.Why != "" {
		out.Why = plain(errors.New(read.Why))
	}
	if read.Unsendable != "" {
		out.Unsendable = plain(errors.New(read.Unsendable))
	}
	for _, s := range read.Waiting {
		out.Holding = append(out.Holding, s.ID)
	}
	// A queue that cannot be read holds nothing back: the form says so rather than promise it.
	queued := map[string]bool{}
	if queue, err := h.Engine.Tasks.Queue(at.Path); err != nil {
		h.Log.Warn("the queue cannot be read", "project", project, "error", err)
	} else {
		for _, q := range queue.Items {
			queued[q.ID] = true
		}
	}
	for _, s := range specs {
		one := shown(s)
		if why := read.Blocked[s.ID]; why != "" {
			one.Blocked = plain(errors.New(why))
		}
		for _, id := range read.Unnamed[s.ID] {
			one.Unnamed = append(one.Unnamed, text(id))
		}
		for _, p := range one.Phases {
			for i := range p.Items {
				by := holding(read.Waiting, s.ID, p.Items[i].Handle, p.Items[i].Task, p.Items[i].Checked)
				task := p.Items[i].Task
				if by != nil {
					// The task an earlier set filed for it is not named on the main branch yet.
					task = cmp.Or(task, by.Task)
				}
				p.Items[i].Held, p.Items[i].Queued = by, queued[task]
			}
		}
		out.Specs = append(out.Specs, one)
	}
	return web.JSON(out)
}

func (h *Handler) project(ctx context.Context, id string) (p nodes.Project, err error) {
	err = h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(id)
		return err
	})
	return p, err
}

// holding is the newest of the sets that keep an item: they do not come in the order they were made in.
func holding(sets []nodes.FileChange, spec, handle, named string, checked bool) (out *held) {
	var by time.Time
	for _, s := range sets {
		if !s.HoldsAsItStands(spec, handle, named, checked) || out != nil && !s.At.After(by) {
			continue
		}
		i := slices.IndexFunc(s.Edits, func(e nodes.RoadmapEdit) bool { return e.Spec == spec && e.Handle == handle })
		by = s.At
		out = &held{Action: s.Edits[i].Action, Task: s.Edits[i].Task, URL: s.PullURL, Number: s.PullNumber, Branch: s.Branch, UnderWay: s.State.UnderWay()}
	}
	return out
}

func (h *Handler) read(ctx context.Context, project string, live bool) (lead.Specs, []nodes.Spec, error) {
	h.mu.Lock()
	last, ok := h.last[project]
	h.mu.Unlock()
	read := last.read
	if !live || !ok {
		got, err := h.Reader.ReadSpecs(ctx, project)
		if err != nil {
			return got, nil, err
		}
		read = h.keep(project, got)
	}
	specs, err := h.Engine.Specs(ctx, project, read.Files)
	return read, specs, err
}

// keep keeps a reading for the live messages and returns what the page is given: a silent forge
// leaves what it gave last, which is newer than what the checkout knows. An origin of no forge is not
// silent: the checkout's branch is shown.
func (h *Handler) keep(project string, got lead.Specs) lead.Specs {
	h.mu.Lock()
	defer h.mu.Unlock()
	fetched := !got.Stale
	if last := h.last[project]; got.Stale && !got.NoForge && last.fetched {
		got.Commit, got.Files, fetched = last.read.Commit, last.read.Files, true
	}
	if h.last == nil {
		h.last = map[string]kept{}
	}
	h.last[project] = kept{got, fetched}
	return got
}

// text is what the answer can hold: bytes that are no text are replaced.
func text(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

func shown(s nodes.Spec) spec {
	out := spec{ID: s.ID, Title: cmp.Or(text(s.Title), s.ID), Summary: text(s.Summary), Broken: s.Broken,
		Text: text(string(s.Spec)), HasText: s.Spec != nil, Epic: s.Epic, HasWaves: s.HasWaves,
		Waves: []wave{}, Problems: []problem{}, Phases: []phase{}, Unnamed: []string{}}
	switch {
	case out.Broken != "":
		out.Broken = text(out.Broken)
	case s.Spec == nil && s.Roadmap == nil:
		out.Broken = "No spec.md and no roadmap.md."
	case s.Spec == nil:
		out.Broken = "No spec.md."
	case s.Roadmap == nil:
		out.Broken = "No roadmap.md."
	}
	for _, w := range s.Waves {
		out.Waves = append(out.Waves, wave{w.Number, w.State})
	}
	for _, p := range s.Problems {
		out.Problems = append(out.Problems, problem{p.Wave, p.Why, text(p.Entry)})
	}
	for _, p := range s.Phases {
		shownPhase := phase{Phase: p.Phase, Title: text(strings.TrimSpace(p.Title)), Done: p.Done, Total: p.Total, Filed: p.Filed, Fog: p.Fog, Items: []item{}}
		for _, i := range p.Items {
			after := []string{}
			for _, name := range i.After {
				after = append(after, text(name))
			}
			whole := ""
			// Bytes that are no text would be changed on the way to the page, and refused as another text.
			if utf8.ValidString(i.Text) {
				whole = i.Text
			}
			shownPhase.Items = append(shownPhase.Items, item{Handle: i.Handle, Text: whole, Title: text(i.Title), Goal: text(i.Goal), Task: i.Task, After: after,
				Wave: i.Wave, Checked: i.Checked, Done: i.Done, Fog: i.Fog, Next: i.Next, There: i.Standing.There, Unreadable: text(i.Standing.Unreadable), Status: i.Standing.Status,
				Started: i.Standing.Started, Paused: i.Standing.Paused, Autopilot: i.Standing.Autopilot, Answered: i.Standing.Answered, Run: string(i.Run)})
		}
		out.Phases = append(out.Phases, shownPhase)
	}
	return out
}

type mark struct {
	Handle  string `json:"handle"`
	Text    string `json:"text"`
	Phase   int    `json:"phase"`
	Checked bool   `json:"checked"`
	Task    string `json:"task"`
	Action  string `json:"action"`
	// Title, ID and Goal are of a task to be filed.
	Title    string `json:"title"`
	ID       string `json:"id"`
	Goal     string `json:"goal"`
	Priority int    `json:"priority"`
	After    []struct {
		Task string `json:"task"`
	} `json:"after"`
	Linked string `json:"linked"`
}

type sending struct {
	Spec  string `json:"spec"`
	Items []mark `json:"items"`
}

// Send sends a person's edits of one roadmap. Items that are another text by now come back under
// "changed" and those an earlier set holds under "held", one handle a line; "filed" says that the
// tasks were made and the roadmap was not sent, and "saved" that only part of the filing was done;
// anything else comes back under "roadmap".
func (h *Handler) Send(r *web.Request) *web.Response {
	project := r.PathValue("project")
	if _, err := h.project(r, project); err != nil {
		return frame.Fail(err)
	}
	form, err := r.Bind[sending]()
	if err != nil {
		return web.Fail(err)
	}
	refuse := func(words string) *web.Response { return web.Invalid("roadmap", words) }
	switch {
	case h.Reader == nil:
		return refuse(cmp.Or(h.NoReader, "This Reel sends no edits of a roadmap."))
	case len(form.Items) == 0:
		return refuse("Nothing was sent: no edit was given.")
	}
	set := lead.RoadmapSet{Spec: form.Spec}
	for _, m := range form.Items {
		one := lead.RoadmapMark{Handle: m.Handle, Text: m.Text, Phase: m.Phase, Checked: m.Checked, Task: m.Task, Action: m.Action,
			Priority: m.Priority, Linked: m.Linked}
		if m.Action == lead.MarkFile {
			one.New = &nodes.NewTask{ID: m.ID, Title: m.Title, Goal: m.Goal}
		}
		for _, a := range m.After {
			one.After = append(one.After, nodes.After{Task: a.Task})
		}
		set.Items = append(set.Items, one)
	}
	ctx, cancel := context.WithTimeout(r, within)
	defer cancel()
	_, err = h.Reader.SendRoadmap(ctx, project, set)
	var filed *lead.TasksFiledError
	var moved *lead.RoadmapMovedError
	var kept *nodes.ItemsHeldError
	switch {
	// First: it wraps what stopped the roadmap, and the tasks are there whatever that was.
	case errors.As(err, &filed):
		return web.Invalid("filed", plain(err))
	// Task folders were made and not all of it reached the queue: the words name them.
	case errors.Is(err, nodes.ErrTaskSaved):
		// What to do is the page's to say: the words of the domain are an agent's.
		return web.Invalid("saved", plain(errors.New(strings.Replace(err.Error(), ". File them again with existing: ", ": ", 1))))
	case errors.As(err, &moved):
		return web.Invalid("changed", lines(moved.Handles))
	case errors.As(err, &kept):
		return web.Invalid("held", lines(kept.Handles))
	case err != nil:
		h.Log.Warn("the roadmap edits were not sent", "project", project, "error", err)
		return refuse(plain(err))
	}
	return web.Back()
}

// lines are the handles one a line, no more than a refusal may take. The page reads the roadmaps
// again after it and finds the others itself.
func lines(handles []string) string {
	out := strings.Join(handles, "\n")
	for frame.Short(out) != out {
		handles = handles[:len(handles)-1]
		out = strings.Join(handles, "\n")
	}
	return out
}

// plain is an error as a person reads it, with no known kind of key in it.
func plain(err error) string {
	words := strings.ReplaceAll(err.Error(), "ship: ", "")
	// Before the words are cut: half a key would not be known for one.
	return frame.Said(errors.New(string(artifacts.Redact([]byte(words)))))
}
