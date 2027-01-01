package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// A person may talk with an agent about a step. The talk asks the run to wait, as a pause of its own
// that names it: the stage under way finishes and no other begins. Nothing said is ever written
// here; what a talk may leave is a draft of an agreement, which only the person turns into anything.
// Whether a talk is alive is the process's to say (Engine.Talking), not the journal's, so that an end
// which was never written locks nothing.

// TalkEnd says how a conversation ended.
type TalkEnd string

const (
	// TalkDone: the person ended it and nothing was agreed.
	TalkDone TalkEnd = "ended"
	// TalkDrafted: the agent wrote an agreement.
	TalkDrafted TalkEnd = "agreement"
	// TalkBroke: the page, the network, the agent, the daemon or the time limit cut it off.
	TalkBroke TalkEnd = "broken off"
	// TalkHeld: the person ended it, or its agent never started, and the run could not go on by itself.
	TalkHeld TalkEnd = "held"
	// TalkFailed: the agent never started.
	TalkFailed TalkEnd = "not started"
)

// The events of a conversation. The reason of each begins with its name.
const (
	talkStarted = "talk.started"
	talkDrafted = "talk.drafted"
	talkEnded   = "talk.ended"
)

// talkQuestion marks the pause of a conversation, whose reason is its name, apart from a person's.
const talkQuestion = "Hold the run while you talk about it?"

// agreementLimit is how long an agreed text may be, in characters: it is an outcome, not a talk.
const agreementLimit = 4000

// Talk is what stands of the conversations about a run.
type Talk struct {
	// Name, Node, Started, End and Ended are of the last one. End is "" while no end is written.
	Name, Node string
	Started    time.Time
	End        TalkEnd
	Ended      time.Time
	// Draft is the digest of the agreement that waits for the person, "" for none, and DraftNode the
	// step it was drafted about.
	Draft, DraftNode string
	// Holds says that a pause of a conversation stands.
	Holds bool
}

// OpenTalk is a conversation with no end written.
type OpenTalk struct {
	Run  Run
	Talk Talk
}

func talkPause(d Decision) bool {
	return d.Kind == pauseDecision && d.Choice == pauseDecision && d.Question == talkQuestion
}

// heldAs is what a run waits for at the pause that stands.
func heldAs(asked Decision) Need {
	if talkPause(asked) {
		return NeedDiscussed
	}
	return NeedPaused
}

func (c *change) askTalkPause(r *Run, n *Node, name string) error {
	return c.decide(Decision{Scope: nodeScope(r, n), Kind: pauseDecision, Question: talkQuestion,
		Options: []string{pauseDecision, resumeChoice}, Choice: pauseDecision, Reason: name})
}

func (e *Engine) talking(run string) bool { return e.Talking != nil && e.Talking(run) }

// talkHolds reports whether a run may not be replaced: somebody talks about it, or has a draft to
// decide.
func (e *Engine) talkHolds(tx Tx, run string) (bool, error) {
	if e.talking(run) {
		return true, nil
	}
	t, err := TalkOf(tx, run)
	return t.Draft != "", err
}

// TalkOf reads the last conversation about a run and the draft that waits.
func TalkOf(tx Tx, run string) (t Talk, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{talkStarted, talkDrafted, talkEnded, "decision." + agreementDecision}})
	if err != nil {
		return t, err
	}
	for _, ev := range events {
		name, rest, _ := strings.Cut(ev.Reason, " ")
		switch ev.Type {
		case talkStarted:
			t.Name, t.Node, t.Started, t.End, t.Ended = name, ev.Node, ev.OccurredAt, "", time.Time{}
		case talkEnded:
			if name == t.Name {
				t.End, t.Ended = TalkEnd(rest), ev.OccurredAt
			}
		case talkDrafted:
			t.Draft, t.DraftNode = rest, ev.Node
		default:
			t.Draft, t.DraftNode = "", ""
		}
	}
	r, err := tx.Run(run)
	if err != nil || r.Status.Finished() {
		return t, err
	}
	asked, stands, err := PauseOf(tx, r)
	t.Holds = stands && talkPause(asked)
	return t, err
}

