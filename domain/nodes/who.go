package nodes

import (
	"context"

	"github.com/fapost-reel/reel/domain/journal"
)

type whoKey struct{}

// As says whose action ctx carries. It takes the place of the person alone: what Reel, the autopilot
// or an executor writes on the same call stays theirs.
func As(ctx context.Context, who journal.Who) context.Context {
	return context.WithValue(ctx, whoKey{}, who)
}

// whoOf is whose action ctx carries, the zero value for the person's.
func whoOf(ctx context.Context) journal.Who {
	who, _ := ctx.Value(whoKey{}).(journal.Who)
	return who
}

// byAgent reports whether ctx carries an agent's action.
func byAgent(ctx context.Context) bool { return whoOf(ctx).Actor == journal.Agent }
