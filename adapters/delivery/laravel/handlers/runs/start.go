package runs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Machine is what starting a run needs beside the database. cmd/reel gives it. Its answers come
// from git and the forge, so each may take seconds.
type Machine interface {
	// StartManual starts a run of a task in the project's main checkout, or says why not.
	StartManual(ctx context.Context, project, task string) (nodes.Run, error)
	// TaskStarts says what the starts of each task would be refused with, "" for a new one, and starts nothing.
	TaskStarts(ctx context.Context, project string, tasks []string) ([]lead.TaskStart, error)
	// StartNew creates a task and starts a manual run of it. An error after the task was made is
	// nodes.ErrTaskSaved.
	StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error)
	// StartBreakage creates the task of a breakage and starts a run of it in a tree of its own, taking
	// hold around making the task and the run. Under it the form is held to at before anything is made,
	// and the run that waits is told of the task before a run of it starts, so that a task left without a
	// run is named too: the caller writes no link. An error after the task was made is nodes.ErrTaskSaved.
	StartBreakage(ctx context.Context, project string, task nodes.NewTask, at nodes.BreakageAt, hold func() func()) (nodes.Run, error)
	// StartAside starts a run of a task in a tree of Reel's own, by hand or by the autopilot.
	StartAside(ctx context.Context, project string, a lead.Aside) (nodes.Run, error)
	// StartFix is of the agent's small_fix (acts.Machine).
	StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() func()) (nodes.Run, error)
	// ContinueOnFresh continues a run on the newest commit of the default branch (acts.Machine).
	ContinueOnFresh(ctx context.Context, run string, hold func() func()) (nodes.Run, error)
	// Head is the commit the main checkout at root stands on.
	Head(ctx context.Context, root string) (string, error)
	// Accounts are the logins known on this machine for the forge of the origin of the checkout at
	// root, and that forge's words.
	Accounts(ctx context.Context, root string) ([]string, forge.Words, error)
	// Preview is what a run that waits to be seen would send.
	Preview(ctx context.Context, run string) (forge.Preview, error)
	// Outcome looks at what is known of a run that waits with an unknown outcome. It changes nothing.
	Outcome(ctx context.Context, run string) (lead.Outcome, error)
	// Changes looks at what changed around a paused run. It writes nothing of the run.
	Changes(ctx context.Context, run string) (lead.Changes, error)
	// Stands refuses a manual run whose checkout stands on another commit than the one it began from.
	Stands(ctx context.Context, run string) error
}

// ChooseAccount is a start that needs the person to say which account the project's work is sent as.
type ChooseAccount struct {
	Logins []string
	// Service is what the forge of the accounts is called.
	Service string
	Err     error
}

func (e *ChooseAccount) Error() string { return e.Err.Error() }
func (e *ChooseAccount) Unwrap() error { return e.Err }

// noMachine is why this Reel starts no runs.
func (h *Handler) noMachine() string {
	if h.NoRuns != "" {
		return h.NoRuns
	}
	return "This Reel starts no runs."
}

// startable is a task as the list shows it. Why is empty when it can be started.
type startable struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Class string `json:"class"`
	Why   string `json:"why"`
	// Warning is what a task that can be started lacks, or "".
	Warning string `json:"warning"`
}

type taskList struct {
	Tasks []startable `json:"tasks"`
	// Dir is where Reel looks for tasks, Account the login the project's work is sent as or "".
	Dir     string `json:"dir"`
	Account string `json:"account"`
	// Reach is how far Reel takes the work of this project.
	Reach string `json:"reach"`
	// Error says why no task can be started now.
	Error string `json:"error"`
}

// Tasks answers with the project's task folders, each with what stands in the way of its start. The
// page asks when the list is opened.
func (h *Handler) Tasks(r *web.Request) *web.Response {
	id := r.PathValue("project")
	var project nodes.Project
	var unfinished []nodes.Run
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if project, err = tx.Project(id); err != nil {
			return err
		}
		all, err := tx.Runs(nodes.RunFilter{Project: id})
		for _, run := range all {
			if !run.Status.Finished() {
				unfinished = append(unfinished, run)
			}
		}
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	out := taskList{Tasks: []startable{}, Dir: filepath.Join(project.Path, ".ai", "workspace", "tasks"), Account: project.Account, Reach: string(project.Reach)}
	if !project.Reach.Valid() {
		out.Reach = string(reach.Fallback)
	}
	tasks, err := h.Engine.Tasks.List(project.Path)
	if err != nil {
		out.Error = "The tasks cannot be read: " + said(err)
		return web.JSON(out)
	}
	if h.Machine == nil {
		out.Error = h.noMachine()
	}
	why := h.whyNot(r, project, unfinished)
	for _, t := range tasks {
		s := startable{ID: t.ID, Title: t.Title, Class: string(t.Class)}
		s.Why = why(t.ID, t.Class)
		if s.Why == "" && t.NoGoal {
			s.Warning = "It has no goal. Write it under ## Goal in its task.md."
		}
		out.Tasks = append(out.Tasks, s)
	}
	return web.JSON(out)
}

