package acts

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// SettledShown is how many settled proposals of a project are shown.
const SettledShown = 20

// ItemKind says what an item of the list waits for.
type ItemKind string

const (
	ItemGate     ItemKind = "gate"
	ItemQuestion ItemKind = "question"
	ItemSend     ItemKind = "send"
	ItemMerge    ItemKind = "merge"
	ItemStop     ItemKind = "stop"
	// ItemCard is a question about the card of an issue. The run it stands under waits for nothing.
	ItemCard ItemKind = "card"
	// ItemMessage is a message to the team about the pull request of a run, which itself waits for nothing.
	ItemMessage ItemKind = "message"
	// ItemLeft is a pull request that Reel stopped leading. Its run waits for nothing.
	ItemLeft     ItemKind = "left"
	ItemProposal ItemKind = "proposal"
)

// Item is one thing that waits for the person's press.
type Item struct {
	Kind                      ItemKind
	Run, Task, Class          string
	Need, Reason, Stage, Node string
	Stop                      int64
	// URL and Do are of a left pull request: its address, and what the person can do.
	URL, Do string
	// At is when it began to wait, a proposal's when it was made.
	At time.Time
	// Proposals are the open ones for this item, of an item of a proposal that one alone.
	Proposals []nodes.Proposal
}

// Outdated is an open proposal whose state has passed, and why.
type Outdated struct {
	Proposal nodes.Proposal
	Why      string
}

// List is everything that waits for the person in one project: the gates apart, the rest newest
// first, and the proposals that no longer stand.
type List struct {
	Important, Rest []Item
	Outdated        []Outdated
}

// Count is how many things wait; what is outdated is none of them.
func (l List) Count() int { return len(l.Important) + len(l.Rest) }

// Place is the page of a project where a thing is decided.
type Place string

const (
	OnRun   Place = "runs"
	OnQueue Place = "queue"
	OnSpecs Place = "specs"
)

// PlaceOf is the page a proposal stands on: that of what it is about.
func PlaceOf(kind nodes.ProposalKind) Place {
	switch {
	case kind.OfRun():
		return OnRun
	case kind == nodes.ProposeSpec:
		return OnSpecs
	}
	return OnQueue
}

// At is how many of them are decided at the place. What an agent proposes about a stop stands with it,
// so both are one.
func (l List) At(place Place) (n int) {
	for _, item := range slices.Concat(l.Important, l.Rest) {
		of := OnRun
		if item.Kind == ItemProposal {
			of = PlaceOf(item.Proposals[0].Kind)
		}
		if of == place {
			n++
		}
	}
	return n
}

// Asks reports whether an agent proposes something about the run.
func (l List) Asks(run string) bool {
	return slices.ContainsFunc(slices.Concat(l.Important, l.Rest), func(i Item) bool { return i.Run == run && len(i.Proposals) > 0 })
}

