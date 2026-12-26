// Package waiting shows everything that waits for the person in a project, with the proposals of
// agents, and takes the person's press on a proposal. The list and what a press does are acts'.
package waiting

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"strconv"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

type Handler struct {
	Store   nodes.Store
	Content nodes.Content
	Acts    *acts.Acts
	Now     func() time.Time
	Log     *slog.Logger
}

// Proposal is an agent's proposal as the page shows it.
type Proposal struct {
	ID       int64              `json:"id"`
	Kind     string             `json:"kind"`
	Run      string             `json:"run"`
	Task     string             `json:"task"`
	Reason   string             `json:"reason"`
	Client   string             `json:"client"`
	MadeAt   time.Time          `json:"madeAt"`
	Answers  []artifacts.Answer `json:"answers"`
	Position string             `json:"position"`
	// Spec is the draft of an edit of a specification; only an open one carries the texts.
	Spec  *specDraft `json:"spec"`
	State string     `json:"state"`
	// Why says why an open one no longer stands.
	Why string `json:"why"`
	// Outcome and By say how a settled one ended: By is "you", "reel" or "agent".
	Outcome   string     `json:"outcome"`
	By        string     `json:"by"`
	SettledAt *time.Time `json:"settledAt"`
}

type specDraft struct {
	ID     string            `json:"id"`
	Commit string            `json:"commit"`
	Files  []nodes.DraftFile `json:"files"`
}

// standing is how a draft of a specification compares with the default branch. Error says why that
// could not be asked, Stale why it was not compared.
type standing struct {
	Moved   []string `json:"moved"`
	Already bool     `json:"already"`
	Blocked string   `json:"blocked"`
	Stale   string   `json:"stale"`
	Error   string   `json:"error"`
}

type question struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
	Reason      string   `json:"reason"`
}

// Item is one thing that waits for the person.
type Item struct {
	Kind   string    `json:"kind"`
	Run    string    `json:"run"`
	Task   string    `json:"task"`
	Class  string    `json:"class"`
	Need   string    `json:"need"`
	Reason string    `json:"reason"`
	Stage  string    `json:"stage"`
	Node   string    `json:"node"`
	Stop   int64     `json:"stop"`
	At     time.Time `json:"at"`
	// Questions are those of a run that waits for an answer, Unreadable why they cannot be shown.
	Questions  []question  `json:"questions"`
	Unreadable string      `json:"unreadable"`
	Asked      *runs.Asked `json:"asked"`
	Proposals  []Proposal  `json:"proposals"`
	// asked and sent are the digests of what is read after the transaction.
	asked, sent string
}

// List is what the page shows.
type List struct {
	Important []*Item    `json:"important"`
	Rest      []*Item    `json:"rest"`
	Outdated  []Proposal `json:"outdated"`
	Decided   []Proposal `json:"decided"`
}

// Show is the page of what waits for the person in a project.
func (h *Handler) Show(r *web.Request) *web.Response {
	var f frame.Frame
	var list List
	now := h.Now()
	err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		if f, err = frame.Load(tx, r.PathValue("project"), now); err != nil {
			return err
		}
		list, err = Read(tx, f.Project.ID, now)
		return err
	})
	if err != nil {
		return frame.Fail(err)
	}
	h.Fill(r, list)
	props := f.Props()
	props["list"] = list
	return inertia.Render("Waiting", props)
}

// Read is what waits for the person in a project, as every page that shows it has it, inside the
// transaction of that page. Fill completes it.
func Read(tx nodes.Tx, project string, now time.Time) (List, error) {
	list := List{Important: []*Item{}, Rest: []*Item{}, Outdated: []Proposal{}, Decided: []Proposal{}}
	waits, err := acts.ForPerson(tx, project)
	if err != nil {
		return list, err
	}
	if list.Important, err = items(tx, waits.Important, now); err != nil {
		return list, err
	}
	if list.Rest, err = items(tx, waits.Rest, now); err != nil {
		return list, err
	}
	for _, o := range waits.Outdated {
		p := shown(o.Proposal)
		p.Why = o.Why
		list.Outdated = append(list.Outdated, p)
	}
	settled, err := tx.Proposals(nodes.ProposalFilter{Project: project, Settled: true, Limit: acts.SettledShown})
	for _, p := range settled {
		list.Decided = append(list.Decided, shown(p))
	}
	return list, err
}

// Fill reads what the items' questions are about: files, which are read after the snapshot, like
// every file.
func (h *Handler) Fill(ctx context.Context, list List) {
	for _, item := range append(append([]*Item{}, list.Important...), list.Rest...) {
		h.fill(ctx, item)
	}
}

