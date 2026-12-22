package claudecode

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A cancel is true only when every process is proved gone.
func TestUnprovenStopIsUnknown(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		deaf    bool
		stopErr error
		status  executors.Status
	}{
		"interrupted":           {status: executors.Stopped},
		"deaf to the interrupt": {deaf: true, status: executors.Stopped},
		"a process stays":       {stopErr: errors.New("a process is left"), status: executors.Undetermined},
	} {
		f := newRun(t, recording(t, "cancel-sigint"), artifacts.Specification)
		f.sandbox.hold, f.sandbox.deaf, f.sandbox.stopErr = true, c.deaf, c.stopErr
		// A file there proves nothing while something may still be writing it.
		f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Half\n"})
		execution := f.start(t)
		err := execution.Cancel(context.Background())
		if (err != nil) != (c.stopErr != nil) {
			t.Errorf("%s: Cancel = %v", name, err)
		}
		if again := execution.Cancel(context.Background()); (again != nil) != (c.stopErr != nil) {
			t.Errorf("%s: a second Cancel = %v", name, again)
		}
		res := result(t, execution)
		if res.Status != c.status || res.Artifact != nil {
			t.Errorf("%s: %s %q with %d bytes, want %s", name, res.Status, res.Failure.Kind, len(res.Artifact), c.status)
		}
		if !f.sandbox.interrupted || f.sandbox.stops == 0 {
			t.Errorf("%s: interrupted %v, stopped %d times", name, f.sandbox.interrupted, f.sandbox.stops)
		}
		observed(execution)
	}

	// An attempt that had completed stays completed.
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.hold, f.sandbox.act = true, outputs(t, map[string]string{"specification.md": "# Spec\n"})
	execution := f.start(t)
	<-f.sandbox.proc.written
	waitFor(t, execution, "tool")
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Completed {
		t.Errorf("after its result line: %s %q", res.Status, res.Failure.Kind)
	}

	// Its own time running out is a failure, and unknown when the stop is not proved.
	for _, stopErr := range []error{nil, errors.New("left")} {
		f := newRun(t, recording(t, "error-429-default"), artifacts.Specification)
		f.sandbox.hold, f.sandbox.stopErr, f.runtime.Timeout = true, stopErr, 200*time.Millisecond
		res := result(t, f.start(t))
		if stopErr == nil && (res.Status != executors.Failed || res.Failure.Kind != executors.Timeout) || stopErr != nil && res.Status != executors.Undetermined {
			t.Errorf("out of time, stop %v: %s %q", stopErr, res.Status, res.Failure.Kind)
		}
	}
}

func waitFor(t *testing.T, execution executors.Execution, kind string) {
	t.Helper()
	for {
		select {
		case event, open := <-execution.Observe():
			if !open {
				t.Fatalf("no %s event", kind)
			}
			if event.Type == kind {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s event", kind)
		}
	}
}

// The recorded runs exit 0 or with a success subtype; neither says that work was done.
func TestExitZeroWithoutArtifact(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		recording string
		output    artifacts.Kind
		files     map[string]string
		kind      executors.ErrorKind
	}{
		"nothing written":   {"success", artifacts.Specification, nil, executors.MissingArtifact},
		"another file":      {"success", artifacts.Specification, map[string]string{"notes.md": "x"}, executors.MissingArtifact},
		"an empty file":     {"success", artifacts.Specification, map[string]string{"specification.md": ""}, executors.MissingArtifact},
		"refused":           {"permission-denied", artifacts.Specification, nil, executors.Permission},
		"no change at all":  {"success", artifacts.Change, map[string]string{"change.md": "Done.\n"}, executors.MissingArtifact},
		"refused a change":  {"permission-denied", artifacts.Change, map[string]string{"change.md": "Done.\n"}, executors.Permission},
		"no summary of one": {"success", artifacts.Change, map[string]string{"change.md": " \n"}, executors.MissingArtifact},
	} {
		f := newRun(t, recording(t, c.recording), c.output)
		f.sandbox.act = outputs(t, c.files)
		res := result(t, f.start(t))
		if res.Status != executors.Failed || res.Failure.Kind != c.kind || res.Artifact != nil {
			t.Errorf("%s: %s %q %q, want %s", name, res.Status, res.Failure.Kind, res.Failure.Message, c.kind)
		}
	}
}