// unended are the conversations about a run with no end written, by the event that began each.
func unended(tx Tx, run string) (open []journal.Event, err error) {
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{talkStarted, talkEnded}})
	for _, ev := range events {
		if ev.Type == talkStarted {
			open = append(open, ev)
			continue
		}
		name, _, _ := strings.Cut(ev.Reason, " ")
		open = slices.DeleteFunc(open, func(x journal.Event) bool { return x.Reason == name })
	}
	return open, err
}

// OpenTalks are the conversations with no end written, of every run: those a daemon that stopped
// left behind.
func OpenTalks(tx Tx) (out []OpenTalk, err error) {
	runs, err := tx.Runs(RunFilter{})
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		open, err := unended(tx, r.ID)
		if err != nil {
			return nil, err
		}
		for _, ev := range open {
			out = append(out, OpenTalk{Run: r, Talk: Talk{Name: ev.Reason, Node: ev.Node, Started: ev.OccurredAt}})
		}
	}
	return out, nil
}

// TalkStarted records that a conversation about a step begins and asks the run to wait for it, unless
// a person's own pause stands already. A run with no attempt under way waits at once.
func (e *Engine) TalkStarted(ctx context.Context, run, node, name string) error {
	if name == "" || strings.ContainsFunc(name, unicode.IsSpace) {
		return fmt.Errorf("%w: %q is no name of a conversation", ErrRefused, name)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		n, err := c.Node(node)
		if err != nil {
			return err
		}
		if n.Run != r.ID {
			return fmt.Errorf("%w: the step is of another run", ErrRefused)
		}
		said, err := c.RunEvents(EventFilter{Run: run, Types: []string{talkStarted}})
		if err != nil {
			return err
		}
		if slices.ContainsFunc(said, func(ev journal.Event) bool { return ev.Reason == name }) {
			return fmt.Errorf("%w: the conversation %s is known already", ErrRefused, name)
		}
		open, err := unended(c, run)
		if err != nil {
			return err
		}
		if len(open) > 0 && e.talking(run) {
			return fmt.Errorf("%w: a conversation about the run is open already", ErrRefused)
		}
		// Nobody talks, so an earlier one with no end was lost. Its end is written first: one that is
		// told later must find nothing to end.
		if err := c.breakOff(open); err != nil {
			return err
		}
		if err := c.event(nodeScope(&r, &n), talkStarted, name); err != nil || r.Status.Finished() {
			return err
		}
		asked, stands, err := PauseOf(c, r)
		if err != nil || stands && !talkPause(asked) {
			return err
		}
		if _, cancelled, err := c.cancelRequest(run); err != nil || cancelled {
			return err
		}
		// The hold of an earlier one stays that one's: should this one fail to start, it has nothing of
		// its own to lift.
		if !stands {
			if err := c.askTalkPause(&r, &n, name); err != nil {
				return err
			}
		}
		if r.Status == RunWaiting {
			return nil
		}
		last, err := c.lastNode(run)
		if err != nil {
			return err
		}
		active, _, err := c.atWork(last)
		if err != nil || active {
			return err
		}
		_, err = e.holdIfAsked(c, &r, &last)
		return err
	})
}

// breakOff writes the end of conversations that have none.
func (c *change) breakOff(open []journal.Event) error {
	for _, ev := range open {
		if err := c.event(ev.Scope, talkEnded, ev.Reason+" "+string(TalkBroke)); err != nil {
			return err
		}
	}
	return nil
}

// atWork reports whether a node has an attempt that has not ended, and which.
func (c *change) atWork(n Node) (bool, Attempt, error) {
	list, err := c.Attempts(n.ID)
	i := slices.IndexFunc(list, func(a Attempt) bool { return !a.Status.Finished() })
	if i < 0 {
		return false, Attempt{}, err
	}
	return true, list[i], err
}

