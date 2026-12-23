package nodes

import "github.com/fapost-reel/reel/domain/artifacts"

// A check of a plan is read once (Jig's plan-check). What it finds goes back to the stage that
// wrote the plan, which settles each finding, and the route goes on from there: advance passes over
// a check that has had its node. A check with no attempt left is a record and not a stop, see Decide.

// replan sends a plan back to the stage that wrote it, with the report on it. It reports false when
// the route has no such stage, and then nothing is done.
func (c *change) replan(r *Run, n *Node) (bool, error) {
	for _, id := range n.Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return false, err
		}
		if a.Kind != artifacts.Plan {
			continue
		}
		wrote, err := c.Node(a.Producer.Node)
		if err != nil {
			return false, err
		}
		stage, at := r.Route.Stage(wrote.Stage)
		if at < 0 {
			return false, nil
		}
		inputs := append(append([]string{}, wrote.Inputs...), a.ID, n.Output)
		if err := c.newNode(r, stage, inputs, n.ID); err != nil {
			return false, err
		}
		return true, c.goOn(r)
	}
	return false, nil
}
