package runs

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// answerLimit is how many characters the remark on a design takes, and each answer to a question.
const answerLimit = 4000

// DesignGate is what a run waits with: the texts a yes is given to, whole, and the one digest of
// them all.
type DesignGate struct {
	Digest    string         `json:"digest"`
	Documents []GateDocument `json:"documents"`
	Questions []GateQuestion `json:"questions"`
}

// GateDocument is one of those texts: the design and, at T4, what it stands on.
type GateDocument struct {
	Kind string `json:"kind"`
	// Node is the step that wrote it, the one a conversation about it is about.
	Node string `json:"node"`
	Text string `json:"text"`
	// Changes is null until the person has answered once.
	Changes *GateChanges `json:"changes"`
}

type GateQuestion struct {
	Text        string   `json:"text"`
	Context     string   `json:"context"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
}

// GateChanges is a text against its form in the record the last answer was given on.
type GateChanges struct {
	Changed []GateSection `json:"changed"`
	Same    []string      `json:"same"`
	Gone    []string      `json:"gone"`
}

type GateSection struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Approved says who said yes to the design of a run, "person" or "reel".
type Approved struct {
	By string `json:"by"`
	At string `json:"at"`
}

// loadApproved is the yes that stands, nil while there is none. A run that waits at its gate has none.
func loadApproved(tx nodes.Tx, run nodes.Run) (*Approved, error) {
	if !run.Route.Gated() || run.Status == nodes.RunWaiting && run.Need == nodes.NeedGate {
		return nil, nil
	}
	g, err := nodes.GateOf(tx, run.ID)
	d, yes := g.Yes()
	if err != nil || !yes {
		return nil, err
	}
	by := "reel"
	if d.By == journal.Person {
		by = "person"
	}
	return &Approved{By: by, At: d.At.UTC().Format("2006-01-02T15:04:05Z07:00")}, nil
}

// withDesign reads what stands at the gate. What cannot be read is said in its place and has no
// digest, so it cannot be approved.
func (h *Handler) withDesign(ctx context.Context, w *Waiting) *Waiting {
	gate, err := h.readGate(ctx, w.gate)
	if err != nil {
		h.Log.Warn("the documents at the gate of a run cannot be read", "digest", w.gate.Design.Digest, "error", err)
		what, its := "design", "its file was"
		if w.gate.Alternatives.ID != "" {
			what, its = "documents", "a file of theirs was"
		}
		w.Error = "The " + what + " cannot be read: " + its + " changed on disk or cannot be opened."
		if errors.Is(err, fs.ErrNotExist) {
			w.Error = "The " + what + " cannot be read: " + its + " removed outside Reel."
		}
		return w
	}
	w.Gate = gate
	return w
}

// readGate reads one record of what is shown and takes every document from it, so that the page
// shows exactly what its digest names.
func (h *Handler) readGate(ctx context.Context, g nodes.Gate) (*DesignGate, error) {
	text, err := g.Text(ctx, h.Content)
	if err != nil {
		return nil, err
	}
	// The questions are the design's own: the report of its check stands after them.
	design, err := h.Content.Get(ctx, g.Design.Digest)
	if err != nil {
		return nil, err
	}
	said, err := artifacts.ParseDesign(design)
	if err != nil {
		return nil, err
	}
	out := &DesignGate{Digest: artifacts.Digest(text), Documents: []GateDocument{}, Questions: []GateQuestion{}}
	for _, q := range said.Questions {
		out.Questions = append(out.Questions, GateQuestion{Text: q.Text, Context: q.Context, Options: append([]string{}, q.Options...), Recommended: q.Recommended})
	}
	var answered []byte
	if g.Answered != "" {
		if answered, err = h.Content.Get(ctx, g.Answered); err != nil {
			return nil, err
		}
	}
	shown, before := artifacts.DecodeGate(text), artifacts.DecodeGate(answered)
	add := func(kind artifacts.Kind, by artifacts.Envelope, now, was []byte) {
		d := GateDocument{Kind: string(kind), Node: by.Producer.Node, Text: string(now)}
		if g.Answered != "" {
			d.Changes = compared(was, now)
		}
		out.Documents = append(out.Documents, d)
	}
	if len(shown.Alternatives) > 0 {
		add(artifacts.Specification, g.Specification, shown.Specification, before.Specification)
		add(artifacts.Alternatives, g.Alternatives, shown.Alternatives, before.Alternatives)
	}
	add(artifacts.Design, g.Design, shown.Design, before.Design)
	return out, nil
}

func compared(before, now []byte) *GateChanges {
	changed, same, gone := artifacts.CompareSections(before, now)
	out := &GateChanges{Changed: []GateSection{}, Same: titles(same), Gone: titles(gone)}
	for _, s := range changed {
		out.Changed = append(out.Changed, GateSection{Title: s.Title, Text: s.Text})
	}
	return out
}

// titles names the part before the first heading, which has none.
func titles(list []string) []string {
	out := []string{}
	for _, title := range list {
		if title == "" {
			title = "the opening"
		}
		out = append(out, title)
	}
	return out
}

type approveForm struct {
	Named
	Digest string `json:"digest"`
}

// Approve is a person's yes to the texts as they were shown.
func (h *Handler) Approve(r *web.Request) *web.Response {
	form, err := r.Bind[approveForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		if err := h.lifts(ctx, run); err != nil {
			return err
		}
		return h.Engine.ApproveDesign(ctx, run, form.Digest)
	})
}

type designAnswerForm struct {
	Named
	Digest  string `json:"digest"`
	Choices []struct {
		ID     string `json:"id"`
		Choice string `json:"choice"`
	} `json:"choices"`
	Remark string `json:"remark"`
	// About names the document the remark is on, the design when it is empty.
	About string `json:"about"`
	// Draft names the agreement of a conversation that the remark carries, "" for none.
	Draft string `json:"draft"`
	// Cause is why the gate is sent back, one of nodes.BackCause.
	Cause string `json:"cause"`
}

// DesignAnswer sends a gate back with choices for the design's questions and a remark on one of its
// documents.
func (h *Handler) DesignAnswer(r *web.Request) *web.Response {
	form, err := r.Bind[designAnswerForm]()
	if err != nil {
		return web.Fail(err)
	}
	list := make([]artifacts.Answer, len(form.Choices))
	for i, c := range form.Choices {
		switch {
		case strings.TrimSpace(c.Choice) == "":
			return web.Invalid("action", "Give every question an answer.")
		case utf8.RuneCountInString(c.Choice) > answerLimit:
			return web.Invalid("action", "Shorten each answer to 4000 characters.")
		}
		list[i] = artifacts.Answer{ID: c.ID, Choice: c.Choice}
	}
	switch {
	case len(list) == 0 && strings.TrimSpace(form.Remark) == "":
		return web.Invalid("action", "Change a choice or write a remark: there is nothing to send back.")
	case utf8.RuneCountInString(form.Remark) > answerLimit:
		return web.Invalid("action", "Shorten the remark to 4000 characters.")
	}
	if form.Cause == "" {
		return web.Invalid("action", noCause)
	}
	var about []artifacts.Kind
	switch kind := artifacts.Kind(form.About); kind {
	case "":
	case artifacts.Specification, artifacts.Alternatives, artifacts.Design:
		about = []artifacts.Kind{kind}
	default:
		return web.Invalid("action", "A remark is on the specification, the alternatives or the design.")
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		if err := h.lifts(ctx, run); err != nil {
			return err
		}
		return h.Engine.AnswerDraft(ctx, run, form.Digest, form.Draft, nodes.BackCause(form.Cause), list, form.Remark, about...)
	})
}
