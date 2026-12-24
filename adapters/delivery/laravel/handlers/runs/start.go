package runs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Machine is what starting a run needs beside the database. cmd/reel gives it. Its answers come
// from git and the forge, so each may take seconds.
type Machine interface {
	// StartManual starts a run of a task in the project's main checkout, or says why not.
	StartManual(ctx context.Context, project, task string) (nodes.Run, error)
	// StartNew creates a task and starts a manual run of it. An error after the task was made is
	// nodes.ErrTaskSaved.
	StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error)
	// Head is the commit the main checkout at root stands on.
	Head(ctx context.Context, root string) (string, error)
	// Accounts are the logins of the forge known on this machine.
	Accounts(ctx context.Context) ([]string, error)
	// Preview is what a run that waits to be seen would send.
	Preview(ctx context.Context, run string) (forge.Preview, error)
}

// ChooseAccount is a start that needs the person to say which account the project's work is sent as.
type ChooseAccount struct {
	Logins []string
	Err    error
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
	// The process the run would follow is the one of the commit the checkout stands on.
	var proc process.Process
	unread := ""
	if h.Machine != nil {
		proc, unread = h.checkoutProcess(r, project)
	}
	for _, t := range tasks {
		s := startable{ID: t.ID, Title: t.Title, Class: string(t.Class)}
		for _, run := range unfinished {
			switch {
			case run.Task == t.ID:
				s.Why = "A run of it is not finished."
			case run.Mode == nodes.Manual && s.Why == "":
				s.Why = "The run of " + run.Task + " works in the checkout."
			}
		}
		// A task with no class has the route that judges it.
		_, routed := proc.Route(t.Class, process.Full)
		blocked := cannotStart(proc, t.Class)
		switch {
		case s.Why != "" || h.Machine == nil:
		case unread != "":
			s.Why = unread
		case !routed && s.Class == "":
			s.Why = "The task has no class."
		case !routed:
			s.Why = "No route for class " + s.Class + " at the checkout's commit."
		case blocked != "":
			s.Why = said(errors.New(blocked))
		}
		// What Jig's files hold against it, as the start itself asks.
		if s.Why == "" && h.Machine != nil {
			if err := h.Engine.Tasks.MayStart(project.Path, t.ID); err != nil {
				s.Why = said(err)
			}
		}
		if s.Why == "" && t.NoGoal {
			s.Warning = "It has no goal. Write it under ## Goal in its task.md."
		}
		out.Tasks = append(out.Tasks, s)
	}
	return web.JSON(out)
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
		Error  string   `json:"error"`
	}{Logins: []string{}}
	if h.Machine == nil {
		out.Error = h.noMachine()
		return web.JSON(out)
	}
	logins, err := h.Machine.Accounts(r)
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

type startForm struct {
	Task string `json:"task"`
}

// Start starts a manual run of a task and leads to it.
func (h *Handler) Start(r *web.Request) *web.Response {
	form, err := r.Bind[startForm]()
	if err != nil {
		return web.Fail(err)
	}
	if h.Machine == nil {
		return web.Invalid("start", h.noMachine())
	}
	id := r.PathValue("project")
	h.starting.Lock()
	defer h.starting.Unlock()
	run, err := h.Machine.StartManual(r, id, form.Task)
	var choose *ChooseAccount
	switch {
	case errors.As(err, &choose):
		return web.InvalidErrors(chooseAccount(choose))
	case err != nil:
		h.Log.Info("a run was not started", "project", id, "task", form.Task, "error", err)
		return web.Invalid("start", said(err))
	}
	return web.Redirect("/projects/" + id + "/runs/" + run.ID)
}

// chooseAccount is what a form shows when a start needs an account to be chosen.
func chooseAccount(choose *ChooseAccount) validation.Errors {
	// Logins hold no comma.
	return validation.Errors{
		{Field: "start", Messages: []string{"Choose the GitHub account the work of this project is sent as."}},
		{Field: "accounts", Messages: []string{strings.Join(choose.Logins, ",")}},
	}
}

// said is an error as the page shows it: a sentence, without the kind the domain marks it with.
func said(err error) string {
	text := strings.ReplaceAll(err.Error(), nodes.ErrRefused.Error()+": ", "")
	first, size := utf8.DecodeRuneInString(text)
	text = string(unicode.ToUpper(first)) + text[size:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
