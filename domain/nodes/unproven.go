package nodes

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A criterion that what could not run here would have proven goes on in a run without stops alone, and is
// written down for whoever merges it and for the record of the merge.

// checksUnproven are those of the last verification of a run that got this far, as JSON, "" once a later
// one has none.
const checksUnproven = "checks.unproven"

// OpenRow is such a criterion, in the words of the documents of the task, and what could not run here.
type OpenRow struct {
	What string `json:"what"`
	Left string `json:"left"`
}

// GoesOn reports whether the work of a verification goes on in a run of this mode.
func GoesOn(mode Mode, content []byte) bool {
	return !artifacts.DidNotPass(artifacts.Verification, content) && (mode == AutopilotFree || len(artifacts.UnprovenOf(content)) == 0)
}

// StoppedUnproven reports whether a run was stopped for what was not proven here, which a mode changed
// since does not undo.
func StoppedUnproven(r Run) bool { return strings.HasPrefix(r.Reason, unprovenHere) }

// OpenOf are the criteria of a run that were not proven and go on all the same.
func OpenOf(tx Tx, run string) (out []OpenRow, err error) {
	said, err := tx.RunEvents(EventFilter{Run: run, Types: []string{checksUnproven}, Limit: 1})
	if err != nil || len(said) == 0 || said[0].Reason == "" {
		return nil, err
	}
	if err := json.Unmarshal([]byte(said[0].Reason), &out); err != nil {
		return nil, fmt.Errorf("what run %s did not prove cannot be read: %w", run, err)
	}
	return out, nil
}

// keepOpen writes them down, and that there are none where a verification before had some.
func (c *change) keepOpen(r *Run, rows []OpenRow) error {
	before, err := OpenOf(c, r.ID)
	if err != nil || len(rows) == 0 && len(before) == 0 {
		return err
	}
	said := ""
	if len(rows) > 0 {
		encoded, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		said = string(encoded)
	}
	return c.event(runScope(r), checksUnproven, said)
}

// waitsUnproven keeps what goes on unproven after a verification that got this far, and stops the run for a
// person where its mode does not go on with that.
func (e *Engine) waitsUnproven(c *change, r *Run, n *Node, out output) (bool, error) {
	content, err := c.content.Get(c.ctx, out.digest)
	if err != nil {
		return false, err
	}
	rows := artifacts.UnprovenOf(content)
	goes := GoesOn(r.Mode, content)
	var open []OpenRow
	if goes && len(rows) > 0 {
		var inputs []executors.Input
		for _, id := range n.Inputs {
			a, err := c.Artifact(id)
			if err != nil {
				return false, err
			}
			switch a.Kind {
			case artifacts.Brief, artifacts.Specification, artifacts.Plan, artifacts.Design:
				text, err := c.content.Get(c.ctx, a.Digest)
				if err != nil {
					return false, err
				}
				inputs = append(inputs, executors.Input{Kind: a.Kind, Content: text})
			}
		}
		names := namedIn(inputs)
		for _, u := range rows {
			open = append(open, OpenRow{artifacts.Worded(names, u.What), u.Left})
		}
	}
	if err := c.keepOpen(r, open); err != nil || goes {
		return false, err
	}
	_, err = e.settle(c, r, n, Situation{Need: NeedVerification}, pending{})
	return true, err
}