// lift ends the pause of a conversation that has nothing left to hold for, and has a run that waited
// on it go on. name, when given, is the conversation whose pause it has to be. After one that broke
// off the pause stands, unless the run waits for a person anyway. Whoever calls has seen that nobody
// talks.
func (c *change) lift(r *Run, name string, broke bool) error {
	if r.Status.Finished() {
		return nil
	}
	asked, stands, err := PauseOf(c, *r)
	if err != nil || !stands || !talkPause(asked) || name != "" && asked.Reason != name {
		return err
	}
	if t, err := TalkOf(c, r.ID); err != nil || t.Draft != "" {
		return err
	}
	discussed := r.Status == RunWaiting && r.Need == NeedDiscussed
	if broke && (r.Status != RunWaiting || discussed) {
		return nil
	}
	if _, cancelled, err := c.cancelRequest(r.ID); err != nil || cancelled {
		return err
	}
	n, err := c.lastNode(r.ID)
	if err != nil {
		return err
	}
	// First the word, or the move would meet the request it takes back.
	if err := c.askPause(r, &n, resumeChoice, ""); err != nil || !discussed {
		return err
	}
	return c.goOn(r)
}

// ParseAgreement reads the file an agent leaves at the end of a conversation, {"agreement": "…"}, and
// says why it cannot be taken. It returns the text.
func ParseAgreement(result []byte) (string, error) {
	var said struct {
		Agreement string `json:"agreement"`
	}
	if err := json.Unmarshal(result, &said); err != nil {
		return "", errors.New(`the file is not {"agreement": "…"}`)
	}
	return agreementText(said.Agreement)
}

// agreementText is a text that may be agreed: something, not too long, and with no key in it.
func agreementText(text string) (string, error) {
	text = strings.TrimSpace(text)
	switch kinds := artifacts.FindSecrets([]byte(text)); {
	case text == "":
		return "", fmt.Errorf("%w: the agreement says nothing", ErrRefused)
	case utf8.RuneCountInString(text) > agreementLimit:
		return "", fmt.Errorf("%w: an agreement is at most %d characters", ErrRefused, agreementLimit)
	case len(kinds) > 0:
		return "", fmt.Errorf("%w: the agreement holds what looks like a secret (%s): take it out", ErrRefused, strings.Join(kinds, ", "))
	}
	return text, nil
}

// TalkEnded records how a conversation ended, with the draft the agent wrote where it wrote one.
// Told again of the same conversation it writes nothing. A draft that cannot be taken is not kept,
// and the run waits for the person as after a conversation that broke off.
func (e *Engine) TalkEnded(ctx context.Context, run, name string, how TalkEnd, draft []byte) error {
	if !slices.Contains([]TalkEnd{TalkDone, TalkDrafted, TalkBroke, TalkHeld, TalkFailed}, how) {
		return fmt.Errorf("%w: a conversation cannot end as %q", ErrRefused, how)
	}
	digest := ""
	if how == TalkDrafted {
		text, err := agreementText(string(draft))
		if err != nil {
			how = TalkBroke
		} else if digest, err = e.Content.Put(ctx, []byte(text)); err != nil {
			return err
		}
	}
	by := journal.Reel
	if how == TalkDone || how == TalkHeld {
		by = journal.Person
	}
	err := e.write(ctx, by, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		open, err := unended(c, run)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(open, func(ev journal.Event) bool { return ev.Reason == name })
		if i < 0 {
			said, err := c.RunEvents(EventFilter{Run: run, Types: []string{talkStarted}})
			if err == nil && !slices.ContainsFunc(said, func(ev journal.Event) bool { return ev.Reason == name }) {
				err = fmt.Errorf("%w: no conversation %s", ErrNotFound, name)
			}
			return err
		}
		scope := open[i].Scope
		if err := c.event(scope, talkEnded, name+" "+string(how)); err != nil {
			return err
		}
		if digest != "" {
			c.by = journal.Executor
			if err := c.event(scope, talkDrafted, name+" "+digest); err != nil {
				return err
			}
			c.by = by
		}
		// One that took place speaks for the hold it began over too.
		held := name
		if how != TalkFailed {
			held = ""
		}
		// The end is written whatever the gate says. A manual run that waited for it would be set going
		// by it: while the gate is shut its hold stays, and the person goes on when it opens.
		if r.Mode == Manual && r.Status == RunWaiting && r.Need == NeedDiscussed && c.passes(r.Project) != nil {
			return nil
		}
		// Without a yes nothing is lifted: the pause of the no stays for the person.
		if trusted(c, r.Project, "") != nil {
			return nil
		}
		return c.lift(&r, held, how == TalkBroke || how == TalkHeld)
	})
	if err != nil {
		return err
	}
	return e.decideClass(ctx, run)
}

