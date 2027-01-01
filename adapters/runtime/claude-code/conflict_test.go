package claudecode

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A right resolution may leave the files as the default branch has them: the person is told what that
// means and what is theirs to do.
func TestAResolutionThatLeavesNothingOfTheTaskSaysSo(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Change)
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Conflict, Content: []byte("conflict\n")})
	f.sandbox.act = outputs(t, map[string]string{"change.md": "Done.\n"})
	res := result(t, f.start(t))
	if res.Failure.Kind != executors.MissingArtifact || !strings.Contains(res.Failure.Message, "nothing of the task is left to send") ||
		!strings.Contains(res.Failure.Message, "close the pull request") {
		t.Errorf("%s %q", res.Failure.Kind, res.Failure.Message)
	}
}
