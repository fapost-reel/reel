package claudecode

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// What did not fit into a queue nobody read is counted, to the event, and none lost is 0.
func TestEventsThatDidNotFitAreCounted(t *testing.T) {
	t.Parallel()
	use := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"true"}}]}}` + "\n"
	told := func(uses int) (int, executors.Result) {
		f := newRun(t, []byte(strings.Repeat(use, uses)+string(recording(t, "success"))), artifacts.Specification)
		f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
		execution := f.start(t)
		res := result(t, execution)
		return len(observed(execution)), res
	}
	few, res := told(0)
	if res.Lost == nil || *res.Lost != 0 {
		t.Fatalf("nothing was dropped, and the count is %v", res.Lost)
	}
	const uses = 5000
	kept, res := told(uses)
	if res.Lost == nil || *res.Lost == 0 || *res.Lost != few+uses-kept {
		t.Errorf("%d of %d events were kept, and the count is %v", kept, few+uses, res.Lost)
	}
}

// An agent that red checks kept from starting spent nothing, which is not a number nobody knows.
func TestNoAgentMeansNothingToMeasure(t *testing.T) {
	t.Parallel()
	f := verifying(t, ends(checked{out: "own: tests: fail (go 1)\n", code: 1}))
	res := result(t, f.start(t))
	if !slices.Equal(res.Usage, executors.Unused()) {
		t.Errorf("%+v", res.Usage)
	}
	// The same metrics as an attempt that did run, so that none is left without a word.
	of := func(list []journal.Measurement) (out []string) {
		for _, m := range list {
			out = append(out, m.Metric+" "+m.Unit)
			if err := m.Validate(); err != nil {
				t.Error(err)
			}
		}
		return out
	}
	if got, want := of(executors.Unused()), of(usage(nil)); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
