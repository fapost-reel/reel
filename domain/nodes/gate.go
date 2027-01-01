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
// text that was shown. At T4 that is the specification, the alternatives and the design together.
// The yes is a decision of the run with the digest of that record, so where the gate stands is read
// from the decisions and the artifacts and is kept nowhere else.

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
	// Specification and Alternatives are shown with it in a run of T4 that laid out alternatives,
	// and are zero in any other.
	Specification, Alternatives artifacts.Envelope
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
	r, err := tx.Run(run)
	if err != nil {
		return g, err
	}
	// What a continued run was said yes to and showed at its gate, the one that continues it has.
	runs, err := continued(tx, r)
	if err != nil {
		return g, err
	}
	var spec, laid artifacts.Envelope
	var list []Node
	for _, of := range runs {
		made, err := c.Nodes(of.ID)
		if err != nil {
			return g, err
		}
		list = append(list, made...)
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
		case artifacts.Specification:
			spec = a
		case artifacts.Alternatives:
			laid = a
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
	// Only what the run made itself: one begun before there were alternatives shows its design.
	if r.Class == process.T4 && spec.ID != "" && laid.ID != "" {
		g.Specification, g.Alternatives = spec, laid
	}
	if g.Design.ID != "" && g.Report == "" {
		for _, of := range runs {
			events, err := tx.RunEvents(EventFilter{Run: of.ID, Types: []string{planUnchecked}})
			if err != nil {
				return g, err
			}
			for _, ev := range events {
				g.Unread = ev.Reason
			}
		}
		if g.Unread == "" {
			g.Unread = "no stage of the route was given it to check"
		}
	}
	for _, of := range runs {
		said, err := tx.Decisions(of.ID)
		if err != nil {
			return g, err
		}
		for _, d := range said {
			if d.Kind != gateDecision {
				continue
			}
			g.Last = d
			if d.Choice == gateAnswered {
				g.Answered = decided(d)
			}
		}
	}
	return g, nil
}

// decided is the digest of the text a decision at the gate was made on; what was said follows it.
func decided(d Decision) string {
	digest, _, _ := strings.Cut(d.Reason, " ")
	return digest
}

// Text is the record of what is shown at the gate, nil while there is no design. Its digest is what
// a yes names.
func (g Gate) Text(ctx context.Context, content Content) ([]byte, error) {
	if g.Design.ID == "" {
		return nil, nil
	}
	texts, err := g.Texts(ctx, content)
	if err != nil {
		return nil, err
	}
	return texts.Encode(), nil
}

// Texts are the documents shown at the gate: the design with the report of its check and, at T4,
// the specification and the alternatives. All are empty while there is no design.
func (g Gate) Texts(ctx context.Context, content Content) (t artifacts.GateTexts, err error) {
	if g.Design.ID == "" {
		return t, nil
	}
	design, err := content.Get(ctx, g.Design.Digest)
	if err != nil {
		return t, err
	}
	var report []byte
	if g.Report != "" {
		if report, err = content.Get(ctx, g.Report); err != nil {
			return t, err
		}
	}
	t.Design = artifacts.GateText(design, report, g.Unread)
	if g.Alternatives.ID == "" {
		return t, nil
	}
	if t.Specification, err = content.Get(ctx, g.Specification.Digest); err != nil {
		return t, err
	}
	t.Alternatives, err = content.Get(ctx, g.Alternatives.Digest)
	return t, err
}

// Yes is the yes that stands for the documents the run has now, if there is one.
func (g Gate) Yes() (Decision, bool) {
	newer := func(a artifacts.Envelope) bool { return a.CreatedAt.After(g.Last.At) }
	return g.Last, g.Last.Choice == gateApproved && !newer(g.Design) && !newer(g.Specification) && !newer(g.Alternatives)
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
func (c *change) decideGate(r *Run, n *Node, g Gate, choice, digest, said string) error {
	reason := digest
	if said != "" {
		reason += " " + said
	}
	c.gated = append(c.gated, r.ID)
	question := "Is the design approved as it is shown?"
	if g.Alternatives.ID != "" {
		question = "Are the specification, the alternatives and the design approved as they are shown?"
	}
	return c.decide(Decision{Scope: nodeScope(r, n), Kind: gateDecision, Question: question, Options: []string{gateApproved, gateAnswered}, Choice: choice, Reason: reason})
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
	if err := c.decideGate(r, n, g, gateApproved, digest, why); err != nil {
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
		changed := "the design has changed since it was shown"
		if g.Alternatives.ID != "" {
			changed = "the documents have changed since they were shown"
		}
		err = fmt.Errorf("%w: %s", ErrRefused, changed)
	}
	return r, n, g, err
}

// ApproveDesign is a person's yes to the text of that digest, which takes every recommendation.
func (e *Engine) ApproveDesign(ctx context.Context, run, digest string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, g, err := c.atGate(run, digest)
		if err != nil {
			return err
		}
		if err := c.decideGate(&r, &n, g, gateApproved, digest, ""); err != nil {
			return err
		}
		// A yes is to the text as it stands, so what was drafted beside it is dropped.
		t, err := TalkOf(c, run)
		if err != nil {
			return err
		}
		if t.Draft != "" {
			if err := c.settleDraft(&r, t, agreementDropped, ""); err != nil {
				return err
			}
		}
		if !e.talking(run) {
			if err := c.lift(&r, "", false); err != nil {
				return err
			}
		}
		return e.advance(c, &r, &n)
	})
}

