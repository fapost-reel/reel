package nodes

import (
	"context"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// Every stage is told why its last answer was refused, or a new attempt makes the same mistake
// again. The words are a fact and no order: a conversation about the step reads them too.
const (
	refusedSection = "\n## Refused before\n\nThe last answer of this stage was refused for the reason below. What it changed in the tree still stands there; its result file was not kept, so the next attempt writes a whole new one and mends what is named.\n\n%s\n"
	// The instruction of a run is pinned at its start, so this is said here as well.
	secretHint = "\nA key made up for a test is refused like a real one: put it together from parts in the code, and never write out the string that was found.\n"
	// refusalLimit holds the lines of a refused consolidation.
	refusalLimit = 8000
)

// refusedText is why the last attempt of a stage that answered was refused, "" when it was not. An
// attempt that was cut short, or asked a question, wrote no output and takes no refusal back.
func (e *Engine) refusedText(ctx context.Context, run, stage string) ([]byte, error) {
	var refused string
	err := e.Store.Read(ctx, func(tx Tx) error {
		list, err := tx.Nodes(run)
		if err != nil {
			return err
		}
		for _, n := range list {
			if n.Stage != stage {
				continue
			}
			asked := false
			if n.Output != "" {
				out, err := tx.Artifact(n.Output)
				if err != nil {
					return err
				}
				asked = out.Kind == artifacts.Questions
			}
			attempts, err := tx.Attempts(n.ID)
			if err != nil {
				return err
			}
			for _, a := range attempts {
				switch {
				case a.Status == AttemptCompleted && !asked:
					refused = ""
				case a.Status == AttemptFailed && (a.Failure.Kind == executors.Validation || a.Failure.Kind == executors.MissingArtifact):
					refused = a.Failure.Message
				}
			}
		}
		return nil
	})
	if err != nil || refused == "" {
		return nil, err
	}
	refused = cutTo(string(artifacts.Redact([]byte(refused))), refusalLimit)
	out := fmt.Appendf(nil, refusedSection, refused)
	if strings.Contains(refused, artifacts.HoldsSecret) {
		out = append(out, secretHint...)
	}
	return out, nil
}
