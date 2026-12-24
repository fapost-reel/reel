package verify

import "context"

// PlanLines are the lines of one plan of a request. Only the plan of the proof that a change is
// unread is narrowed and leaves nothing to CI, and no line of it is told.
func PlanLines(ctx context.Context, req Request, tree Tree, runner Runner, narrowed, toCI bool) ([]string, error) {
	c := &checks{req: req, files: tree.Files(), tree: tree, run: runner}
	s, _, err := c.stacked()
	if err != nil {
		return nil, err
	}
	c.stack = s
	results, err := c.plan(ctx, s.order, narrowed, toCI)
	return Report{results: results}.Lines(), err
}
