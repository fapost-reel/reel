package nodes

import (
	"context"
	"math"

	"github.com/fapost-reel/reel/domain/journal"
)

// The journal of a conversation about a project: events and one observation of the project and of no
// run, under the conversation's name. Nothing of what is said is written.
const (
	ConversationStartedEvent = "conversation.started"
	ConversationEndedEvent   = "conversation.ended"
)

// ConversationStarted writes that a person talks with an agent about the project, previous being the
// conversation it goes on from, "" for none.
func (e *Engine) ConversationStarted(ctx context.Context, project, name, previous string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID, Attempt: name}, ConversationStartedEvent, previous)
	})
}

// ConversationEnded writes how the conversation ended and what it cost, as the runtime estimates it,
// known false where it cannot say. The cost is of no run.
func (e *Engine) ConversationEnded(ctx context.Context, project, name, reason string, usd float64, known bool) error {
	cost := journal.Measurement{Metric: "cost", Unit: "usd", Source: "statusline", Availability: journal.Unavailable, MethodVersion: "1"}
	if known && usd >= 0 && !math.IsInf(usd, 0) {
		cost.Value, cost.Availability = &usd, journal.Estimated
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		scope := journal.Scope{Project: p.ID, Attempt: name}
		if err := c.event(scope, ConversationEndedEvent, reason); err != nil {
			return err
		}
		return c.AppendObservation(journal.Observation{Scope: scope, Measurement: cost, OccurredAt: c.now, RecordedAt: c.now})
	})
}