func items(tx nodes.Tx, list []acts.Item, now time.Time) ([]*Item, error) {
	out := []*Item{}
	for _, i := range list {
		item := &Item{Kind: string(i.Kind), Run: i.Run, Task: i.Task, Class: i.Class, Need: i.Need, Reason: i.Reason,
			Stage: i.Stage, Node: i.Node, Stop: i.Stop, At: i.At, Questions: []question{}, Proposals: []Proposal{}}
		for _, p := range i.Proposals {
			item.Proposals = append(item.Proposals, shown(p))
		}
		out = append(out, item)
		if i.Kind != acts.ItemQuestion && i.Kind != acts.ItemMerge {
			continue
		}
		run, err := tx.Run(i.Run)
		if err != nil {
			return nil, err
		}
		if i.Kind == acts.ItemMerge {
			if item.Asked, item.sent, err = runs.ReadAsked(tx, run, now); err != nil {
				return nil, err
			}
			continue
		}
		made, err := tx.Nodes(run.ID)
		if err != nil {
			return nil, err
		}
		if item.asked, err = acts.Asked(tx, run, made); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// fill reads what an item's question is about.
func (h *Handler) fill(ctx context.Context, item *Item) {
	if item.Asked != nil {
		runs.FillAsked(ctx, h.Content, h.Log, item.Run, item.Asked, item.sent)
	}
	asked, err := acts.ReadQuestions(ctx, h.Content, item.asked)
	if err != nil {
		h.Log.Warn("the questions of a run cannot be read", "run", item.Run, "error", err)
		item.Unreadable = "The questions cannot be read. Open the run."
		return
	}
	for _, q := range asked {
		item.Questions = append(item.Questions, question{ID: q.ID, Text: q.Text, Options: append([]string{}, q.Options...),
			Recommended: q.Recommended, Reason: q.Reason})
	}
}

func shown(p nodes.Proposal) Proposal {
	out := Proposal{ID: p.ID, Kind: string(p.Kind), Run: p.Run, Task: p.Task, Reason: p.Reason, Client: acts.ClientName(p.Client),
		MadeAt: p.MadeAt, Answers: append([]artifacts.Answer{}, p.Body.Answers...), Position: string(p.Body.Position),
		State: string(p.State), Outcome: p.Outcome, By: string(p.SettledBy)}
	if d := p.Body.Spec; d != nil {
		out.Spec = &specDraft{ID: d.ID, Commit: d.Commit, Files: []nodes.DraftFile{}}
		for _, f := range d.Files {
			if p.State != nodes.ProposalOpen {
				f.Before, f.After = "", ""
			}
			out.Spec.Files = append(out.Spec.Files, f)
		}
	}
	if p.SettledBy == journal.Person {
		out.By = "you"
	}
	if !p.SettledAt.IsZero() {
		out.SettledAt = &p.SettledAt
	}
	return out
}

type takeForm struct {
	// Answers are the draft as the person sends it, for an answer alone.
	Answers []artifacts.Answer `json:"answers"`
	// Digest names what the person was shown would be sent, for a send alone.
	Digest string `json:"digest"`
	// Merge is whether that named the merge too.
	Merge bool `json:"merge"`
}

// Take is the person's press on a proposal.
func (h *Handler) Take(r *web.Request) *web.Response {
	form, err := r.Bind[takeForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.press(r, func(project string, id int64) error {
		return h.Acts.Take(r, project, id, acts.TakeInput{Answers: form.Answers, Digest: form.Digest, Merge: form.Merge})
	})
}

// Decline is the person's dismissal of a proposal.
func (h *Handler) Decline(r *web.Request) *web.Response {
	return h.press(r, func(project string, id int64) error { return h.Acts.Decline(r, project, id) })
}

// press does what was pressed and leads back to the page, with why it was refused.
func (h *Handler) press(r *web.Request, do func(project string, id int64) error) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("proposal"), 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	switch err := do(r.PathValue("project"), id); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+frame.Said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// Standing says how the draft of a specification compares with the default branch now. It is asked
// when the row is shown, and changes nothing.
func (h *Handler) Standing(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("proposal"), 10, 64)
	if err != nil {
		return web.Abort(404)
	}
	out := standing{Moved: []string{}}
	found, err := h.Acts.SpecStanding(r, r.PathValue("project"), id)
	switch {
	case errors.Is(err, nodes.ErrNotFound):
		return web.Abort(404)
	case errors.Is(err, nodes.ErrRefused):
		out.Error = frame.Said(err)
	case err != nil:
		h.Log.Warn("a draft of a specification cannot be compared", "proposal", id, "error", err)
		out.Error = "Reel could not read the default branch."
	default:
		for _, f := range found.Moved {
			out.Moved = append(out.Moved, path.Base(f))
		}
		out.Already, out.Blocked, out.Stale = found.Already, found.Blocked, found.Stale
	}
	return web.JSON(out)
}
