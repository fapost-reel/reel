package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Handler serves the tools on the daemon's tools socket.
type Handler struct {
	Acts *acts.Acts
	// Specs reads the specifications of a project's default branch; nil where this Reel cannot.
	Specs func(ctx context.Context, project string) (lead.Specs, error)
	// CommonDir names the repository of a folder: two folders of one repository are of one project.
	CommonDir func(ctx context.Context, dir string) (string, error)
	// Origin is the address of the page, for the link to a run: an address alone, with no code.
	Origin string
	Log    *slog.Logger
}

// maxArguments bounds what a call may hold.
const maxArguments = 4 << 20

// HTTP is what stands behind the tools socket: the tools, and nothing else.
func (h *Handler) HTTP() http.Handler {
	// No mux: it would send a client that asks for another path on to it.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, daemon.ToolPath)
		if !ok || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, name)
	})
}

// boundClient is what the journal names the client of a conversation on the page.
const boundClient = lead.ConversationClient

// bound carries, in a request's context, the project its socket is bound to.
type bound struct{}

// Bound is what the socket of one conversation about a project serves: the tools, as that
// conversation in that project's checkout. Whatever the caller says of itself is dropped, and its
// readings are of that project alone.
func (h *Handler) Bound(project nodes.Project, conversation string) http.Handler {
	next := h.HTTP()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(context.WithValue(r.Context(), bound{}, project.ID))
		for name := range r.Header {
			if strings.HasPrefix(http.CanonicalHeaderKey(name), "X-Reel-") {
				delete(r.Header, name)
			}
		}
		r.Header.Set(HeaderConversation, conversation)
		r.Header.Set(HeaderClient, boundClient)
		r.Header.Set(HeaderDir, url.PathEscape(project.Path))
		next.ServeHTTP(w, r)
	})
}

// call is one call of a tool: who calls, from the folder of which project, with what.
type call struct {
	ctx context.Context
	h   *Handler
	// own is the project of the session's folder, the one an action is done in.
	own  nodes.Project
	args []byte
	// only is the project a conversation's call is bound to, "" for a session outside.
	only string
}

// noProject says that the folder of a session is of no project of Reel.
var noProject = errors.New("This folder is not a project of Reel. Add it on Reel's page.")

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, name string) {
	text, err := h.run(r, name)
	reply := Reply{Text: text}
	if err != nil {
		reply = Reply{Text: h.told(name, err), Error: true}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}

// told is an error as the agent reads it: a sentence, without the kind the domain marks it with.
func (h *Handler) told(tool string, err error) string {
	switch {
	case errors.Is(err, acts.ErrMoved):
		return "The run has moved on since it was read, so nothing was done. Call `run` again."
	case errors.Is(err, noProject):
		return noProject.Error()
	}
	if h.Log != nil {
		h.Log.Info("a tool was refused or failed", "tool", tool, "error", err)
	}
	return strings.ReplaceAll(err.Error(), nodes.ErrRefused.Error()+": ", "")
}

// acting are the tools that change something: they take no project, but the session's.
var acting = map[string]func(c call) (any, error){
	"file_tasks": call.fileTasks, "edit_task": call.editTask, "change_queue": call.changeQueue,
	"start_task": call.startTask, "small_fix": call.smallFix, "pause_run": call.pauseRun, "resume_run": call.resumeRun, "stop_stage": call.stopStage,
	"propose": call.propose,
}

var reading = map[string]func(c call) (any, error){
	"projects": call.projects, "queue": call.queue, "runs": call.runs, "run": call.viewRun,
	"task": call.task, "specs": call.specs, "spec": call.spec, "waiting": call.waiting,
}

func (h *Handler) run(r *http.Request, name string) (string, error) {
	do, acts := acting[name]
	if !acts {
		if do = reading[name]; do == nil {
			return "", fmt.Errorf("%w: there is no tool %q", nodes.ErrRefused, name)
		}
	}
	args, err := io.ReadAll(io.LimitReader(r.Body, maxArguments+1))
	if err != nil {
		return "", err
	}
	if len(args) > maxArguments {
		return "", fmt.Errorf("%w: the arguments are too long", nodes.ErrRefused)
	}
	conversation := r.Header.Get(HeaderConversation)
	if conversation == "" {
		return "", fmt.Errorf("%w: a call names its conversation", nodes.ErrRefused)
	}
	// What was begun is finished, also when the client has gone.
	ctx := r.Context()
	if acts {
		ctx = context.WithoutCancel(ctx)
	}
	ctx = nodes.As(ctx, journal.Who{Actor: journal.Agent, Conversation: conversation, Client: r.Header.Get(HeaderClient)})
	c := call{ctx: ctx, h: h, args: args}
	c.only, _ = r.Context().Value(bound{}).(string)
	// The list of projects is the one answer that needs no project of its own.
	if c.only != "" {
		if c.own, err = c.of(""); err != nil {
			return "", err
		}
	} else if name != "projects" {
		dir, err := url.PathUnescape(r.Header.Get(HeaderDir))
		if err != nil {
			return "", noProject
		}
		if c.own, err = h.projectOf(ctx, dir); err != nil {
			return "", err
		}
	}
	out, err := do(c)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	err = encoder.Encode(out)
	return strings.TrimRight(b.String(), "\n"), err
}

// projectOf is the project whose repository the folder is a working copy of.
func (h *Handler) projectOf(ctx context.Context, dir string) (nodes.Project, error) {
	if !filepath.IsAbs(dir) || h.CommonDir == nil {
		return nodes.Project{}, noProject
	}
	mine, err := h.CommonDir(ctx, dir)
	if err != nil {
		return nodes.Project{}, noProject
	}
	projects, err := h.all(ctx)
	if err != nil {
		return nodes.Project{}, err
	}
	for _, p := range projects {
		if theirs, err := h.CommonDir(ctx, p.Path); err == nil && theirs == mine {
			return p, nil
		}
	}
	return nodes.Project{}, noProject
}

func (h *Handler) all(ctx context.Context) (list []nodes.Project, err error) {
	err = h.Acts.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		list, err = tx.Projects()
		return err
	})
	return list, err
}

// read reads the arguments of a call and refuses one the tool does not take.
func (c call) read(into any) error {
	if len(bytes.TrimSpace(c.args)) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(c.args))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("%w: the arguments cannot be read: %v", nodes.ErrRefused, err)
	}
	return nil
}

// page is the address of a run's page.
func (c call) page(run string) string {
	return c.h.Origin + "/projects/" + url.PathEscape(c.own.ID) + "/runs/" + url.PathEscape(run)
}
