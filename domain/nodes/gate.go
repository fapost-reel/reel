package nodes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
)

// The gate of a design (Jig's human gate). Nothing on a gated route is changed before a yes to the
// text that was shown. The yes is a decision of the run with the digest of that text, so where the
// gate stands is read from the decisions and the artifacts and is kept nowhere else.

const (
	gateDecision  = "gate"
	checkDecision = "design_check"
	gateApproved  = "approved"
	gateAnswered  = "answered"

	gateOpened     = "gate.opened"
	gateWritten    = "task.gate_written"
	gateNotWritten = "task.gate_not_written"
)

// Gate is what a run has at its design gate.
type Gate struct {
	// Design is the last design of the run, zero while there is none.
	Design artifacts.Envelope
	// Report is the digest of the report of its check, "" when there is none, and Unread why the
	// design was not read by a second agent.
	Report, Unread string
	// Last is the last decision at the gate, zero while there is none.
	Last Decision
	// Answered is the digest of the text the last answer was given on, or "".
	Answered string
}

// GateStanding is where the gate stands for a text.
type GateStanding string

const (
	GateNone     GateStanding = "none"
	GateWaiting  GateStanding = "waiting"
	GateAnswered GateStanding = "answered"
	GateApproved GateStanding = "approved"
	// GateChanged is a yes to another text than the present one.
	GateChanged GateStanding = "changed"
)

// GateOf reads the gate of a run.
func GateOf(tx Tx, run string) (g Gate, err error) {
	c := &change{Tx: tx}
	list, err := c.Nodes(run)
	if err != nil {
		return g, err
	}
	for _, n := range list {
		if n.Output == "" {
			continue
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return g, err
		}
		switch a.Kind {
		case artifacts.Design:
			g.Design = a
		case artifacts.PlanCheck:
			// A project's route may check a plan too: only a check of a design is shown.
			of, err := c.inputsOf(n, artifacts.Design)
			if err != nil {
				return g, err
			}
			if len(of) > 0 {
				g.Report = a.Digest
			}
		}
	}
	if g.Design.ID != "" && g.Report == "" {
		events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{planUnchecked}})
		if err != nil {
			return g, err
		}
		for _, ev := range events {
			g.Unread = ev.Reason
		}
		if g.Unread == "" {
			g.Unread = "no stage of the route was given it to check"
		}
	}
	said, err := tx.Decisions(run)
	for _, d := range said {
		if d.Kind != gateDecision {
			continue
		}
		g.Last = d
		if d.Choice == gateAnswered {
			g.Answered = decided(d)
		}
	}
	return g, err
}

// decided is the digest of the text a decision at the gate was made on; what was said follows it.
func decided(d Decision) string {
	digest, _, _ := strings.Cut(d.Reason, " ")
	return digest
}

// Text is what is shown at the gate, nil while there is no design. Its digest names it.
func (g Gate) Text(ctx context.Context, content Content) ([]byte, error) {
	if g.Design.ID == "" {
		return nil, nil
	}
	design, err := content.Get(ctx, g.Design.Digest)
	if err != nil {
		return nil, err
	}
	var report []byte
	if g.Report != "" {
		if report, err = content.Get(ctx, g.Report); err != nil {
			return nil, err
		}
	}
	return artifacts.GateText(design, report, g.Unread), nil
}

// Yes is the yes that stands for the design the run has now, if there is one.
func (g Gate) Yes() (Decision, bool) {
	return g.Last, g.Last.Choice == gateApproved && !g.Design.CreatedAt.After(g.Last.At)
}

// Standing is where the gate stands for the text of that digest.
func (g Gate) Standing(digest string) GateStanding {
	switch {
	case g.Design.ID == "":
		return GateNone
	case g.Last.Choice == gateApproved && decided(g.Last) == digest:
		return GateApproved
	case g.Last.Choice == gateApproved:
		return GateChanged
	case g.Last.Choice == gateAnswered && decided(g.Last) == digest:
		return GateAnswered
	}
	return GateWaiting
}

// gate is the gate of a run with the text that stands there now.
func (c *change) gate(r *Run) (g Gate, text []byte, digest string, err error) {
	if g, err = GateOf(c.Tx, r.ID); err != nil {
		return g, nil, "", err
	}
	if g.Design.ID == "" {
		return g, nil, "", fmt.Errorf("%w: the run has no design", ErrRefused)
	}
	text, err = g.Text(c.ctx, c.content)
	return g, text, artifacts.Digest(text), err
}

// approved reports whether the run has a yes to the present text of its design.
func (c *change) approved(r *Run) (bool, error) {
	g, err := GateOf(c.Tx, r.ID)
	if err != nil || g.Design.ID == "" {
		return false, err
	}
	text, err := g.Text(c.ctx, c.content)
	return g.Standing(artifacts.Digest(text)) == GateApproved, err
}

