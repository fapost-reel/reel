package runs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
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

// breakageDraft is what the form of a new task is filled with to mend what holds a run.
type breakageDraft struct {
	// Run is the run that waits, which the created task is linked to.
	Run string `json:"run"`
	// The stop it waits at: what is filled in is of that one.
	Named
	// Mending is the task the run waits for now, "" for none, and Merged says that it is merged: the
	// press is held to both.
	Mending string `json:"mending"`
	Merged  bool   `json:"merged"`
	Title   string `json:"title"`
	Goal    string `json:"goal"`
	// ID is one no task has yet, "" where none was found.
	ID       string `json:"id"`
	Depth    string `json:"depth"`
	Priority int    `json:"priority"`
}

// defectDraft is what the form of a new task is filled with to mend what a merged run broke.
type defectDraft struct {
	// Run is the merged run, and Mark the mark of it that the created task is linked to.
	Run   string `json:"run"`
	Mark  int64  `json:"mark"`
	Title string `json:"title"`
	Goal  string `json:"goal"`
	// ID is one no task has yet, "" where none was found.
	ID string `json:"id"`
	// Mending is the task the mark has now, "" for none, which the press is held to.
	Mending string `json:"mending"`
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
	breakage, gone := h.breakage(r, id, query.Get("breakage"))
	defect, why := h.defect(r, id, query.Get("defect"), query.Get("mark"))
	props["breakage"], props["defect"], props["mendsGone"] = breakage, defect, cmp.Or(gone, why)
	return inertia.Render("NewTask", props)
}

// breakage is the form of a task that mends what holds the run of the address, or why there is none.
func (h *Handler) breakage(ctx context.Context, project, run string) (*breakageDraft, string) {
	if run == "" {
		return nil, ""
	}
	at, content, err := h.Engine.MayNameBreakage(ctx, project, run)
	if err != nil {
		h.Log.Info("no task of a breakage is filled in", "project", project, "run", run, "error", err)
		return nil, "Nothing is filled in. " + said(err)
	}
	title, goal, ok := artifacts.Breakage(content)
	if !ok {
		return nil, "Nothing is filled in: the verification of the run names no red check."
	}
	return &breakageDraft{Run: run, Named: Named{Node: at.Node, Stop: at.Stop}, Mending: at.Mending, Merged: at.Merged, Title: title, Goal: goal,
		ID: h.mendingID(ctx, project, strings.Trim(notOfID.ReplaceAllString(strings.ToLower(title), "-"), "-")), Depth: string(process.Hotfix)}, ""
}

// defect is the form of a task that mends what the mark of the address says, or why there is none. The
// text is read from the records and is never in an address.
func (h *Handler) defect(ctx context.Context, project, run, mark string) (*defectDraft, string) {
	if run == "" {
		return nil, ""
	}
	// An address with no number names no mark, and is told so.
	number, _ := strconv.ParseInt(mark, 10, 64)
	found, d, err := h.Engine.MayMendDefect(ctx, project, run, number)
	if err != nil {
		h.Log.Info("no task of a defect is filled in", "project", project, "run", run, "error", err)
		return nil, "Nothing is filled in. " + said(err)
	}
	title, goal := artifacts.Defect(found.ID, found.Task, d.Text)
	return &defectDraft{Run: run, Mark: d.Mark, Title: title, Goal: goal, ID: h.mendingID(ctx, project, "mend-"+strings.ToLower(found.Task)), Mending: d.Mending()}, ""
}

// mendingTries is how many numbers are tried for the id of a task that mends a breakage or a defect.
const mendingTries = 100

// notOfID is what the title of a breakage has and an id made of it does not.
var notOfID = regexp.MustCompile(`[^a-z0-9]+`)

// mendingID is the stem with the first number that makes it an id no task of the project has, "" where every
// one tried is taken. It fits the 64 characters of an id. The stem is lower case, or a pattern of issue
// numbers would read the broken task's card off it.
func (h *Handler) mendingID(ctx context.Context, project, stem string) string {
	for n := 1; n <= mendingTries; n++ {
		number := "-" + strconv.Itoa(n)
		id := strings.TrimRight(stem[:min(len(stem), 64-len(number))], ".-_") + number
		// Whatever else the check says is of a form that is not filled in yet.
		if !errors.Is(h.Engine.CheckTask(ctx, project, nodes.NewTask{ID: id}), nodes.ErrTaskExists) {
			return id
		}
	}
	return ""
}

