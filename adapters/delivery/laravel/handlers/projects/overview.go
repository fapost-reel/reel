package projects

import (
	"context"
	"slices"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/queue"
	"github.com/fapost-reel/reel/domain/nodes"
)

// answerWithin bounds the reading of one project's folder: a disk that is gone may never answer.
const answerWithin = 3 * time.Second

// queued is a task of a queue, with what the page counts it by.
type queued struct {
	ID       string `json:"id"`
	Started  bool   `json:"started"`
	Finished bool   `json:"finished"`
	Run      string `json:"run"`
}

// Overview is one project as the page of all of them shows it.
type Overview struct {
	frame.Project
	// Suspended is why its autopilot takes no new task, or "".
	Suspended string `json:"suspended"`
	// Error says why its runs cannot be shown, "" when they can.
	Error string `json:"error"`
	// Going are the unfinished rows of its list of runs, without those that wait for the person.
	Going []frame.Run `json:"going"`
	// Waiting is how many things wait for the person in it, those of Waits.
	Waiting int `json:"waiting"`
	// Unread says why its queue cannot be shown, "" when it can.
	Unread string   `json:"unread"`
	Queue  []queued `json:"queue"`
	Next   string   `json:"next"`
}

// Wait is one thing that waits for the person, said in a line: its question is on the page it leads to.
type Wait struct {
	Project string    `json:"project"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Run     string    `json:"run"`
	Task    string    `json:"task"`
	Need    string    `json:"need"`
	Stage   string    `json:"stage"`
	At      time.Time `json:"at"`
	// Proposal is an agent's that stands alone, or nil.
	Proposal *proposal `json:"proposal"`
}

type proposal struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Task     string `json:"task"`
	Position string `json:"position"`
}

// Show is the page of all projects, or says how to add the first one.
func (h *Handler) Show(r *web.Request) *web.Response {
	var list []Overview
	var notice *frame.Notice
	important, rest := []Wait{}, []Wait{}
	now := h.Now()
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		all, err := tx.Projects()
		if err != nil {
			return err
		}
		if notice, err = frame.LastNotice(tx); err != nil {
			return err
		}
		if tx, err = acts.Ahead(tx); err != nil {
			return err
		}
		for _, p := range all {
			one := Overview{Project: frame.NewProject(p), Suspended: p.Suspended, Going: []frame.Run{}, Queue: []queued{}}
			waits, going, err := standing(tx, p.ID)
			if err != nil {
				if r.Context().Err() != nil {
					return err
				}
				// One project's records keep no other from being shown.
				h.Log.Error("the runs of a project cannot be read", "project", p.ID, "error", err)
				one.Error = "Its runs cannot be read. " + frame.Said(err)
			} else {
				one.Going, one.Waiting = going, waits.Count()
				important = append(important, waitsOf(one.Project, waits.Important)...)
				rest = append(rest, waitsOf(one.Project, waits.Rest)...)
			}
			list = append(list, one)
		}
		return nil
	}); err != nil {
		return frame.Fail(err)
	}
	if len(list) == 0 {
		return inertia.Render("Empty")
	}
	slices.SortStableFunc(rest, func(a, b Wait) int { return b.At.Compare(a.At) })
	slices.SortStableFunc(important, func(a, b Wait) int { return b.At.Compare(a.At) })
	// The files after the snapshot, as on every page.
	h.queues(r.Context(), list)
	return inertia.Render("Projects", inertia.Props{
		"projects": list, "waits": append(important, rest...), "notice": notice, "now": now,
	})
}

// standing is what waits for the person in a project and what goes on beside it.
func standing(tx nodes.Tx, project string) (acts.List, []frame.Run, error) {
	waits, err := acts.ForPerson(tx, project)
	if err != nil {
		return waits, nil, err
	}
	going, err := frame.Unfinished(tx, project)
	if err != nil {
		return waits, nil, err
	}
	return waits, slices.DeleteFunc(going, func(r frame.Run) bool {
		return slices.ContainsFunc(slices.Concat(waits.Important, waits.Rest), func(i acts.Item) bool {
			// A proposal about a run that goes on is no wait of the run itself.
			return i.Run == r.ID && i.Kind != acts.ItemProposal
		})
	}), nil
}

func waitsOf(p frame.Project, items []acts.Item) []Wait {
	var out []Wait
	for _, i := range items {
		w := Wait{Project: p.ID, Name: p.Name, Kind: string(i.Kind), Run: i.Run, Task: i.Task, Need: i.Need, Stage: i.Stage, At: i.At}
		if i.Kind == acts.ItemProposal {
			one := i.Proposals[0]
			w.Proposal = &proposal{ID: one.ID, Kind: string(one.Kind), Task: one.Task, Position: string(one.Body.Position)}
		}
		out = append(out, w)
	}
	return out
}

// queues reads the queue of each project beside the others, and goes on without a folder that does not
// answer. No reading can be called off, so while one hangs its folder is not asked again.
func (h *Handler) queues(ctx context.Context, list []Overview) {
	type answer struct {
		at   int
		view queue.View
	}
	answers := make(chan answer, len(list))
	left := map[int]bool{}
	for i, p := range list {
		end, ok := h.reading.begin(p.ID)
		if !ok {
			list[i].Unread = silent(p.Path)
			continue
		}
		left[i] = true
		go func() {
			defer end()
			answers <- answer{i, queue.Read(ctx, h.Engine, h.Log, p.Project)}
		}()
	}
	late := time.After(answerWithin)
	for len(left) > 0 {
		select {
		case a := <-answers:
			delete(left, a.at)
			one := &list[a.at]
			one.Unread, one.Next = a.view.Error, a.view.Next
			for _, i := range a.view.Items {
				one.Queue = append(one.Queue, queued{i.ID, i.Started, i.Finished, i.Run})
			}
		case <-late:
			for i := range left {
				list[i].Unread = silent(list[i].Path)
			}
			return
		}
	}
}

func silent(root string) string {
	return "The folder " + root + " does not answer. If it is on another disk or a server, connect it, then reload the page."
}

// reading are the readings of folders under way: when each began, by project.
type reading struct {
	sync.Mutex
	since map[string][]time.Time
}

// begin records a reading of the folder and gives its end; false while an earlier one is overdue.
func (r *reading) begin(project string) (end func(), ok bool) {
	r.Lock()
	defer r.Unlock()
	now := time.Now()
	if slices.ContainsFunc(r.since[project], func(at time.Time) bool { return now.Sub(at) > answerWithin }) {
		return nil, false
	}
	if r.since == nil {
		r.since = map[string][]time.Time{}
	}
	r.since[project] = append(r.since[project], now)
	return func() {
		r.Lock()
		defer r.Unlock()
		of := r.since[project]
		if i := slices.Index(of, now); i >= 0 {
			r.since[project] = slices.Delete(of, i, i+1)
		}
	}, true
}
