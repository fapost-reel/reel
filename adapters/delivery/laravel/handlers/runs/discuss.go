package runs

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Talks is what the page of a run asks of the conversations about steps; lead.Leader does.
type Talks interface {
	// CanDiscuss says why no terminal can be opened about the step, "" when one can.
	CanDiscuss(ctx context.Context, run, node string) string
	// EndTalk is the person's "End the conversation"; it fails when the run has to stay held.
	EndTalk(ctx context.Context, run, name string) error
	// TalkNote is what the person is to be told about the last conversation of a run.
	TalkNote(run string) string
	// Continues says whether a conversation about the task goes on from an earlier one, and Adopt
	// gives a created task what was said in the dialog that made it.
	Continues(ctx context.Context, project, task string) bool
	Adopt(ctx context.Context, project, task, talk string)
}

// Talk is what stands of the conversations about a run, null before the first.
type Talk struct {
	// Name, Node, Stage, Started, Ended and How are of the last one. How is "" while it goes on.
	Name    string `json:"name"`
	Node    string `json:"node"`
	Stage   string `json:"stage"`
	Live    bool   `json:"live"`
	Started string `json:"started"`
	Ended   string `json:"ended"`
	How     string `json:"how"`
	// Holds says that the run waits on it, Before which stage does not begin meanwhile.
	Holds  bool       `json:"holds"`
	Before string     `json:"before"`
	Note   string     `json:"note"`
	Draft  *TalkDraft `json:"draft"`
}

// TalkDraft is the agreement that waits for the person.
type TalkDraft struct {
	Digest string `json:"digest"`
	Text   string `json:"text"`
	Node   string `json:"node"`
	Stage  string `json:"stage"`
	// Accepted are the criteria the person accepted which confirming it may take back.
	Accepted []TalkAccepted `json:"accepted"`
}

// TalkAccepted is one of them. Named says that the text names it, so the page ticks it beforehand.
type TalkAccepted struct {
	What  string `json:"what"`
	Words string `json:"words"`
	Named bool   `json:"named"`
}

// Discuss is what can be done about talking of a step, and what was.
type Discuss struct {
	// No says why no terminal can be opened, Ask why the stage cannot be run again, so that it is only
	// asked about; "" when it can.
	No  string `json:"no"`
	Ask string `json:"ask"`
	// Stops says that the attempt under way is stopped first, Then which stages run again after it.
	Stops     bool     `json:"stops"`
	Then      []string `json:"then"`
	Continues bool     `json:"continues"`
	// Cost is what the conversations about the step are known to have cost in USD, apart from the
	// run's own sums; null when none is known.
	Cost  *float64 `json:"cost"`
	Talks int      `json:"talks"`
}

// loadTalk reads the conversations about a run. Whether one is alive, its note and the draft's text
// are not the database's, and are added after the snapshot.
func loadTalk(tx nodes.Tx, run nodes.Run, l loaded) (*Talk, error) {
	t, err := nodes.TalkOf(tx, run.ID)
	if err != nil || t.Name == "" && t.Draft == "" {
		return nil, err
	}
	stamp := func(at time.Time) string {
		if at.IsZero() {
			return ""
		}
		return at.UTC().Format(time.RFC3339)
	}
	stage := func(node string) string {
		i := slices.IndexFunc(l.nodes, func(n nodes.Node) bool { return n.ID == node })
		if i < 0 {
			return ""
		}
		return l.nodes[i].Stage
	}
	out := &Talk{Name: t.Name, Node: t.Node, Stage: stage(t.Node), Started: stamp(t.Started), Ended: stamp(t.Ended),
		How: string(t.End), Holds: t.Holds}
	if t.Draft != "" {
		out.Draft = &TalkDraft{Digest: t.Draft, Node: t.DraftNode, Stage: stage(t.DraftNode), Accepted: []TalkAccepted{}}
		if i := slices.IndexFunc(l.nodes, func(n nodes.Node) bool { return n.ID == t.DraftNode }); i >= 0 {
			pressed, err := nodes.Revocable(tx, run, l.nodes[i])
			if err != nil {
				return nil, err
			}
			for _, p := range pressed {
				out.Draft.Accepted = append(out.Draft.Accepted, TalkAccepted{What: p.What, Words: p.Words})
			}
		}
	}
	if run.Status.Finished() || len(l.nodes) == 0 {
		return out, nil
	}
	last := l.nodes[len(l.nodes)-1]
	switch _, at := run.Route.Stage(last.Stage); {
	// One that has not begun, or is between two attempts, is what does not begin.
	case !l.working && !last.Status.Finished():
		out.Before = last.Stage
	case at >= 0 && at+1 < len(run.Route.Stages):
		out.Before = run.Route.Stages[at+1].Name
	}
	return out, nil
}

// talksOf counts the conversations about a step and what is known of their cost.
func talksOf(tx nodes.Tx, l loaded, node string) (*Discuss, error) {
	events, err := tx.RunEvents(nodes.EventFilter{Run: l.ID, Types: []string{"talk.started"}})
	if err != nil {
		return nil, err
	}
	out := &Discuss{Then: []string{}}
	names := map[string]bool{}
	for _, e := range events {
		if e.Node == node {
			names[e.Reason] = true
			out.Talks++
		}
	}
	for _, o := range l.observations {
		if o.Metric == "cost" && o.Value != nil && names[o.Attempt] {
			if out.Cost == nil {
				out.Cost = new(float64)
			}
			*out.Cost += *o.Value
		}
	}
	return out, nil
}