// AnswerDesign is a person's answer to the text of that digest: a choice for some of the design's
// questions, named by their text, and a remark. about names the document the remark is on, the
// design when none is given. It is never a yes: that document is written again with the answer
// beside, then those that stand on it, and the gate opens again.
func (e *Engine) AnswerDesign(ctx context.Context, run, digest string, choices []artifacts.Answer, remark string, about ...artifacts.Kind) error {
	return e.AnswerDraft(ctx, run, digest, "", "", choices, remark, about...)
}

// AnswerDraft is AnswerDesign where the remark carries the agreement of a conversation, named by the
// digest of its draft: the answer then confirms it. With "" a draft that waits is dropped, for the
// gate was answered without it. cause is why the gate is sent back, "" when none is named.
func (e *Engine) AnswerDraft(ctx context.Context, run, digest, draft string, cause BackCause, choices []artifacts.Answer, remark string, about ...artifacts.Kind) error {
	kind := artifacts.Design
	if len(about) == 1 {
		kind = about[0]
	}
	if len(about) > 1 || !slices.Contains([]artifacts.Kind{artifacts.Specification, artifacts.Alternatives, artifacts.Design}, kind) {
		return fmt.Errorf("%w: an answer is on the specification, the alternatives or the design", ErrRefused)
	}
	if err := cause.known(); err != nil {
		return err
	}
	list := slices.Clone(choices)
	var words []string
	for _, a := range choices {
		if a.ID == artifacts.Remark {
			return fmt.Errorf("%w: no question is named %s", ErrRefused, artifacts.Remark)
		}
		words = append(words, a.ID+": "+a.Choice)
	}
	said := artifacts.Answer{ID: artifacts.Remark, Choice: remark}
	if kind != artifacts.Design {
		if strings.TrimSpace(remark) == "" {
			return fmt.Errorf("%w: say what is to change in the %s", ErrRefused, kind)
		}
		// Each document written after it is given the same answer, so it says which one it is on.
		said.Reason = "said of the " + string(kind)
		remark = "On the " + string(kind) + ": " + remark
	}
	if strings.TrimSpace(remark) != "" {
		list = append(list, said)
		words = append(words, remark)
	}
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
		document := map[artifacts.Kind]artifacts.Envelope{
			artifacts.Specification: g.Specification, artifacts.Alternatives: g.Alternatives, artifacts.Design: g.Design,
		}[kind]
		if document.ID == "" {
			return fmt.Errorf("%w: the gate shows no %s", ErrRefused, kind)
		}
		if err := c.decideGate(&r, &n, g, gateAnswered, digest, oneLine(strings.Join(words, "; "))); err != nil {
			return err
		}
		if err := c.cause(&r, &n, cause); err != nil {
			return err
		}
		said, err := c.publish(nodeScope(&r, &n), artifacts.Answers, artifacts.Producer{Actor: c.by}, []string{g.Design.ID}, a.digest, a.size)
		if err != nil {
			return err
		}
		wrote, err := c.Node(document.Producer.Node)
		if err != nil {
			return err
		}
		t, err := TalkOf(c, run)
		if err != nil {
			return err
		}
		switch {
		case draft != "" && t.Draft != draft:
			return fmt.Errorf("%w: no agreement of that text waits", ErrRefused)
		case draft != "":
			// It is of the document that is written again, so the new node is given it here.
			t.DraftNode = wrote.ID
			err = c.settleDraft(&r, t, agreementConfirmed, said)
		case t.Draft != "":
			err = c.settleDraft(&r, t, agreementDropped, "")
		}
		if err != nil {
			return err
		}
		if !e.talking(run) {
			if err := c.lift(&r, "", false); err != nil {
				return err
			}
		}
		stage, _ := r.Route.Stage(wrote.Stage)
		inputs, err := c.again(&r, stage)
		if err != nil {
			return err
		}
		if err := c.newNode(&r, stage, inputs, n.ID); err != nil {
			return err
		}
		return c.goOn(&r)
	})
}

