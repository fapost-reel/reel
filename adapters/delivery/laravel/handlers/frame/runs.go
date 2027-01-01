package frame

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// TaskRun is one of the runs of a task, as the page of any of them lists them.
type TaskRun struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Need      string    `json:"need"`
	AsksMerge bool      `json:"asksMerge"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
	// PullLeft is its pull request that Reel stopped leading, null when there is none.
	PullLeft *acts.Left `json:"pullLeft"`
}

// RunsOf are all the runs of a task, the newest first.
func RunsOf(tx nodes.Tx, project, task string) ([]TaskRun, error) {
	all, err := tx.Runs(nodes.RunFilter{Project: project, Task: task})
	if err != nil {
		return nil, err
	}
	out := make([]TaskRun, 0, len(all))
	for _, r := range slices.Backward(all) {
		pull, err := nodes.PullOf(tx, r.ID)
		if err != nil {
			return nil, err
		}
		left, err := acts.ReadLeft(tx, r, pull)
		if err != nil {
			return nil, err
		}
		reason, err := acts.ReasonOf(tx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, TaskRun{PullLeft: left, ID: r.ID, Status: string(r.Status), Need: string(r.Need), AsksMerge: acts.MergeAsked(r, pull),
			Reason: reason, CreatedAt: r.CreatedAt})
	}
	return out, nil
}