// whyNot says of a task of the project why no run of it can be started by hand now, "" when one
// can. unfinished are the project's runs that are not finished. Without a Machine it says only
// what those runs hold against it.
func (h *Handler) whyNot(ctx context.Context, project nodes.Project, unfinished []nodes.Run) func(task string, class process.Class) string {
	// The process the run would follow is the one of the commit the checkout stands on.
	var proc process.Process
	unread := ""
	if h.Machine != nil {
		proc, unread = h.checkoutProcess(ctx, project)
	}
	return func(task string, class process.Class) string {
		why := ""
		for _, run := range unfinished {
			switch {
			case run.Task == task:
				why = "A run of it is not finished."
			case run.InCheckout() && why == "":
				why = "The run of " + run.Task + " works in the checkout."
			}
		}
		if why != "" || h.Machine == nil {
			return why
		}
		// A task with no class has the route that judges it.
		_, routed := proc.Route(class, process.Full)
		blocked := cannotStart(proc, class)
		switch {
		case unread != "":
			return unread
		case !routed && class == "":
			return "The task has no class."
		case !routed:
			return "No route for class " + string(class) + " at the checkout's commit."
		case blocked != "":
			return said(errors.New(blocked))
		}
		// What Jig's files hold against it, as the start itself asks.
		if err := h.Engine.Tasks.MayStart(project.Path, task); err != nil {
			return said(err)
		}
		return ""
	}
}

// cannotStart is why no run starts along the route of a class that the process has, "" when one may.
// A depth takes no stage of a route that needs a yes, so the full route answers for all.
func cannotStart(proc process.Process, class process.Class) string {
	route, _ := proc.Route(class, process.Full)
	if err := route.Startable(); err != nil {
		return strings.TrimPrefix(err.Error(), "process: ")
	}
	return ""
}

// checkoutProcess is the process a manual run would follow, the one of the commit the checkout
// stands on, or a sentence that says why there is none. It needs a Machine.
func (h *Handler) checkoutProcess(ctx context.Context, project nodes.Project) (process.Process, string) {
	head, err := h.Machine.Head(ctx, project.Path)
	if err != nil {
		return process.Process{}, "The checkout has no commit to start from: " + said(err)
	}
	proc, err := h.Engine.Process(ctx, project.ID, head)
	if err != nil {
		return process.Process{}, "The process of the project cannot be read: " + said(err)
	}
	return proc, ""
}

// Accounts answers with the logins to choose from.
func (h *Handler) Accounts(r *web.Request) *web.Response {
	out := struct {
		Logins []string `json:"logins"`
		// Service and SignIn are the forge's name and the command that signs an account in.
		Service string `json:"service"`
		SignIn  string `json:"signIn"`
		Error   string `json:"error"`
	}{Logins: []string{}}
	if h.Machine == nil {
		out.Error = h.noMachine()
		return web.JSON(out)
	}
	var p nodes.Project
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(r.PathValue("project"))
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	logins, words, err := h.Machine.Accounts(r, p.Path)
	out.Service, out.SignIn = words.Service, words.SignIn
	if err != nil {
		out.Error = "The accounts cannot be read: " + said(err)
	}
	out.Logins = append(out.Logins, logins...)
	return web.JSON(out)
}

type account struct {
	Login string `json:"login"`
}