// ForPerson is the one list and count of what waits for the person in a project: every run that
// waits, but for one a person paused, every finished run that asks whether to merge or whose pull
// request Reel stopped leading, every question about a card of the team's board, every message to the
// team, and every open proposal of an agent. A proposal about one of these items stands with it.
func ForPerson(tx nodes.Tx, project string) (List, error) {
	l := List{Important: []Item{}, Rest: []Item{}, Outdated: []Outdated{}}
	runs, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return l, err
	}
	var items []Item
	for _, r := range runs {
		item, ok, err := itemOf(tx, r)
		if err != nil {
			return l, err
		}
		if ok {
			items = append(items, item)
		}
	}
	p, err := tx.Project(project)
	if err != nil {
		return l, err
	}
	cards, err := nodes.AskedCards(tx, p)
	if err != nil {
		return l, err
	}
	for _, c := range cards {
		items = append(items, Item{Kind: ItemCard, Run: c.Run.ID, Task: c.Run.Task, Class: string(c.Run.Class), Reason: c.Ask.Said(c.Run.Issue), At: c.Ask.At})
	}
	messages, err := nodes.AskedMessages(tx, project)
	if err != nil {
		return l, err
	}
	for _, m := range messages {
		says := "A " + m.Message.What() + " waits for your yes"
		if m.Message.State == external.MessageUnknown {
			says = "Slack did not confirm the " + m.Message.What()
		}
		items = append(items, Item{Kind: ItemMessage, Run: m.Run.ID, Task: m.Run.Task, Class: string(m.Run.Class), Reason: says, At: m.Message.At})
	}
	open, err := tx.Proposals(nodes.ProposalFilter{Project: project, Open: true})
	if err != nil {
		return l, err
	}
	for _, p := range open {
		why, err := nodes.ProposalStands(tx, p)
		if err != nil {
			return l, err
		}
		if why != "" {
			l.Outdated = append(l.Outdated, Outdated{Proposal: p, Why: why})
			continue
		}
		if i := slices.IndexFunc(items, func(i Item) bool { return about(p, i) }); i >= 0 {
			items[i].Proposals = append(items[i].Proposals, p)
			continue
		}
		items = append(items, Item{Kind: ItemProposal, Run: p.Run, Task: p.Task, At: p.MadeAt, Proposals: []nodes.Proposal{p}})
	}
	slices.SortStableFunc(items, func(a, b Item) int { return b.At.Compare(a.At) })
	for _, i := range items {
		if i.Kind == ItemGate {
			l.Important = append(l.Important, i)
		} else {
			l.Rest = append(l.Rest, i)
		}
	}
	return l, nil
}

// itemOf is what a run waits for the person to decide, if anything.
func itemOf(tx nodes.Tx, r nodes.Run) (Item, bool, error) {
	item := Item{Run: r.ID, Task: r.Task, Class: string(r.Class)}
	since := "run." + string(nodes.RunWaiting)
	switch {
	// A paused run asks for nothing.
	case r.Status == nodes.RunWaiting && r.Need != nodes.NeedPaused:
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return item, false, err
		}
		w, err := ReadWaiting(tx, r, made)
		if err != nil {
			return item, false, err
		}
		item.Need, item.Reason, item.Stage, item.Node, item.Stop = w.Need, w.Reason, w.Stage, w.Node, w.Stop
		switch r.Need {
		case nodes.NeedGate:
			item.Kind = ItemGate
		case nodes.NeedAnswer, nodes.NeedCircling:
			item.Kind = ItemQuestion
		case nodes.NeedSend:
			item.Kind = ItemSend
		default:
			item.Kind = ItemStop
		}
	default:
		// Only a run that was to be merged has a wait to end.
		if r.Status != nodes.RunCompleted || r.Reach != reach.Merge {
			return item, false, nil
		}
		p, err := nodes.PullOf(tx, r.ID)
		if err != nil {
			return item, false, err
		}
		if !MergeAsked(r, p) {
			left, err := ReadLeft(tx, r, p)
			if err != nil || left == nil || !left.Waits {
				return item, false, err
			}
			item.Kind, item.Reason, item.URL, item.Do, item.At = ItemLeft, left.Says(), left.URL, left.Do, left.at
			return item, true, nil
		}
		item.Kind, since = ItemMerge, nodes.PullReady
	}
	events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{since}, Limit: 1})
	if err != nil {
		return item, false, err
	}
	item.At = r.CreatedAt
	if len(events) > 0 {
		item.At = events[len(events)-1].OccurredAt
	}
	return item, true, nil
}

// about reports whether a proposal is about the item's own decision.
func about(p nodes.Proposal, i Item) bool {
	if p.Run == "" || p.Run != i.Run {
		return false
	}
	switch p.Kind {
	case nodes.ProposeAnswer:
		return i.Kind == ItemQuestion
	case nodes.ProposeSend:
		return i.Kind == ItemSend
	case nodes.ProposeMerge:
		return i.Kind == ItemMerge
	}
	return p.Kind == nodes.ProposeCancel && i.Kind != ItemProposal && i.Kind != ItemCard && i.Kind != ItemMessage
}
