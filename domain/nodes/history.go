package nodes

import (
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

// Intervention is one time somebody, a person, the autopilot or Reel, decided about a run.
type Intervention struct {
	At    time.Time
	By    journal.Actor
	Run   string
	Stage string
	// Kind is the kind of the decision, or the type of the event where there was none.
	Kind, Question, Choice string
	// Reason is what was said, "" when no reason was named. For is the digest or commit a yes was for.
	Reason, For string
	// Cause is why a run was sent back, "" for any other intervention and where none was named.
	Cause BackCause
	// Client is the program that held the agent's conversation, empty for every other actor.
	Client string
}

// History is every intervention in a run and in those it replaced, the oldest first. It is read from
// what the runs recorded anyway, so the runs of an older Reel have one too: their decisions, and the
// events by which Reel settled something or a person stepped in without a decision.
func History(tx Tx, run Run) ([]Intervention, error) {
	chain := []Run{run}
	for chain[0].Previous != "" {
		previous, err := tx.Run(chain[0].Previous)
		if err != nil {
			return nil, err
		}
		chain = slices.Insert(chain, 0, previous)
	}
	var all []Intervention
	for _, r := range chain {
		list, err := interventions(tx, r.ID)
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
	}
	return all, nil
}

// cancelledOnThePage is the reason an older page gave every cancel, so it names none.
const cancelledOnThePage = "cancelled on the page"

// interventions are those of one run, in the order of its journal.
func interventions(tx Tx, run string) (out []Intervention, err error) {
	made, err := tx.Nodes(run)
	if err != nil {
		return nil, err
	}
	stages := map[string]string{}
	for _, n := range made {
		stages[n.ID] = n.Stage
	}
	decisions, err := tx.Decisions(run)
	if err != nil {
		return nil, err
	}
	const decided = "decision."
	events, err := tx.RunEvents(EventFilter{Run: run, Types: []string{
		decided, pullHeld, PullAgain, PullMerged, PullLeft, PullUnwatched, "class.kept", planUnchecked,
		ScriptAsked, ScriptStop, ScriptLeft, external.Ended, "run." + string(RunCancelled), proposalPrefix, SentBack,
	}})
	if err != nil {
		return nil, err
	}
	cancelled := false
	told := func(d Decision) Intervention {
		i := Intervention{
			At: d.At, By: d.By, Run: run, Stage: stages[d.Node], Kind: d.Kind, Question: d.Question,
			Choice: d.Choice, Reason: d.Reason, Client: d.Client,
		}
		switch d.Kind {
		case gateDecision:
			// The gate is no stage, and its reason begins with the digest of what was shown.
			i.Stage = ""
			_, i.Reason, _ = strings.Cut(d.Reason, " ")
		case sendDecision, mergeDecision:
			i.For, i.Reason = d.Reason, ""
		case wordingDecision:
			i.Reason = ""
		case pauseDecision:
			// The reason of a conversation's pause is its name, which tells a person nothing.
			if d.Question == talkQuestion {
				i.Reason = ""
			}
		case leaveOutDecision:
			// It names an artifact, which tells a person nothing.
			i.Reason = ""
		case criterionDecision:
			// A press says the person's words; the taking back of one is told by its question.
			_, i.Reason, _ = strings.Cut(d.Reason, " ")
		case defectDecision:
			// What follows a mark begins with its number; the mark is the person's words alone.
			if d.Choice == defectTakenBack {
				_, i.Reason, _ = strings.Cut(d.Reason, " ")
			}
		case defectTaskDecision:
			_, i.Reason, _ = strings.Cut(d.Reason, " ")
		case agreementDecision:
			i.For, _, _ = strings.Cut(d.Reason, " ")
			i.Reason = ""
		case cancelDecision:
			// Asked again after the attempt was lost, it closes the run.
			if cancelled {
				i.Kind = "close"
			}
			cancelled = true
			if i.Reason == cancelledOnThePage {
				i.Reason = ""
			}
		}
		return i
	}
	for _, e := range events {
		kind, isDecision := strings.CutPrefix(e.Type, decided)
		switch {
		case isDecision:
			at := slices.IndexFunc(decisions, func(d Decision) bool { return d.Kind == kind })
			if at < 0 {
				continue
			}
			out = append(out, told(decisions[at]))
			decisions = slices.Delete(decisions, at, at+1)
		// It is no entry of its own: it says why of the decision just before it.
		case e.Type == SentBack:
			if n := len(out); n > 0 && (out[n-1].Kind == "rework" || out[n-1].Kind == gateDecision) {
				out[n-1].Cause = BackCause(e.Reason)
			}
		// What an answer of a person's brings about is told by the answer.
		case e.Type == PullLeft && e.Actor == journal.Person:
		// A run closed by a cancel says so in the decision. Without one Reel closed it itself.
		case e.Type == "run."+string(RunCancelled) && cancelled:
		default:
			i := Intervention{At: e.OccurredAt, By: e.Actor, Run: run, Stage: stages[e.Node], Kind: e.Type, Reason: e.Reason, Client: e.Client}
			// The reason of a script's event is a record. One that cannot be read leaves the script unnamed.
			if e.Type == ScriptAsked || e.Type == ScriptStop || e.Type == ScriptLeft {
				record, _ := readScript(e)
				i.Choice, i.Reason = record.Script, ""
			}
			// No node stands for a stage outside: the event names it.
			if e.Type == external.Ended {
				i.Stage, i.Reason = e.Reason, ""
			}
			out = append(out, i)
		}
	}
	// None goes untold, also one the journal has no event of.
	for _, d := range decisions {
		out = append(out, told(d))
	}
	// A person's own words are told by the sending back they came with.
	return slices.DeleteFunc(out, func(i Intervention) bool { return i.Kind == agreementDecision && i.Question == ownWordsQuestion }), nil
}
