package claudecode

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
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

// What a caller can tell from a start that failed.
func TestAStartThatFails(t *testing.T) {
	t.Parallel()
	left, broken := errors.New("a process is left"), errors.New("cannot start")
	treeFails := func(_ context.Context, args []string) error {
		if slices.Contains(args, "add") {
			return errors.New("error: 'x' does not have a commit checked out")
		}
		return nil
	}
	for name, c := range map[string]struct {
		change func(f *fixtureRun, cancel context.CancelFunc)
		kind   executors.ErrorKind
		is     []error
		kept   bool
	}{
		"the launch": {func(f *fixtureRun, _ context.CancelFunc) { f.sandbox.startErr = broken }, executors.Configuration, []error{broken}, false},
		"the tree":   {func(f *fixtureRun, _ context.CancelFunc) { f.sandbox.git = treeFails }, executors.Validation, nil, false},
		"a stop":     {func(f *fixtureRun, _ context.CancelFunc) { f.sandbox.startErr, f.sandbox.stopErr = broken, left }, executors.Unknown, []error{workspace.ErrAlive, left}, true},
		"the ctx, in git": {func(f *fixtureRun, cancel context.CancelFunc) {
			f.sandbox.git = func(ctx context.Context, _ []string) error { cancel(); return ctx.Err() }
		}, executors.Cancelled, []error{context.Canceled}, false},
		"the ctx, in the check": {func(f *fixtureRun, cancel context.CancelFunc) {
			f.store.onSavedAt, f.store.savedErr = cancel, context.Canceled
		}, executors.Cancelled, []error{context.Canceled}, false},
	} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		c.change(f, cancel)
		execution, err := f.runtime.Start(ctx, f.request)
		var refusal *Error
		if execution != nil || !errors.As(err, &refusal) || refusal.Failure.Kind != c.kind {
			t.Errorf("%s: %v, want %s", name, err, c.kind)
		}
		for _, is := range c.is {
			if !errors.Is(err, is) {
				t.Errorf("%s: %v is not %v", name, err, is)
			}
		}
		if errors.Is(err, workspace.ErrAlive) != c.kept {
			t.Errorf("%s: alive %v", name, errors.Is(err, workspace.ErrAlive))
		}
		_, err = os.Stat(filepath.Join(f.runtime.Data, "state", "attempt-1"))
		if c.kept != (err == nil) {
			t.Errorf("%s: the state directory: %v", name, err)
		}
	}
}

// git runs what the tree tells it to, so a person and the limit must reach it.
func TestCancelAndLimitReachGit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		cancel  bool
		stopErr error
		status  executors.Status
		kind    executors.ErrorKind
	}{
		"cancelled":       {cancel: true, status: executors.Stopped},
		"out of time":     {status: executors.Failed, kind: executors.Timeout},
		"and left behind": {cancel: true, stopErr: errors.New("left"), status: executors.Undetermined, kind: executors.Unknown},
	} {
		f := newRun(t, recording(t, "success"), artifacts.Change)
		f.sandbox.act = func(tree, state string) {
			write(t, filepath.Join(tree, "note.txt"), "torch\n")
			outputs(t, map[string]string{"change.md": "Changed.\n"})(tree, state)
		}
		stalled := make(chan struct{})
		var once sync.Once
		f.sandbox.git = func(ctx context.Context, args []string) error {
			if !slices.Contains(args, "diff") {
				return nil
			}
			once.Do(func() { close(stalled) })
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return errors.New("nothing ended git")
			}
		}
		if !c.cancel {
			f.runtime.Timeout, f.runtime.atLeast = time.Second, time.Millisecond
		}
		execution := f.start(t)
		if c.cancel {
			<-stalled
			f.sandbox.mu.Lock()
			f.sandbox.stopErr = c.stopErr
			f.sandbox.mu.Unlock()
			ctx, done := context.WithTimeout(context.Background(), 3*time.Second)
			if err := execution.Cancel(ctx); (err != nil) != (c.stopErr != nil) {
				t.Errorf("%s: Cancel = %v", name, err)
			}
			done()
		}
		res := result(t, execution)
		if res.Status != c.status || res.Failure.Kind != c.kind || res.Artifact != nil {
			t.Errorf("%s: %s %q %q, want %s %q", name, res.Status, res.Failure.Kind, res.Failure.Message, c.status, c.kind)
		}
	}

	// git has its minute even when the CLI used the whole time.
	f := newRun(t, recording(t, "success"), artifacts.Change)
	f.sandbox.hold, f.runtime.Timeout = true, 200*time.Millisecond
	f.sandbox.act = func(tree, state string) {
		write(t, filepath.Join(tree, "note.txt"), "torch\n")
		outputs(t, map[string]string{"change.md": "Changed.\n"})(tree, state)
	}
	if res := result(t, f.start(t)); res.Status != executors.Completed {
		t.Errorf("after the limit: %s %q %q", res.Status, res.Failure.Kind, res.Failure.Message)
	}
}

