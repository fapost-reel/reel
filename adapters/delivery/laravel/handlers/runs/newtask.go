package runs

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// classRoutes are the routes a new task can take.
type classRoutes struct {
	// Error says why they cannot be shown, "" when they can.
	Error   string       `json:"error"`
	Classes []classRoute `json:"classes"`
	// Depth is what "My setting" is now for the project, "full" or "lean".
	Depth string `json:"depth"`
}

type classRoute struct {
	Class string `json:"class"`
	// Why says why no run can start along the route, which then has no stages; "" when one may.
	Why string `json:"why"`
	// Stages are the full route, Lean and Hotfix what those depths leave of it.
	Stages []routeStage `json:"stages"`
	Lean   []routeStage `json:"lean"`
	Hotfix []routeStage `json:"hotfix"`
}

type routeStage struct {
	Name     string   `json:"name"`
	Writes   string   `json:"writes"`
	Executor Executor `json:"executor"`
	// Outside marks a stage people carry out outside Reel.
	Outside bool `json:"outside"`
}

// queuedTask is the task the address says was filed, as the queue has it.
type queuedTask struct {
	ID    string `json:"id"`
	Class string `json:"class"`
	// Why is why the autopilot does not take it now, "" when it may.
	Why string `json:"why"`
	// Run is the unfinished run of it, "" for none.
	Run string `json:"run"`
	// Taken says that it was to be started and the checkout was taken.
	Taken bool `json:"taken"`
}

// New is the page of a new task.
func (h *Handler) New(r *web.Request) *web.Response {
	id := r.PathValue("project")
	var project nodes.Project
	var around frame.Frame
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if project, err = tx.Project(id); err != nil {
			return err
		}
		around, err = frame.Load(tx, id, h.Now())
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	props := around.Props()
	startable := ""
	if h.Machine == nil {
		startable = h.noMachine()
	}
	props["startable"] = startable
	// Reading them runs git, which a reload of the frame alone does without.
	props["routes"] = inertia.Lazy(func(ctx context.Context) (classRoutes, error) { return h.routes(ctx, project), nil })
	props["tracker"] = inertia.Lazy(func(ctx context.Context) (trackerProp, error) { return h.trackerOf(ctx, project).trackerProp, nil })
	query := r.URL.Query()
	props["queued"] = h.queued(r, project, query.Get("queued"), query.Get("taken") == "1")
	return inertia.Render("NewTask", props)
}

func (h *Handler) routes(ctx context.Context, project nodes.Project) classRoutes {
	out := classRoutes{Classes: []classRoute{}, Depth: string(project.Depth)}
	if h.Machine == nil {
		out.Error = h.noMachine()
		return out
	}
	proc, why := h.checkoutProcess(ctx, project)
	out.Error = why
	for _, class := range slices.Sorted(maps.Keys(proc.Routes)) {
		blocked := cannotStart(proc, class)
		if blocked != "" {
			blocked = said(errors.New(blocked))
		}
		out.Classes = append(out.Classes, classRoute{
			Class: string(class), Why: blocked, Stages: stagesAt(proc, class, process.Full),
			Lean: stagesAt(proc, class, process.Lean), Hotfix: stagesAt(proc, class, process.Hotfix),
		})
	}
	return out
}

func stagesAt(proc process.Process, class process.Class, depth process.Depth) []routeStage {
	route, _ := proc.Route(class, depth)
	out := []routeStage{}
	if route.Startable() != nil {
		return out
	}
	gate := route.Gated()
	for _, s := range route.Stages {
		// The gate is no stage of the route; it is shown where a run stops at it.
		if gate && s.Output == artifacts.Change {
			out, gate = append(out, routeStage{Name: "gate", Executor: Executor{Runtime: "person"}}), false
		}
		out = append(out, routeStage{
			Name: s.Name, Writes: string(s.Output),
			Executor: Executor{Runtime: s.Executor.Runtime, Provider: s.Executor.Provider, Model: s.Executor.Model},
		})
	}
	for _, s := range route.External {
		out = append(out, routeStage{Name: s.Name, Outside: true})
	}
	return out
}