// SetAccount keeps the login the project's work is sent as.
func (h *Handler) SetAccount(r *web.Request) *web.Response {
	form, err := r.Bind[account]()
	if err != nil {
		return web.Fail(err)
	}
	switch err := h.Engine.SetAccount(r, r.PathValue("project"), form.Login); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("start", said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// within bounds a look at what holds the starts: it asks git, the sandbox and the forge, in place
// of the framework's 30 s. mostAsked bounds the tasks of one look; each takes a few reads of its own.
const (
	within    = 2 * time.Minute
	mostAsked = 500
)

// hindrance is what the presses that start a task would meet. Task is "" for a new one. Why is "" when
// nothing holds a start by hand, Run the run that does.
type hindrance struct {
	Task string `json:"task"`
	Why  string `json:"why"`
	Run  string `json:"run"`
	// Now is of "Run now", as far as it is known before the press. Checkout is of "In checkout": why says
	// what stands there without what to do, and copy that a run in a copy would start.
	Now struct {
		Why string `json:"why"`
	} `json:"now"`
	Checkout struct {
		Why  string `json:"why"`
		Run  string `json:"run"`
		Copy bool   `json:"copy"`
	} `json:"checkout"`
}

// hindranceOf puts a look at a task into the words of the page.
func hindranceOf(s lead.TaskStart) hindrance {
	held := hindrance{Task: s.Task, Run: s.Run}
	// An account to choose holds nothing: the press itself asks for it.
	var choose *ChooseAccount
	if s.Err != nil && !errors.As(s.Err, &choose) {
		held.Why = said(s.Err)
	}
	held.Checkout.Why, held.Checkout.Run = held.Why, s.Run
	var busy *nodes.CheckoutBusy
	if errors.As(s.Err, &busy) {
		held.Checkout.Why, held.Checkout.Copy = said(errors.New(busy.Why())), busy.Copy
	}
	if s.Now != nil {
		held.Now.Why = said(s.Now)
	}
	return held
}

// asideHint is what a copy in place of a busy checkout means.
const asideHint = "Reel changes nothing there. A copy starts from the newest main, without what is only in your checkout."

// refusedStart is what a form shows of a start that was refused. Where the checkout was chosen and is busy, "copy"
// is there when a copy would start.
func refusedStart(how acts.How, err error) validation.Errors {
	var busy *nodes.CheckoutBusy
	if how != acts.Checkout || !errors.As(err, &busy) {
		return validation.Errors{{Field: "start", Messages: []string{said(err)}}}
	}
	out := validation.Errors{{Field: "start", Messages: []string{said(errors.New(busy.Why()))}}}
	if busy.Copy {
		out = append(out, validation.FieldError{Field: "copy", Messages: []string{asideHint}})
	}
	return out
}

// Starts answers with what holds the starts of each task asked of and, with new, of one not made yet. The page asks before the
// press; a press asks anew. An answer that is an error says nothing of any task.
func (h *Handler) Starts(r *web.Request) *web.Response {
	id := r.PathValue("project")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		_, err := tx.Project(id)
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	var tasks []string
	seen := map[string]bool{}
	for _, task := range r.URL.Query()["task"] {
		if !seen[task] {
			seen[task], tasks = true, append(tasks, task)
		}
	}
	if r.URL.Query().Get("new") != "" {
		tasks = append(tasks, "")
	}
	if len(tasks) > mostAsked {
		return web.Abort(422)
	}
	out := struct {
		Tasks []hindrance `json:"tasks"`
	}{Tasks: []hindrance{}}
	switch {
	case len(tasks) == 0:
	case h.Machine == nil:
		none := errors.New(h.noMachine())
		for _, task := range tasks {
			out.Tasks = append(out.Tasks, hindranceOf(lead.TaskStart{Task: task, Err: none, Now: none}))
		}
	default:
		ctx, cancel := context.WithTimeout(r, within)
		defer cancel()
		starts, err := h.Machine.TaskStarts(ctx, id, tasks)
		if err != nil {
			h.Log.Warn("what holds the starts cannot be asked", "project", id, "error", err)
			return frame.Fail(err)
		}
		for _, s := range starts {
			out.Tasks = append(out.Tasks, hindranceOf(s))
		}
	}
	return web.JSON(out)
}

type startForm struct {
	Task string `json:"task"`
	// Stay leaves the person on the page they started it from, as the board of the queue.
	Stay bool `json:"stay"`
	// How is the way that was chosen, "" on a page of before there was one: the checkout. Seen is what a
	// page that offers "now" showed of the autopilot.
	How  acts.How `json:"how"`
	Seen string   `json:"seen"`
}

// Start starts a run of a task and leads to it, or queues the task again and leads to the queue.
func (h *Handler) Start(r *web.Request) *web.Response {
	form, err := r.Bind[startForm]()
	if err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("project")
	to := "/projects/" + id + "/queue"
	if form.How == acts.Queue {
		err = h.Acts.QueueAgain(r, id, form.Task)
	} else if h.Machine == nil {
		return web.Invalid("start", h.noMachine())
	} else {
		var run nodes.Run
		run, err = h.Acts.Start(r, id, form.Task, acts.Way{How: form.How, Seen: form.Seen})
		to = "/projects/" + id + "/runs/" + run.ID
	}
	var choose *ChooseAccount
	switch {
	case errors.As(err, &choose):
		return web.InvalidErrors(chooseAccount(choose))
	case err != nil:
		h.Log.Info("a run was not started", "project", id, "task", form.Task, "error", err)
		return web.InvalidErrors(refusedStart(form.How, err))
	}
	if form.Stay {
		return web.Back()
	}
	return web.Redirect(to)
}

// chooseAccount is what a form shows when a start needs an account to be chosen.
func chooseAccount(choose *ChooseAccount) validation.Errors {
	// Logins hold no comma.
	return validation.Errors{
		{Field: "start", Messages: []string{"Choose the " + choose.Service + " account the work of this project is sent as."}},
		{Field: "accounts", Messages: []string{strings.Join(choose.Logins, ",")}},
	}
}

// said is an error as the page shows it: a sentence, without the kind the domain marks it with.
func said(err error) string { return frame.Said(err) }