// TalkCost records what a conversation cost, under its name and apart from the work of the run.
func (e *Engine) TalkCost(ctx context.Context, run, node, name string, usd float64, known bool) error {
	cost := journal.Measurement{Metric: "cost", Unit: "usd", Source: "statusline", Availability: journal.Unavailable, MethodVersion: "1"}
	if known && usd >= 0 && !math.IsInf(usd, 0) {
		cost.Value, cost.Availability = &usd, journal.Estimated
	}
	return e.write(ctx, journal.Executor, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		n, err := c.Node(node)
		if err != nil {
			return err
		}
		scope := nodeScope(&r, &n)
		scope.Attempt = name
		return c.AppendObservation(journal.Observation{Scope: scope, Measurement: cost, OccurredAt: c.now, RecordedAt: c.now})
	})
}

// LeaveTalk is a person's "go on" after a conversation: a draft that waits is dropped and the pause
// of the conversation ends.
func (e *Engine) LeaveTalk(ctx context.Context, run string) error {
	err := e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		if e.talking(run) {
			return fmt.Errorf("%w: the conversation is still open", ErrRefused)
		}
		// An end that was never written is written now.
		open, err := unended(c, run)
		if err != nil {
			return err
		}
		if err := c.breakOff(open); err != nil {
			return err
		}
		t, err := TalkOf(c, run)
		if err != nil {
			return err
		}
		if t.Draft != "" {
			if err := c.settleDraft(&r, t, agreementDropped, ""); err != nil {
				return err
			}
		}
		return c.lift(&r, "", false)
	})
	if err != nil {
		return err
	}
	return e.decideClass(ctx, run)
}

// decideClass asks Decide again about a run that waits on a class, which a conversation may have held
// back: an autopilot takes it then by itself.
func (e *Engine) decideClass(ctx context.Context, run string) error {
	before, err := e.look(ctx, run)
	if err != nil || before.run.Status != RunWaiting || before.run.Need != NeedClass || !before.run.Mode.Autopilot() {
		return err
	}
	var held bool
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		held, err = e.talkHolds(tx, run)
		if _, cancelled, err2 := (&change{Tx: tx}).cancelRequest(run); err2 != nil || cancelled {
			held, err = true, err2
		}
		return err
	}); err != nil || held {
		return err
	}
	p, err := e.asked(ctx, before)
	if err != nil || p.asked == "" {
		return err
	}
	if err := e.fileWins(ctx, before, &p); err != nil {
		return err
	}
	if p.higher, err = e.routeFor(ctx, before, p.asked); err != nil {
		return err
	}
	replaced := false
	err = e.write(ctx, journal.Reel, func(c *change) error {
		r, n, err := c.waiting(run, NeedClass)
		if err != nil {
			return err
		}
		if err := before.still(r, n); err != nil {
			return err
		}
		action, err := e.settle(c, &r, &n, Situation{Need: NeedClass}, p)
		replaced = action == StartNewRun
		return err
	})
	if err != nil || !replaced {
		return err
	}
	return e.writeClass(ctx, run)
}