// queued is the task of the address when the queue file has it: the address alone says nothing.
func (h *Handler) queued(ctx context.Context, project nodes.Project, id string, taken bool) *queuedTask {
	if id == "" {
		return nil
	}
	all, err := h.Engine.Queue(ctx, project.ID)
	if err != nil {
		h.Log.Warn("the queue cannot be read", "project", project.ID, "error", err)
		return nil
	}
	at := slices.IndexFunc(all.Items, func(q nodes.Queued) bool { return q.ID == id })
	if at < 0 {
		return nil
	}
	found := all.Items[at]
	// A run of Reel's own that is under way is no reason the autopilot leaves the task.
	if found.Run != "" {
		found.Why = ""
	}
	return &queuedTask{ID: id, Class: string(found.Class), Why: found.Why, Run: found.Run, Taken: taken}
}

type newTaskForm struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Goal  string `json:"goal"`
	// Depth is "" for the person's setting.
	Depth string `json:"depth"`
	// Priority is a pointer: one that is left out is not 0, the most urgent.
	Priority *int `json:"priority"`
	Start    bool `json:"start"`
	// Card names what was read of the task's issue for this form, "" for none.
	Card string `json:"card"`
	// Talk is the dialog held about the form, whose memory the task takes over, "" for none.
	Talk string `json:"talk"`
}

// task is what the form asks to create. A title is one line of task.md. The class and the criteria
// are not the person's to fill in: the run finds them.
func (f newTaskForm) task() nodes.NewTask {
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	t := nodes.NewTask{
		ID: strings.TrimSpace(f.ID), Title: oneLine(f.Title), Goal: strings.TrimSpace(f.Goal),
		Depth: process.Depth(f.Depth),
	}
	return t
}

// wrong is what a form is refused for, the first reason of each field.
type wrong map[string]string

func (w wrong) add(field, message string) {
	if w[field] == "" {
		w[field] = frame.Short(message)
	}
}

// response sends the reasons back in the order of the form.
func (w wrong) response() *web.Response {
	var out validation.Errors
	for _, field := range []string{"id", "title", "goal", "depth", "priority", "start"} {
		if w[field] != "" {
			out = append(out, validation.FieldError{Field: field, Messages: []string{w[field]}})
		}
	}
	return web.InvalidErrors(out)
}

// fields are the reasons that can be seen in the form itself.
func (f newTaskForm) fields(t nodes.NewTask, request func() string) wrong {
	w := wrong{}
	if t.ID == "" {
		w.add("id", "Give the task an id. It names the task's folder.")
	}
	if t.Title == "" {
		w.add("title", "Give the task a title. It names the run and the "+request()+".")
	}
	if t.Goal == "" {
		w.add("goal", "Say what to do and why. The agents work from it.")
	}
	if t.Depth != "" && t.Depth != process.Full && t.Depth != process.Lean && t.Depth != process.Hotfix {
		w.add("depth", "Choose My setting, Full, Lean or Hotfix. It picks how much of the route the task takes.")
	}
	if f.Priority == nil || *f.Priority < 0 || *f.Priority > 5 {
		w.add("priority", "Choose a priority from 0 to 5. It orders the queue.")
	}
	return w
}

// sort puts each reason of a refused task at its field. It gives back what is none of the
// domain's refusals, which is nobody's mistake in the form.
func (w wrong) sort(err error, t nodes.NewTask) (other error) {
	if err == nil {
		return nil
	}
	if parts := joined(err); parts != nil {
		for _, part := range parts {
			other = errors.Join(other, w.sort(part, t))
		}
		return other
	}
	switch {
	case errors.Is(err, nodes.ErrTaskExists):
		w.add("id", t.ID+" is taken. Give the task another id.")
	case errors.Is(err, nodes.ErrInvalidID):
		w.add("id", `An id is up to 64 Latin letters, digits, dots, dashes and underscores. It starts with a letter or a digit, has no ".." and does not end in "." or ".lock". Choose another.`)
	case errors.Is(err, nodes.ErrNoGoal):
		w.add("goal", "Start the goal with plain text. Jig reads a goal that starts with a heading or a comment as none.")
	case errors.Is(err, nodes.ErrInvalidTask):
		// The title's and the depth's own reasons say it better.
		if w["title"] == "" && w["depth"] == "" {
			w.add("start", said(err))
		}
	case errors.Is(err, nodes.ErrUnreadable):
		why := strings.ReplaceAll(err.Error(), nodes.ErrUnreadable.Error()+": ", "")
		w.add("start", said(errors.New(why))+" Update Reel, then try again.")
	case errors.Is(err, nodes.ErrRefused):
		w.add("start", said(err))
	default:
		return err
	}
	return nil
}