// withTalk adds what the database does not say of a run's conversations.
func (h *Handler) withTalk(ctx context.Context, run string, t *Talk) *Talk {
	if t == nil {
		return nil
	}
	t.Live = h.Engine.Talking != nil && h.Engine.Talking(run)
	switch {
	case t.Live:
		t.How = ""
	// One whose end is not written yet, or never was, is over all the same.
	case t.How == "":
		t.How = string(nodes.TalkBroke)
	// The page tells it by the run that is held after an end.
	case t.How == string(nodes.TalkHeld):
		t.How = string(nodes.TalkDone)
	}
	if !t.Live && !t.Holds {
		t.Before = ""
	}
	if h.Talks != nil {
		t.Note = h.Talks.TalkNote(run)
	}
	if t.Draft != nil {
		content, err := h.Content.Get(ctx, t.Draft.Digest)
		if err != nil || !utf8.Valid(content) {
			h.Log.Warn("an agreement cannot be read", "run", run, "digest", t.Draft.Digest, "error", err)
			t.Note = "The agreement cannot be read: its file was changed or removed outside Reel. Drop it, then discuss again."
		} else {
			t.Draft.Text = string(content)
			for i, a := range t.Draft.Accepted {
				t.Draft.Accepted[i].Named = artifacts.Mentions(t.Draft.Text, a.What)
			}
		}
	}
	return t
}

// withDiscuss says of the node shown whether it can be talked about and what that may lead to.
func (h *Handler) withDiscuss(ctx context.Context, project, run, task string, n *Node) *Node {
	if n == nil || n.Discuss == nil {
		return n
	}
	d := n.Discuss
	switch {
	case h.Talks == nil:
		d.No = h.noMachine()
	case h.Full != nil && h.Full() != "":
		d.No = h.Full()
	default:
		d.No = h.Talks.CanDiscuss(ctx, run, n.ID)
	}
	if h.Talks != nil {
		d.Continues = h.Talks.Continues(ctx, project, task)
	}
	redo, err := h.Engine.Redo(ctx, run, n.ID)
	if err != nil {
		h.Log.Warn("whether a step can be run again cannot be read", "run", run, "node", n.ID, "error", err)
		d.Ask = "Reel cannot tell whether this stage can be run again. Load the page again."
		return n
	}
	d.Stops, d.Then = redo.Stops, append(d.Then, redo.Then...)
	if redo.Why != "" {
		first, size := utf8.DecodeRuneInString(redo.Why)
		d.Ask = string(unicode.ToUpper(first)) + strings.TrimSuffix(redo.Why[size:], ".") + "."
	}
	return n
}

// ofProject fails for a run that is not of the project of the address.
func (h *Handler) ofProject(r *web.Request) error {
	return h.Store.Read(r, func(tx nodes.Tx) error {
		run, err := tx.Run(r.PathValue("run"))
		if err == nil && run.Project != r.PathValue("project") {
			err = nodes.ErrNotFound
		}
		return err
	})
}

// EndTalk is "End the conversation". It is no action of a stop: nothing is named but the
// conversation, and the agent is waited for without holding up other actions.
func (h *Handler) EndTalk(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		Talk string `json:"talk"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if err := h.ofProject(r); err != nil {
		return frame.Fail(err)
	}
	if h.Talks == nil {
		return web.Back()
	}
	switch err := h.Talks.EndTalk(context.WithoutCancel(r), r.PathValue("run"), form.Talk); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}

// lifts asks, before an action that ends the hold of a conversation, whether the checkout of a manual
// run still stands where the run began.
func (h *Handler) lifts(ctx context.Context, run string) error {
	var t nodes.Talk
	if err := h.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		t, err = nodes.TalkOf(tx, run)
		return err
	}); err != nil || !t.Holds {
		return err
	}
	return h.Acts.Stands(ctx, run)
}

type draftForm struct {
	Draft string `json:"draft"`
	Text  string `json:"text"`
	// TakeBack stays nil where the page sent none, which the core refuses beside a standing press.
	TakeBack []string `json:"take_back"`
}

func (h *Handler) onDraft(r *web.Request, do func(context.Context, string, draftForm) error) *web.Response {
	form, err := r.Bind[draftForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error { return do(ctx, run, form) })
}

// ConfirmTalk is the person's yes to the agreement as they left it: its stage runs again.
func (h *Handler) ConfirmTalk(r *web.Request) *web.Response {
	return h.onDraft(r, func(ctx context.Context, run string, form draftForm) error {
		// It may move a run that waits for anything else, too.
		if err := h.Acts.Stands(ctx, run); err != nil {
			return err
		}
		return h.Engine.ConfirmAgreement(ctx, run, form.Draft, form.Text, form.TakeBack)
	})
}

// DropTalk says that the agreement is not to be followed.
func (h *Handler) DropTalk(r *web.Request) *web.Response {
	return h.onDraft(r, func(ctx context.Context, run string, form draftForm) error {
		if err := h.lifts(ctx, run); err != nil {
			return err
		}
		return h.Engine.DropAgreement(ctx, run, form.Draft)
	})
}

// LeaveTalk is "Go on" after a conversation.
func (h *Handler) LeaveTalk(r *web.Request) *web.Response {
	return h.onDraft(r, func(ctx context.Context, run string, _ draftForm) error {
		if err := h.lifts(ctx, run); err != nil {
			return err
		}
		return h.Engine.LeaveTalk(ctx, run)
	})
}