// mayMend refuses the form of a defect that no task may be filed for, or no longer as it was filled in.
func (h *Handler) mayMend(ctx context.Context, project string, form newTaskForm) error {
	_, d, err := h.Engine.MayMendDefect(ctx, project, form.Defect, form.Mark)
	if err != nil {
		return err
	}
	return d.FilledFor(form.Mending)
}

// nameDefect writes down which task mends what the form says. The task stands whether or not it can.
func (h *Handler) nameDefect(ctx context.Context, form newTaskForm, task string) {
	if form.Defect == "" {
		return
	}
	if err := h.Engine.NameDefectTask(context.WithoutCancel(ctx), form.Defect, form.Mark, form.Mending, task); err != nil {
		h.Log.Warn("a run was not told which task mends what it broke", "run", form.Defect, "task", task, "error", err)
	}
}

// nameBreakage writes down that the run waits for the task. The task stands whether or not it can.
func (h *Handler) nameBreakage(ctx context.Context, form newTaskForm, task string) {
	run := form.Breakage
	if run == "" {
		return
	}
	// A start takes long enough for whoever asked to leave.
	if err := h.Engine.NameBreakage(context.WithoutCancel(ctx), form.breakageAt(), task); err != nil {
		h.Log.Warn("a run was not told which task mends what holds it", "run", run, "task", task, "error", err)
	}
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
	// How is the way that was chosen. Without one, from a page of before there was a choice, Start alone
	// says whether the task starts, and a checkout that a run holds sends it to the queue. Seen is of startForm.
	How  acts.How `json:"how"`
	Seen string   `json:"seen"`
	// Card names what was read of the task's issue for this form, "" for none.
	Card string `json:"card"`
	// Talk is the dialog held about the form, whose memory the task takes over, "" for none.
	Talk string `json:"talk"`
	// Breakage is the run that waits for this task to mend what holds it, "" for none.
	Breakage string `json:"breakage"`
	// The stop of that run the form was filled in for.
	Named
	// Defect is the merged run whose Mark this task is to mend, "" for none.
	Defect string `json:"defect"`
	Mark   int64  `json:"mark"`
	// Mending is the task that the mark, or the run held by a red check, had when the form was filled
	// in, "" for none.
	Mending string `json:"mending"`
	// Merged says that the task of a breakage was merged already when the form was filled in.
	Merged bool `json:"merged"`
}

