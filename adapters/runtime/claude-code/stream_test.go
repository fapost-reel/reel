package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// Every recorded stream, replayed as a node that did or did not write its output.
func TestEveryRecordedStream(t *testing.T) {
	t.Parallel()
	const done = executors.Completed
	outcomes := []struct {
		recording string
		writes    bool
		cancel    bool
		status    executors.Status
		kind      executors.ErrorKind
	}{
		{"success", true, false, done, ""},
		{"success", false, false, executors.Failed, executors.MissingArtifact},
		{"adapter", true, false, done, ""},
		{"alt-provider", true, false, done, ""},
		{"bare-api-key", true, false, done, ""},
		{"write-allowed", true, false, done, ""},
		{"isolated", true, false, done, ""},
		{"isolated-safe-mode", true, false, done, ""},
		{"not-isolated", true, false, done, ""},
		{"permission-denied", false, false, executors.Failed, executors.Permission},
		{"permission-denied", true, false, done, ""},
		{"bare-no-key", true, false, executors.Failed, executors.Authentication},
		{"error-401", true, false, executors.Failed, executors.Authentication},
		{"error-429", true, false, executors.Failed, executors.ProviderLimit},
		// Recorded while the CLI was still retrying: no result line.
		{"error-429-default", false, false, executors.Failed, executors.Crash},
		{"cancel-sigterm", true, false, executors.Failed, executors.Crash},
		// An interrupted turn nobody here asked for.
		{"cancel-sigint", true, false, executors.Failed, executors.Unknown},
		{"cancel-sigint", true, true, executors.Stopped, ""},
		{"cancel-sigterm", false, true, executors.Stopped, ""},
		{"error-model", true, false, executors.Failed, executors.Configuration},
	}
	replayed := map[string]bool{}
	for _, c := range outcomes {
		replayed[c.recording] = true
		f := newRun(t, recording(t, c.recording), artifacts.Specification)
		if c.writes {
			f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
		}
		f.sandbox.hold = c.cancel
		execution := f.start(t)
		if c.cancel {
			<-f.sandbox.proc.written
			if err := execution.Cancel(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		res := result(t, execution)
		if res.Status != c.status || res.Failure.Kind != c.kind {
			t.Errorf("%s (writes %v, cancel %v): %s %q %q, want %s %q",
				c.recording, c.writes, c.cancel, res.Status, res.Failure.Kind, res.Failure.Message, c.status, c.kind)
		}
		if res.Status == done && (res.Kind != artifacts.Specification || string(res.Artifact) != "# Spec\n") {
			t.Errorf("%s: %s %q", c.recording, res.Kind, res.Artifact)
		}
		// Only an answer of a model names one; the CLI's own words about an error do not.
		model, version := "claude-haiku-5-5", "2.1.345"
		switch c.recording {
		case "bare-no-key", "error-401", "error-429", "error-429-default":
			model = ""
		case "error-model":
			model, version = "", "2.1.358"
		}
		if res.Model != model || res.RuntimeVersion != version || res.TreeHash == "" {
			t.Errorf("%s: model %q, version %q, tree %q", c.recording, res.Model, res.RuntimeVersion, res.TreeHash)
		}
	}
	all, _ := filepath.Glob("testdata/*.jsonl")
	for _, file := range all {
		if name := strings.TrimSuffix(filepath.Base(file), ".jsonl"); !replayed[name] {
			t.Errorf("%s has no expected outcome", name)
		}
	}
}

// Shapes nobody has recorded: what a real service sends is not verified.
func TestUnrecordedEndings(t *testing.T) {
	t.Parallel()
	const initLine = `{"type":"system","subtype":"init","model":"m","claude_code_version":"1"}`
	for name, c := range map[string]struct {
		stream []byte
		kind   executors.ErrorKind
	}{
		"403":             {lines(initLine, `{"type":"result","is_error":true,"api_error_status":403,"terminal_reason":"api_error"}`), executors.Authentication},
		"529":             {lines(initLine, `{"type":"result","is_error":true,"api_error_status":529,"terminal_reason":"api_error"}`), executors.Network},
		"no connection":   {lines(initLine, `{"type":"result","is_error":true,"api_error_status":null,"terminal_reason":"api_error","result":"API Error: Connection error."}`), executors.Network},
		"a 400":           {lines(initLine, `{"type":"result","is_error":true,"api_error_status":400,"terminal_reason":"api_error"}`), executors.Unknown},
		"silence":         {nil, executors.Crash},
		"not JSON":        {lines(initLine, `Segmentation fault`), executors.MalformedOutput},
		"an endless line": {append([]byte(initLine+"\n"), strings.Repeat("x", lineLimit+10)...), executors.MalformedOutput},
	} {
		f := newRun(t, c.stream, artifacts.Specification)
		res := result(t, f.start(t))
		if res.Status != executors.Failed || res.Failure.Kind != c.kind {
			t.Errorf("%s: %s %q %q, want %s", name, res.Status, res.Failure.Kind, res.Failure.Message, c.kind)
		}
	}

	// An endless line neither stops the reading nor hides what follows, and is not kept.
	f := newRun(t, append([]byte(strings.Repeat("y", lineLimit+10)+"\n"), recording(t, "success")...), artifacts.Specification)
	f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
	if res := result(t, f.start(t)); res.Status != executors.Completed {
		t.Errorf("after an endless line: %s %q", res.Status, res.Failure.Kind)
	}
	if info, err := os.Stat(filepath.Join(f.runtime.Data, "streams", "attempt-1.jsonl")); err != nil || info.Size() > 1<<20 {
		t.Errorf("the endless line was kept: %v", err)
	}

	// The kept stream has a size of its own, and says when it was cut.
	f = newRun(t, recording(t, "success"), artifacts.Specification)
	f.runtime.streamCap = 100
	f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
	res := result(t, f.start(t))
	saved, err := os.ReadFile(filepath.Join(f.runtime.Data, "streams", "attempt-1.jsonl"))
	if res.Status != executors.Completed || err != nil || string(saved) != cutLine {
		t.Errorf("%s, stream %q %v", res.Status, saved, err)
	}
}

func TestEvents(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"success":           "tree started tool",
		"permission-denied": "tree started tool permission",
		"error-401":         "tree started retry",
	} {
		f := newRun(t, recording(t, name), artifacts.Specification)
		execution := f.start(t)
		result(t, execution)
		if got := strings.Join(types(observed(execution)), " "); got != want {
			t.Errorf("%s: events %q, want %q", name, got, want)
		}
	}
}

// A figure the provider never sent is printed as 0, in a run that went well too.
func TestPrintedZeroIsNoMeasurement(t *testing.T) {
	t.Parallel()
	f := newRun(t, lines(`{"type":"result","is_error":false,"total_cost_usd":0.5,"usage":{"input_tokens":7,"cache_creation_input_tokens":0}}`), artifacts.Specification)
	for _, m := range result(t, f.start(t)).Usage {
		known := m.Metric == "tokens.input" || m.Metric == "cost"
		if (m.Value != nil) != known {
			t.Errorf("%s is %s", m.Metric, m.Availability)
		}
	}
}

// What the CLI printed as 0, and everything of a run the API failed, is unavailable.
func TestUsageAvailability(t *testing.T) {
	t.Parallel()
	metrics := map[string]string{
		"tokens.input": "input_tokens", "tokens.output": "output_tokens",
		"tokens.cache_read": "cache_read_input_tokens", "tokens.cache_write": "cache_creation_input_tokens",
		"cost": "total_cost_usd", "time": "",
	}
	for _, name := range []string{"success", "adapter", "alt-provider", "cancel-sigint", "cancel-sigterm", "error-401", "error-429", "bare-no-key", "error-429-default"} {
		var meta struct {
			Usage, Cost json.RawMessage
		}
		data, err := os.ReadFile(filepath.Join("testdata", name+".meta.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &meta); err != nil {
			t.Fatal(err)
		}
		// The sanitizer's meta is the oracle: it reads the same stream on its own.
		figures := map[string]any{}
		for _, raw := range []json.RawMessage{meta.Usage, meta.Cost} {
			var seen struct{ Values map[string]any }
			if json.Unmarshal(raw, &seen) == nil {
				for key, value := range seen.Values {
					figures[key] = value
				}
			}
		}
		f := newRun(t, recording(t, name), artifacts.Specification)
		f.sandbox.hold = strings.HasPrefix(name, "cancel-")
		execution := f.start(t)
		if f.sandbox.hold {
			<-f.sandbox.proc.written
			if err := execution.Cancel(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		res := result(t, execution)
		if len(res.Usage) != len(metrics) {
			t.Errorf("%s: %d measurements", name, len(res.Usage))
		}
		for _, m := range res.Usage {
			key, known := metrics[m.Metric]
			want, reported := figures[key].(float64)
			switch {
			case !known:
				t.Errorf("%s: the metric %q", name, m.Metric)
			case m.Metric == "time":
				failed := name != "success" && name != "adapter" && name != "alt-provider" && name != "cancel-sigint"
				if (m.Availability == journal.Unavailable) != failed {
					t.Errorf("%s: time is %s", name, m.Availability)
				}
			case !reported:
				if m.Availability != journal.Unavailable || m.Value != nil {
					t.Errorf("%s: %s is %s, want unavailable", name, m.Metric, m.Availability)
				}
			case m.Value == nil || *m.Value != want:
				t.Errorf("%s: %s is %v, want %v", name, m.Metric, m.Value, want)
			case (m.Metric == "cost") != (m.Availability == journal.Estimated):
				t.Errorf("%s: %s is %s", name, m.Metric, m.Availability)
			}
		}
	}
}