// joined are the errors of a list errors.Join made, nil for any other. An error that wraps a kind
// and its cause has two parts as well, and is one reason: its text is not theirs, one per line.
func joined(err error) []error {
	list, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return nil
	}
	parts := list.Unwrap()
	lines := make([]string, len(parts))
	for i, part := range parts {
		lines[i] = part.Error()
	}
	if err.Error() != strings.Join(lines, "\n") {
		return nil
	}
	return parts
}

// saved answers for a task whose folder is made and whose start or filing then failed. It is not a
// reason to send the form again: that would be told the id is taken.
func saved(t nodes.NewTask, happened, todo string, err error) *web.Response {
	cause := said(errors.New(strings.TrimPrefix(err.Error(), nodes.ErrTaskSaved.Error()+": ")))
	// What to do comes after the cause, so the cause alone is cut.
	return web.Invalid("saved", fmt.Sprintf("%s is saved, but %s: %s %s", t.ID, happened, frame.Short(cause), todo))
}

// Create saves a new task, and starts it or files it in the queue. Everything that can be known to
// be wrong is told before anything is written.
func (h *Handler) Create(r *web.Request) *web.Response {
	form, err := r.Bind[newTaskForm]()
	if err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("project")
	task := form.task()
	reasons := form.fields(task, func() string { return h.request(r) })
	if form.Start && h.Machine == nil {
		reasons.add("start", h.noMachine())
	}
	if other := reasons.sort(h.Engine.CheckTask(r, id, task), task); other != nil {
		return frame.Fail(other)
	}
	if len(reasons) > 0 {
		return reasons.response()
	}

	if form.Card != "" {
		task.Card = h.boundCard(r, id, form.Card, task.ID)
	}

	// Under the lock of a start, so that of two presses the second finds what the first made.
	h.starting.Lock()
	defer h.starting.Unlock()
	page := "/projects/" + id + "/tasks/new?queued=" + url.QueryEscape(task.ID)
	if !form.Start {
		return h.file(r, id, task, form, page)
	}
	run, err := h.Machine.StartNew(r, id, task)
	var choose *ChooseAccount
	switch {
	case err == nil:
		h.adopt(r, id, task.ID, form.Talk)
		return web.Redirect("/projects/" + id + "/runs/" + run.ID)
	case errors.Is(err, nodes.ErrTaskSaved):
		h.adopt(r, id, task.ID, form.Talk)
		h.Log.Warn("a new task was saved and not started", "project", id, "task", task.ID, "error", err)
		return saved(task, "its run did not start", `Start it with "Run a task".`, err)
	case errors.Is(err, nodes.ErrCheckoutTaken):
		return h.file(r, id, task, form, page+"&taken=1")
	case errors.As(err, &choose):
		return web.InvalidErrors(chooseAccount(choose))
	}
	h.Log.Info("a new task was not started", "project", id, "task", task.ID, "error", err)
	// A checkout with changes or a forge that does not answer is shown as it says it.
	if other := reasons.sort(err, task); other != nil {
		reasons.add("start", said(other))
	}
	return reasons.response()
}

// adopt gives a created task what was said about its form.
func (h *Handler) adopt(ctx context.Context, project, task, talk string) {
	if h.Talks != nil && talk != "" {
		h.Talks.Adopt(ctx, project, task, talk)
	}
}

// file creates the task and files it in the queue, and leads to the page that says so.
func (h *Handler) file(r *web.Request, project string, task nodes.NewTask, form newTaskForm, page string) *web.Response {
	priority := *form.Priority
	err := h.Engine.FileTask(r, project, task, priority)
	if err == nil || errors.Is(err, nodes.ErrTaskSaved) {
		h.adopt(r, project, task.ID, form.Talk)
	}
	if err == nil {
		return web.Redirect(page)
	}
	if errors.Is(err, nodes.ErrTaskSaved) {
		h.Log.Warn("a new task was saved and not queued", "project", project, "task", task.ID, "error", err)
		p := strconv.Itoa(priority)
		return saved(task, "it is not in the queue", "Run `jig queue set "+task.ID+" --priority "+p+"`.", err)
	}
	reasons := wrong{}
	if other := reasons.sort(err, task); other != nil {
		return frame.Fail(other)
	}
	return reasons.response()
}