// Nobody reading the events must not stop the CLI or hold the result back.
func TestSlowObserverDoesNotBlock(t *testing.T) {
	t.Parallel()
	use := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"true"}}]}}`
	stream := []byte(strings.Repeat(use+"\n", 20000) + string(recording(t, "success")))
	f := newRun(t, stream, artifacts.Specification)
	f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
	execution := f.start(t)
	res := result(t, execution)
	if res.Status != executors.Completed {
		t.Fatalf("%s %q %q", res.Status, res.Failure.Kind, res.Failure.Message)
	}
	// Read late, the channel still begins with the tree and ends.
	events := observed(execution)
	if len(events) == 0 || events[0].Type != "tree" || events[0].Message != res.TreeHash || res.TreeHash == "" {
		t.Errorf("first event %v of %d, tree %q", events[:min(1, len(events))], len(events), res.TreeHash)
	}
}

// Keys are put together here, so that no file of the repository holds one.
func TestSecretsNeverReachDisk(t *testing.T) {
	t.Parallel()
	key := "sk-" + "ant-" + "api03-" + strings.Repeat("Ab1_", 12)
	holds := func(data []byte) bool { return strings.Contains(string(data), key[:30]) }
	stream := lines(
		`{"type":"system","subtype":"init","model":"m","claude_code_version":"1"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"export K=`+key+`"}}]}}`,
		`not JSON `+key,
		`{"type":"system","subtype":"api_retry","error":"`+key+`","error_status":429,"attempt":1}`,
		`{"type":"result","is_error":true,"api_error_status":500,"terminal_reason":"api_error","result":"bad key `+key+`"}`,
	)
	f := newRun(t, stream, artifacts.Specification)
	execution := f.start(t)
	res := result(t, execution)
	if res.Status != executors.Failed || holds([]byte(res.Failure.Message)) || res.Failure.Message == "" {
		t.Errorf("failure %q %q", res.Failure.Kind, res.Failure.Message)
	}
	events := observed(execution)
	for _, e := range events {
		if holds([]byte(e.Message)) {
			t.Errorf("the %s event holds the key", e.Type)
		}
	}
	saved, err := os.ReadFile(filepath.Join(f.runtime.Data, "streams", "attempt-1.jsonl"))
	if err != nil || !strings.Contains(string(saved), "[redacted]") {
		t.Fatalf("the stream was not kept redacted: %v", err)
	}
	_ = filepath.WalkDir(f.runtime.Data, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			data, _ := os.ReadFile(path)
			if holds(data) {
				t.Errorf("%s holds the key", filepath.Base(path))
			}
			if info, _ := d.Info(); info.Mode().Perm() != 0o600 {
				t.Errorf("%s is %v", filepath.Base(path), info.Mode())
			}
		}
		return nil
	})

	// In a result file, and in code the node wrote, whatever form the patch takes.
	for name, c := range map[string]struct {
		output artifacts.Kind
		act    func(tree, state string)
	}{
		"in the result": {artifacts.Specification, outputs(t, map[string]string{"specification.md": "key: " + key})},
		"in the code": {artifacts.Change, func(tree, state string) {
			write(t, filepath.Join(tree, "config.txt"), "key="+key+"\n")
			outputs(t, map[string]string{"change.md": "Added.\n"})(tree, state)
		}},
		"in a file the patch keeps as bytes": {artifacts.Change, func(tree, state string) {
			write(t, filepath.Join(tree, "config.txt"), "caf\xe9 key="+key+"\n")
			outputs(t, map[string]string{"change.md": "Added.\n"})(tree, state)
		}},
	} {
		f := newRun(t, recording(t, "success"), c.output)
		f.sandbox.act = c.act
		res := result(t, f.start(t))
		if res.Status != executors.Failed || res.Failure.Kind != executors.Validation || res.Artifact != nil || holds([]byte(res.Failure.Message)) {
			t.Errorf("%s: %s %q %q", name, res.Status, res.Failure.Kind, res.Failure.Message)
		}
	}
}
