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

// DesignGate is the design a run waits with: the text a yes is given to, whole, and its digest.
type DesignGate struct {
	Digest    string         `json:"digest"`
	Text      string         `json:"text"`
	Questions []GateQuestion `json:"questions"`
	// Changes is null until the person has answered once.
	Changes *GateChanges `json:"changes"`
}

type GateQuestion struct {
	Text        string   `json:"text"`
	Context     string   `json:"context"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
}

// GateChanges is the text against the one the last answer was given on.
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
		h.Log.Warn("the design of a run cannot be read", "digest", w.gate.Design.Digest, "error", err)
		w.Error = "The design cannot be read: its file was changed on disk or cannot be opened."
		if errors.Is(err, fs.ErrNotExist) {
			w.Error = "The design cannot be read: its file was removed outside Reel."
		}
		return w
	}
	w.Gate = gate
	return w
}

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
	out := &DesignGate{Digest: artifacts.Digest(text), Text: string(text), Questions: []GateQuestion{}}
	for _, q := range said.Questions {
		out.Questions = append(out.Questions, GateQuestion{Text: q.Text, Context: q.Context, Options: append([]string{}, q.Options...), Recommended: q.Recommended})
	}
	if g.Answered == "" {
		return out, nil
	}
	before, err := h.Content.Get(ctx, g.Answered)
	if err != nil {
		return nil, err
	}
	changed, same, gone := artifacts.CompareSections(before, text)
	out.Changes = &GateChanges{Changed: []GateSection{}, Same: titles(same), Gone: titles(gone)}
	for _, s := range changed {
		out.Changes.Changed = append(out.Changes.Changed, GateSection{Title: s.Title, Text: s.Text})
	}
	return out, nil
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

// Approve is a person's yes to the design as it was shown.
func (h *Handler) Approve(r *web.Request) *web.Response {
	form, err := r.Bind[approveForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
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
}

// DesignAnswer sends a design back with choices for its questions and a remark on the whole of it.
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
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		return h.Engine.AnswerDesign(ctx, run, form.Digest, list, form.Remark)
	})
}