// A tool may leave directories nobody can empty, as Go's module cache does.
func TestStateIsRemoved(t *testing.T) {
	t.Parallel()
	outside := realDir(t)
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o700) })
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.act = func(_, state string) {
		locked := filepath.Join(state, "gocache", "mod")
		write(t, filepath.Join(locked, "deep", "a.go"), "package a\n")
		if err := errors.Join(os.Symlink(outside, filepath.Join(state, "link")),
			os.Chmod(filepath.Join(locked, "deep"), 0o555), os.Chmod(locked, 0o555)); err != nil {
			t.Error(err)
		}
	}
	execution := f.start(t)
	result(t, execution)
	if _, err := os.Lstat(filepath.Join(f.runtime.Data, "state", "attempt-1")); !os.IsNotExist(err) {
		t.Errorf("the state directory stayed: %v", err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("a link was followed: %v %v", info.Mode(), err)
	}
	if slices.Contains(types(observed(execution)), "state") {
		t.Error("an event for a directory that is gone")
	}

	// What cannot be removed is said, and the result stands. Root removes it all the same.
	if os.Geteuid() == 0 {
		return
	}
	f = newRun(t, recording(t, "success"), artifacts.Specification)
	states := filepath.Join(f.runtime.Data, "state")
	t.Cleanup(func() { _ = os.Chmod(states, 0o700) })
	f.sandbox.act = func(tree, state string) {
		outputs(t, map[string]string{"specification.md": "# Spec\n"})(tree, state)
		if err := os.Chmod(states, 0o500); err != nil {
			t.Error(err)
		}
	}
	execution = f.start(t)
	res := result(t, execution)
	if res.Status != executors.Completed || !slices.Contains(types(observed(execution)), "state") {
		t.Errorf("%s, no event about what stayed", res.Status)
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
	// First and on its own: nothing below keeps it from being reached.
	t.Run("the token", theTokenIsNotKept)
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

// theTokenIsNotKept: the token the CLI was handed, said back by whatever way, reaches nothing that
// is kept or told.
func theTokenIsNotKept(t *testing.T) {
	// said is checked for every part of the token that is its own.
	said := func(f *fixtureRun, text string) bool { return strings.Contains(text, string(f.store.value[13:40])) }
	kept := func(f *fixtureRun, name string) {
		t.Helper()
		_ = filepath.WalkDir(f.runtime.Data, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if data, _ := os.ReadFile(path); said(f, string(data)) {
					t.Errorf("%s: %s holds the token", name, filepath.Base(path))
				}
			}
			return nil
		})
	}

	f := newRun(t, nil, artifacts.Specification)
	f.sandbox.echo = func(token string) []byte {
		return lines(
			`{"type":"system","subtype":"init","model":"m","claude_code_version":"1"}`,
			`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"echo `+token+`"}}]}}`,
			`not JSON `+token,
			`{"type":"result","is_error":true,"api_error_status":500,"terminal_reason":"api_error","result":"bad `+token+`"}`,
		)
	}
	execution := f.start(t)
	res := result(t, execution)
	if f.sandbox.handed != string(f.store.value) {
		t.Fatal("the CLI was not handed the token")
	}
	if res.Status != executors.Failed || res.Failure.Message == "" || said(f, res.Failure.Message) {
		t.Errorf("in the stream: %s %q", res.Status, res.Failure.Kind)
	}
	for _, e := range observed(execution) {
		if said(f, e.Message) {
			t.Errorf("the %s event holds the token", e.Type)
		}
	}
	kept(f, "in the stream")

	f = newRun(t, nil, artifacts.Specification)
	f.sandbox.startErr = errors.New("cannot start with " + string(f.store.value))
	_, err := f.runtime.Start(context.Background(), f.request)
	var refusal *Error
	if !errors.As(err, &refusal) || said(f, refusal.Failure.Message) || said(f, err.Error()) {
		t.Error("the refusal of a start holds the token")
	}
	kept(f, "in an error")

	for name, output := range map[string]artifacts.Kind{"in the result": artifacts.Specification, "in the code": artifacts.Change} {
		f := newRun(t, nil, output)
		f.sandbox.echo = func(token string) []byte {
			if output == artifacts.Change {
				write(t, filepath.Join(f.request.Tree, "config.txt"), "token="+token+"\n")
				write(t, filepath.Join(f.sandbox.limits[len(f.sandbox.limits)-1].State, "out", "change.md"), "Added.\n")
			} else {
				write(t, filepath.Join(f.sandbox.limits[len(f.sandbox.limits)-1].State, "out", "specification.md"), token)
			}
			return recording(t, "success")
		}
		res := result(t, f.start(t))
		if f.sandbox.handed == "" {
			t.Fatalf("%s: the CLI was not handed the token", name)
		}
		if res.Status != executors.Failed || res.Failure.Kind != executors.Validation || res.Artifact != nil || said(f, res.Failure.Message) {
			t.Errorf("%s: %s %q", name, res.Status, res.Failure.Kind)
		}
		kept(f, name)
	}
}