// breakageAt is what the form of a breakage was filled in for.
func (f newTaskForm) breakageAt() nodes.BreakageAt {
	return nodes.BreakageAt{Run: f.Breakage, Node: f.Node, Stop: f.Stop, Mending: f.Mending, Merged: f.Merged}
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
	// A task that starts is not queued, and its priority is not kept.
	if starts := f.How != "" && f.How != acts.Queue; starts {
		return w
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
	switch form.How {
	case "":
	case acts.Queue, acts.Now, acts.Checkout, acts.Copy:
		form.Start = form.How != acts.Queue
	default:
		reasons.add("start", "Reload the page, then choose how to start it.")
	}
	if form.Start && h.Machine == nil {
		reasons.add("start", h.noMachine())
	}
	if form.Breakage != "" && form.How == acts.Checkout {
		reasons.add("start", "The task of a breakage starts in a copy: the run that waits may hold your checkout.")
	}
	if other := reasons.sort(h.Engine.CheckTask(r, id, task), task); other != nil {
		return frame.Fail(other)
	}
	if form.Breakage != "" {
		if other := reasons.sort(h.Engine.MayFileBreakage(r, id, form.breakageAt()), task); other != nil {
			return frame.Fail(other)
		}
	}
	if form.Defect != "" {
		err := h.mayMend(r, id, form)
		if form.Breakage != "" {
			err = fmt.Errorf("%w: one task mends a breakage or a defect, not both: open the form from one of them", nodes.ErrRefused)
		}
		if other := reasons.sort(err, task); other != nil {
			return frame.Fail(other)
		}
	}
	if len(reasons) > 0 {
		return reasons.response()
	}

	if form.Card != "" {
		task.Card = h.boundCard(r, id, form.Card, task.ID)
	}

	page := "/projects/" + id + "/tasks/new?queued=" + url.QueryEscape(task.ID)
	if form.How != "" && form.Start {
		run, err := h.Acts.StartNew(r, id, task, acts.Way{How: form.How, Seen: form.Seen}, func(ctx context.Context) error {
			// Another press may have named a task since.
			if form.Breakage != "" {
				return h.Engine.MayFileBreakage(ctx, id, form.breakageAt())
			}
			if form.Defect != "" {
				return h.mayMend(ctx, id, form)
			}
			return nil
		}, func(ctx context.Context) {
			h.nameBreakage(ctx, form, task.ID)
			h.nameDefect(ctx, form, task.ID)
		})
		return h.started(r, id, task, form, reasons, run, err, page, `Start it with "Run a task".`)
	}
	// The task of a breakage starts in a tree of its own and takes the lock of the starts itself.
	if form.Breakage != "" && form.Start {
		run, err := h.Machine.StartBreakage(r, id, task, form.breakageAt(), h.Acts.Starting)
		// A hotfix is filed at priority 0, whatever was chosen.
		priority := *form.Priority
		if task.Depth == process.Hotfix {
			priority = 0
		}
		return h.started(r, id, task, form, reasons, run, err, page, queueIt(task.ID, priority))
	}
	// Under the lock of a start, so that of two presses the second finds what the first made.
	defer h.Acts.Starting()()
	// Asked again under it: another press may have named a task since.
	if form.Breakage != "" {
		if other := reasons.sort(h.Engine.MayFileBreakage(r, id, form.breakageAt()), task); other != nil {
			return frame.Fail(other)
		}
	}
	if form.Defect != "" {
		if other := reasons.sort(h.mayMend(r, id, form), task); other != nil {
			return frame.Fail(other)
		}
	}
	if len(reasons) > 0 {
		return reasons.response()
	}
	if !form.Start {
		// What holds a run is waited for on its page, and what a run broke is shown on its own.
		if run := cmp.Or(form.Breakage, form.Defect); run != "" {
			page = "/projects/" + id + "/runs/" + run
		}
		return h.file(r, id, task, form, page)
	}
	run, err := h.Machine.StartNew(r, id, task)
	// A checkout that is taken files the task instead, which names it there.
	if err == nil || errors.Is(err, nodes.ErrTaskSaved) {
		h.nameDefect(r, form, task.ID)
	}
	return h.started(r, id, task, form, reasons, run, err, page, `Start it with "Run a task".`)
}

// queueIt says how a task that was saved and not filed gets into the queue.
func queueIt(task string, priority int) string {
	return "Run `jig queue set " + task + " --priority " + strconv.Itoa(priority) + "`."
}

// started answers what came of the start of a new task. page is where a task goes that could not
// start at once, todo what to do with one that was saved and not started.
func (h *Handler) started(r *web.Request, id string, task nodes.NewTask, form newTaskForm, reasons wrong, run nodes.Run, err error, page, todo string) *web.Response {
	var choose *ChooseAccount
	var busy *nodes.CheckoutBusy
	switch {
	case err == nil:
		h.adopt(r, id, task.ID, form.Talk)
		return web.Redirect("/projects/" + id + "/runs/" + run.ID)
	case errors.Is(err, nodes.ErrTaskSaved):
		h.adopt(r, id, task.ID, form.Talk)
		h.Log.Warn("a new task was saved and not started", "project", id, "task", task.ID, "error", err)
		return saved(task, "its run did not start", todo, err)
	// Changes of the person's own send nothing to the queue: the autopilot would take what they meant to lead.
	case form.How == "" && errors.As(err, &busy) && busy.ByRun():
		return h.file(r, id, task, form, page+"&taken=1")
	case form.How == acts.Checkout && errors.As(err, &busy):
		return web.InvalidErrors(refusedStart(form.How, err))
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
		h.nameBreakage(r, form, task.ID)
		h.nameDefect(r, form, task.ID)
	}
	if err == nil {
		return web.Redirect(page)
	}
	if errors.Is(err, nodes.ErrTaskSaved) {
		h.Log.Warn("a new task was saved and not queued", "project", project, "task", task.ID, "error", err)
		return saved(task, "it is not in the queue", queueIt(task.ID, priority), err)
	}
	reasons := wrong{}
	if other := reasons.sort(err, task); other != nil {
		return frame.Fail(other)
	}
	return reasons.response()
}