// next enters the stage that comes after n, unless that stage writes a change whose design nobody
// said yes to: then the gate is opened.
func (e *Engine) next(c *change, r *Run, n *Node, stage process.Stage, before string) error {
	if !r.Route.Gated() || stage.Output != artifacts.Change {
		return c.enter(r, stage, before)
	}
	yes, err := c.approved(r)
	if err != nil {
		return err
	}
	if yes {
		return c.enter(r, stage, before)
	}
	_, text, digest, err := c.gate(r)
	if err != nil {
		return err
	}
	// Kept under its digest, so that a decision can always be read with what it was given on.
	if _, err := c.content.Put(c.ctx, text); err != nil {
		return err
	}
	if err := c.event(nodeScope(r, n), gateOpened, digest); err != nil {
		return err
	}
	c.gated = append(c.gated, r.ID)
	_, err = e.settle(c, r, n, Situation{Need: NeedGate}, pending{})
	return err
}

// decideGate writes a decision at the gate and marks the task's files to be brought to it.
func (c *change) decideGate(r *Run, n *Node, choice, digest, said string) error {
	reason := digest
	if said != "" {
		reason += " " + said
	}
	c.gated = append(c.gated, r.ID)
	return c.decide(Decision{Scope: nodeScope(r, n), Kind: gateDecision, Question: "Is the design approved as it is shown?", Options: []string{gateApproved, gateAnswered}, Choice: choice, Reason: reason})
}

// selfApprove is Reel's yes of a run without stops: every recommendation is taken, and it and each
// rejected finding of the check are written down.
func (e *Engine) selfApprove(c *change, r *Run, n *Node) error {
	g, _, digest, err := c.gate(r)
	if err != nil {
		return err
	}
	design, err := c.content.Get(c.ctx, g.Design.Digest)
	if err != nil {
		return err
	}
	said, err := artifacts.ParseDesign(design)
	if err != nil {
		return err
	}
	var rejected []artifacts.CheckLine
	for _, line := range said.Settled {
		if line.Rejected {
			rejected = append(rejected, line)
		}
	}
	why := counted(len(said.Questions), "recommendation") + " taken, " + counted(len(rejected), "finding") + " of its check rejected"
	if err := c.decideGate(r, n, gateApproved, digest, why); err != nil {
		return err
	}
	for _, q := range said.Questions {
		if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: "answer", Question: q.Text, Options: q.Options, Choice: q.Recommended, Reason: "recommended"}); err != nil {
			return err
		}
	}
	for _, line := range rejected {
		question := fmt.Sprintf("Finding %d of the design check: change the design for it?", line.N)
		if err := c.decide(Decision{Scope: nodeScope(r, n), Kind: checkDecision, Question: question, Options: []string{"changed", "rejected"}, Choice: "rejected", Reason: line.Reason}); err != nil {
			return err
		}
	}
	return e.advance(c, r, n)
}

func counted(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}

// atGate loads a run that waits at its gate, and refuses any other text than the one there.
func (c *change) atGate(run, digest string) (r Run, n Node, g Gate, err error) {
	if r, n, err = c.waiting(run, NeedGate); err != nil {
		return
	}
	g, _, present, err := c.gate(&r)
	if err == nil && digest != present {
		err = fmt.Errorf("%w: the design has changed since it was shown", ErrRefused)
	}
	return r, n, g, err
}

// ApproveDesign is a person's yes to the text of that digest, which takes every recommendation.
func (e *Engine) ApproveDesign(ctx context.Context, run, digest string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, _, err := c.atGate(run, digest)
		if err != nil {
			return err
		}
		if err := c.decideGate(&r, &n, gateApproved, digest, ""); err != nil {
			return err
		}
		return e.advance(c, &r, &n)
	})
}

// AnswerDesign is a person's answer to the text of that digest: a choice for some of its questions,
// named by their text, and a remark on the whole design. It is never a yes: the design is written
// again with the answer beside, and waits at the gate again.
func (e *Engine) AnswerDesign(ctx context.Context, run, digest string, choices []artifacts.Answer, remark string) error {
	list := slices.Clone(choices)
	var words []string
	for _, a := range choices {
		if a.ID == artifacts.Remark {
			return fmt.Errorf("%w: no question is named %s", ErrRefused, artifacts.Remark)
		}
		words = append(words, a.ID+": "+a.Choice)
	}
	if strings.TrimSpace(remark) != "" {
		list = append(list, artifacts.Answer{ID: artifacts.Remark, Choice: remark})
		words = append(words, remark)
	}
	said := oneLine(strings.Join(words, "; "))
	if kinds := artifacts.FindSecrets([]byte(strings.Join(words, "\n"))); len(kinds) > 0 {
		return fmt.Errorf("%w: the answer holds what looks like a secret (%s): take it out", ErrRefused, strings.Join(kinds, ", "))
	}
	a, err := e.keepAnswers(ctx, list)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, g, err := c.atGate(run, digest)
		if err != nil {
			return err
		}
		design, err := c.content.Get(c.ctx, g.Design.Digest)
		if err != nil {
			return err
		}
		asked, err := artifacts.ParseDesign(design)
		if err != nil {
			return err
		}
		for _, choice := range choices {
			if !slices.ContainsFunc(asked.Questions, func(q artifacts.GateQuestion) bool { return q.Text == choice.ID }) {
				return fmt.Errorf("%w: the design has no question %q", ErrRefused, choice.ID)
			}
		}
		if err := c.decideGate(&r, &n, gateAnswered, digest, said); err != nil {
			return err
		}
		id, err := c.publish(nodeScope(&r, &n), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{g.Design.ID}, a.digest, a.size)
		if err != nil {
			return err
		}
		// The new design is written from what the last one was, with that one for the earlier.
		wrote, err := c.Node(g.Design.Producer.Node)
		if err != nil {
			return err
		}
		var inputs []string
		for _, input := range wrote.Inputs {
			in, err := c.Artifact(input)
			if err != nil {
				return err
			}
			if in.Kind != artifacts.Design {
				inputs = append(inputs, input)
			}
		}
		stage, _ := r.Route.Stage(wrote.Stage)
		if err := c.newNode(&r, stage, append(inputs, g.Design.ID, id), n.ID); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}