// again is what a stage is given when it writes its document of a gate once more: what its last
// node read, with the run's latest discovery, specification and alternatives in place of those, that document,
// and every answer given at the run's gate. None while the stage has written none in the run.
func (c *change) again(r *Run, stage process.Stage) ([]string, error) {
	list, err := c.Nodes(r.ID)
	if err != nil {
		return nil, err
	}
	var wrote Node
	var last artifacts.Envelope
	latest, designs := map[artifacts.Kind]string{}, map[string]bool{}
	for _, n := range list {
		if n.Output == "" {
			continue
		}
		a, err := c.Artifact(n.Output)
		if err != nil {
			return nil, err
		}
		switch a.Kind {
		case artifacts.Discovery, artifacts.Specification, artifacts.Alternatives:
			latest[a.Kind] = a.ID
		case artifacts.Design:
			designs[a.ID] = true
		}
		if n.Stage == stage.Name && a.Kind == stage.Output {
			wrote, last = n, a
		}
	}
	if last.ID == "" {
		return nil, nil
	}
	var inputs []string
	for _, id := range wrote.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return nil, err
		}
		if a.Kind == last.Kind {
			continue
		}
		if now, made := latest[a.Kind]; made {
			id = now
		}
		if !slices.Contains(inputs, id) {
			inputs = append(inputs, id)
		}
	}
	inputs = append(inputs, last.ID)
	answers, err := c.gateAnswers(r, designs)
	for _, id := range answers {
		if !slices.Contains(inputs, id) {
			inputs = append(inputs, id)
		}
	}
	return inputs, err
}

// gateAnswers are the answers given at a gate to one of the designs, the oldest first.
func (c *change) gateAnswers(r *Run, designs map[string]bool) (out []string, err error) {
	list, err := c.Artifacts(r.Project, r.Task)
	for _, a := range list {
		if a.Kind == artifacts.Answers && len(a.Inputs) > 0 && designs[a.Inputs[0]] {
			out = append(out, a.ID)
		}
	}
	return out, err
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
			record.Shown, record.StateDigest = e.shownFiles(ctx, shown), files.StateDigest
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

// gateFiles are the texts of a gate under Jig's names of their files.
func gateFiles(t artifacts.GateTexts) map[string][]byte {
	out := map[string][]byte{documentNames[artifacts.Design]: t.Design}
	if len(t.Alternatives) > 0 {
		out[documentNames[artifacts.Specification]], out[documentNames[artifacts.Alternatives]] = t.Specification, t.Alternatives
	}
	return out
}

// shownFiles are, by file, the digests of the texts in the records that were shown. A record that is
// gone counts as a design, which its own digest names, and holds no writing back.
func (e *Engine) shownFiles(ctx context.Context, records []string) map[string][]string {
	out := map[string][]string{}
	for _, record := range records {
		content, err := e.Content.Get(ctx, record)
		if err != nil {
			out[documentNames[artifacts.Design]] = append(out[documentNames[artifacts.Design]], record)
			continue
		}
		for name, text := range gateFiles(artifacts.DecodeGate(content)) {
			out[name] = append(out[name], artifacts.Digest(text))
		}
	}
	return out
}

// gateRecord is what Jig's files are to say of a gate: the text of that digest, each answer with the
// text it was given on, and the last word.
func (e *Engine) gateRecord(ctx context.Context, g Gate, text string, said []Decision) (record GateRecord, err error) {
	asFiles := func(digest string) (map[string][]byte, error) {
		content, err := e.Content.Get(ctx, digest)
		if err != nil {
			return nil, err
		}
		return gateFiles(artifacts.DecodeGate(content)), nil
	}
	if record.Texts, err = asFiles(text); err != nil {
		return record, err
	}
	for _, d := range said {
		if d.Kind != gateDecision || d.Choice != gateAnswered {
			continue
		}
		digest, words, _ := strings.Cut(d.Reason, " ")
		on, err := asFiles(digest)
		if err != nil {
			return record, err
		}
		record.Answers = append(record.Answers, GateAnswer{At: d.At, Texts: on, Words: words})
	}
	if g.Last.Kind == "" {
		return record, nil
	}
	by := "agent"
	if g.Last.By == journal.Person {
		by = "human"
	}
	on, err := asFiles(decided(g.Last))
	record.Decision = &GateDecision{State: g.Last.Choice, By: by, Texts: on}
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
