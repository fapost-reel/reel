package nodes

import (
	"context"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// Signs reports whether a receipt may be signed for the run as the records stand.
func (e *Engine) Signs(ctx context.Context, run string) (bool, error) {
	f, err := e.reviewFacts(ctx, run)
	return f.sign != nil, err
}

// Insert and Update write a run's row through the gate, as every way into running does.
func (e *Engine) Insert(ctx context.Context, r Run) error {
	return e.write(ctx, journal.Reel, func(c *change) error { return c.InsertRun(r) })
}

func (e *Engine) Update(ctx context.Context, r Run) error {
	return e.write(ctx, journal.Reel, func(c *change) error { return c.UpdateRun(r) })
}

// Resolutions is resolutions.
var Resolutions = resolutions

// SettleFindings closes findings on the lines of a consolidation's report that wrote the documents.
func (e *Engine) SettleFindings(ctx context.Context, run Run, node Node, report string, edited ...string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		return c.settleFindings(&run, &node, &consolidated{lines: artifacts.ParseAuthor(report), edited: edited})
	})
}
