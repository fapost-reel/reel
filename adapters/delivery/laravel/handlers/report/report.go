// Package report gives the page the draft of a fault report and checks the text a person edited.
// Nothing is sent, stored or logged here: the person opens the link themself
// (adr-20261226-a-fault-is-reported-by-the-persons-own-press).
package report

import (
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	domain "github.com/fapost-reel/reel/domain/report"
)

// Handler answers the requests of the report panel.
type Handler struct {
	Store nodes.Store
	// Reel is the running build's version, OS what the system calls itself ("macOS 15"); Home and
	// User are what a text is held against.
	Reel, OS, Home, User string
}

// Draft is what the panel opens with. It has no link: only the check of a text gives one.
type Draft struct {
	Text string `json:"text"`
	// Empty is the form to paste a text into that is too long for a link.
	Empty string `json:"empty"`
}

// Checked is the answer to a text. It carries the number of the request, not the text: the page
// matches the answer to what it asked by Seq.
type Checked struct {
	Seq      int      `json:"seq"`
	Warnings []string `json:"warnings"`
	// Title is the one in the link, shown so that the person reads it too.
	Title string `json:"title"`
	// Link is empty when the whole link is over the limit: the page then offers "Copy".
	Link string `json:"link"`
}

// input reads what a report is made of: a project that is named must exist, and a node must be one of its runs.
// The message of a failure is never read.
func (h *Handler) input(r *web.Request, project, node string) (domain.Input, error) {
	in := domain.Input{Reel: h.Reel, OS: h.OS}
	err := h.Store.Read(r, func(tx nodes.Tx) error {
		if project != "" {
			if _, err := tx.Project(project); err != nil {
				return err
			}
		}
		if node == "" {
			return nil
		}
		n, err := tx.Node(node)
		if err != nil {
			return err
		}
		run, err := tx.Run(n.Run)
		if err != nil {
			return err
		}
		if run.Project != project {
			return nodes.ErrNotFound
		}
		in.Stage, in.Runtime, in.Kind = n.Stage, n.Executor.Runtime, executors.Unknown
		attempts, err := tx.Attempts(n.ID)
		if err != nil {
			return err
		}
		// The kind of the last attempt that failed; none that failed leaves the kind unknown.
		for i := len(attempts) - 1; i >= 0; i-- {
			if attempts[i].Status == nodes.AttemptFailed {
				in.Kind, in.RuntimeVersion = attempts[i].Failure.Kind, attempts[i].RuntimeVersion
				break
			}
		}
		return nil
	})
	return in, err
}

// Show answers with the draft; with ?node= it is about that node's stage.
func (h *Handler) Show(r *web.Request) *web.Response {
	in, err := h.input(r, r.PathValue("project"), r.URL.Query().Get("node"))
	if err != nil {
		return frame.Fail(err)
	}
	return web.JSON(Draft{Text: domain.Build(in).Text(), Empty: domain.Empty()})
}

// Check holds the person's text against what must not be in it and answers with the link made of
// it. The title is made here, of the closed fields, never taken from the page. It writes nothing
// and logs nothing of the body, which may hold a key.
func (h *Handler) Check(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Seq  int    `json:"seq"`
		Node string `json:"node"`
		Text string `json:"text"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	in, err := h.input(r, r.PathValue("project"), form.Node)
	if err != nil {
		return frame.Fail(err)
	}
	made := domain.Build(in)
	out := Checked{Seq: form.Seq, Title: made.Title(), Warnings: domain.Check(form.Text, made.Text(), h.Home, h.User)}
	if link, ok := domain.Link(out.Title, form.Text); ok {
		out.Link = link
	}
	return web.JSON(out)
}