// writeGate brings Jig's files of the task to what the run has at its gate. The decision is Reel's
// record and stands whatever the files say, so a file that cannot be written is said in the journal
// and nothing fails. It may be repeated, and a recovery repeats it.
func (e *Engine) writeGate(ctx context.Context, run string) error {
	var r Run
	var p Project
	var g Gate
	var shown []string
	var text string
	var said []Decision
	err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		if p, err = tx.Project(r.Project); err != nil {
			return err
		}
		if g, err = GateOf(tx, run); err != nil {
			return err
		}
		if said, err = tx.Decisions(run); err != nil {
			return err
		}
		runs, err := tx.Runs(RunFilter{Project: r.Project, Task: r.Task})
		if err != nil {
			return err
		}
		for _, x := range runs {
			events, err := tx.RunEvents(EventFilter{Run: x.ID, Types: []string{gateOpened}})
			if err != nil {
				return err
			}
			for _, ev := range events {
				shown = append(shown, ev.Reason)
				if x.ID == run {
					text = ev.Reason
				}
			}
		}
		return nil
	})
	if err != nil || text == "" {
		return err
	}
	// Contents that are gone from the disk are such a file too.
	record, err := e.gateRecord(ctx, g, text, said)
	if err == nil {
		var files TaskFiles
		if files, err = e.Tasks.Read(p.Path, r.Task); err == nil {
			record.Shown, record.StateDigest = shown, files.StateDigest
			err = e.Tasks.SetGate(p.Path, r.Task, record)
		}
	}
	kind, reason := gateWritten, text
	if err != nil {
		kind, reason = gateNotWritten, err.Error()
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.event(runScope(&r), kind, reason)
	})
}

// gateRecord is what Jig's files are to say of a gate: the text of that digest, each answer with the
// text it was given on, and the last word.
func (e *Engine) gateRecord(ctx context.Context, g Gate, text string, said []Decision) (record GateRecord, err error) {
	if record.Text, err = e.Content.Get(ctx, text); err != nil {
		return record, err
	}
	for _, d := range said {
		if d.Kind != gateDecision || d.Choice != gateAnswered {
			continue
		}
		digest, words, _ := strings.Cut(d.Reason, " ")
		on, err := e.Content.Get(ctx, digest)
		if err != nil {
			return record, err
		}
		record.Answers = append(record.Answers, GateAnswer{At: d.At, Design: on, Words: words})
	}
	if g.Last.Kind == "" {
		return record, nil
	}
	by := "agent"
	if g.Last.By == journal.Person {
		by = "human"
	}
	on, err := e.Content.Get(ctx, decided(g.Last))
	record.Decision = &GateDecision{State: g.Last.Choice, By: by, Design: on}
	return record, err
}

// writeGates repeats the writing for every unfinished run whose last word at its gate has no event
// that says how the writing went.
func (e *Engine) writeGates(ctx context.Context) error {
	var unwritten []string
	if err := e.Store.Read(ctx, func(tx Tx) error {
		for _, status := range []RunStatus{RunRunning, RunWaiting, RunReady} {
			runs, err := tx.Runs(RunFilter{Status: status})
			if err != nil {
				return err
			}
			for _, r := range runs {
				if !r.Route.Gated() {
					continue
				}
				last, err := tx.RunEvents(EventFilter{Run: r.ID, Types: []string{gateOpened, "decision." + gateDecision, gateWritten, gateNotWritten}, Limit: 1})
				if err != nil {
					return err
				}
				if len(last) > 0 && last[0].Type != gateWritten && last[0].Type != gateNotWritten {
					unwritten = append(unwritten, r.ID)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, run := range unwritten {
		if err := e.writeGate(ctx, run); err != nil {
			return err
		}
	}
	return nil
}
