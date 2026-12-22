package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/secrets"
)

const descriptorVariable = "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR"

// left checks that Reel holds neither the file it handed over nor the value.
func left(t *testing.T, f *fixtureRun) {
	t.Helper()
	if len(f.sandbox.command.Extra) != 1 {
		t.Fatalf("%d files handed over", len(f.sandbox.command.Extra))
	}
	if _, err := f.sandbox.command.Extra[0].Stat(); err == nil {
		t.Error("the end the CLI reads from stayed open")
	}
	if len(f.store.given) != 1 || slices.ContainsFunc(f.store.given[0], func(b byte) bool { return b != 0 }) {
		t.Error("the value was not cleared")
	}
}

// The check reads no value; the value is read right before the CLI starts, and nobody else gets it.
func TestTokenIsReadOnlyAtStart(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Change)
	if err := f.runtime.Validate(context.Background(), f.request); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.store.calls, []string{"SavedAt claude-code"}) {
		t.Errorf("the check asked %q", f.store.calls)
	}

	f.store.calls = nil
	var gitBefore, startedBefore bool
	f.store.onRead = func() {
		f.sandbox.mu.Lock()
		defer f.sandbox.mu.Unlock()
		gitBefore, startedBefore = len(f.sandbox.limits) > 0, f.sandbox.proc != nil
	}
	result(t, f.start(t))
	if !slices.Equal(f.store.calls, []string{"SavedAt claude-code", "Read claude-code"}) || !gitBefore || startedBefore {
		t.Errorf("asked %q; read after git %v, after the start %v", f.store.calls, gitBefore, startedBefore)
	}

	token := string(f.store.value)
	if f.sandbox.handed != token {
		t.Error("the CLI did not read the token from its file")
	}
	if !slices.Contains(f.sandbox.command.Env, descriptorVariable+"=3") {
		t.Error("the CLI is not told where the token is")
	}
	for _, text := range append(append([]string{string(f.sandbox.prompt)}, f.sandbox.command.Env...), f.sandbox.command.Args...) {
		if strings.Contains(text, token[13:]) {
			t.Error("the token is in the environment, the arguments or the prompt")
		}
	}
	// The last short command took the change, after the CLI.
	if f.sandbox.handedToGit != 0 || slices.ContainsFunc(f.sandbox.runEnv, func(pair string) bool { return strings.HasPrefix(pair, descriptorVariable+"=") }) {
		t.Error("git was told of the token")
	}
	left(t, f)

	f = newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.startErr = errors.New("cannot start")
	if _, err := f.runtime.Start(context.Background(), f.request); err == nil {
		t.Fatal("started")
	}
	left(t, f)
}

// descriptors counts what this process holds open.
func descriptors() (n int) {
	var stat syscall.Stat_t
	for fd := range 1024 {
		if syscall.Fstat(fd, &stat) == nil {
			n++
		}
	}
	return n
}

// Not parallel: it counts the open descriptors of the whole process.
func TestNoUsableTokenNoAttempt(t *testing.T) {
	const day = 24 * time.Hour
	const commands = "`claude setup-token`, then `security add-generic-password -U -s reel.node-token -a claude-code -w`"
	ago := func(age time.Duration) func(*fixtureRun) {
		return func(f *fixtureRun) { f.store.saved = time.Now().Add(-age) }
	}
	value := func(v string) func(*fixtureRun) {
		return func(f *fixtureRun) { f.store.value = []byte(v) }
	}
	broken := errors.New("the keychain did not answer")
	token := fakeToken()
	// The first pipe of a process brings descriptors of the runtime's own.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	w.Close()
	for name, c := range map[string]struct {
		change func(*fixtureRun)
		kind   executors.ErrorKind
		says   string
	}{
		"no store":                {func(f *fixtureRun) { f.runtime.Secrets = nil }, executors.Configuration, ""},
		"missing":                 {func(f *fixtureRun) { f.store.savedErr = fmt.Errorf("store: %w", secrets.ErrMissing) }, executors.Authentication, commands},
		"gone before the start":   {func(f *fixtureRun) { f.store.readErr = fmt.Errorf("store: %w", secrets.ErrMissing) }, executors.Authentication, commands},
		"expired":                 {ago(361 * day), executors.Authentication, commands},
		"ends before the attempt": {ago(360*day - 30*time.Minute), executors.Authentication, commands},
		"saved in the future":     {ago(-2 * day), executors.Authentication, commands},
		"empty":                   {value(""), executors.Authentication, commands},
		"truncated":               {value(token[:20]), executors.Authentication, commands},
		"half of one":             {value(token[:54]), executors.Authentication, "cut short (paste it as one line)"},
		"a character too short":   {value(token[:89]), executors.Authentication, commands},
		"an API key":              {value(strings.Replace(token, "oat01", "api03", 1)), executors.Authentication, commands},
		"a space after":           {value(token + " "), executors.Authentication, commands},
		"a second line":           {value(token + "\nmore"), executors.Authentication, commands},
		"a word before":           {value("token " + token), executors.Authentication, commands},
		"too long":                {value(token + strings.Repeat("a", 100_000)), executors.Authentication, commands},
		"the store, at the check": {func(f *fixtureRun) { f.store.savedErr = broken }, executors.Configuration, broken.Error()},
		"the store, at the start": {func(f *fixtureRun) { f.store.readErr = broken }, executors.Configuration, broken.Error()},
	} {
		f := newRun(t, recording(t, "success"), artifacts.Specification)
		c.change(f)
		before := descriptors()
		execution, err := f.runtime.Start(context.Background(), f.request)
		var refusal *Error
		if execution != nil || !errors.As(err, &refusal) || refusal.Failure.Kind != c.kind {
			t.Errorf("%s: %v, want %s", name, err, c.kind)
			if execution != nil {
				result(t, execution)
			}
			continue
		}
		if !strings.Contains(refusal.Failure.Message, c.says) || strings.Contains(err.Error(), token[13:]) {
			t.Errorf("%s: says %q", name, refusal.Failure.Message)
		}
		if f.sandbox.proc != nil {
			t.Errorf("%s: the CLI was started", name)
		}
		if after := descriptors(); after > before {
			t.Errorf("%s: %d descriptors left open", name, after-before)
		}
		if slices.ContainsFunc(f.store.given, func(v []byte) bool { return slices.ContainsFunc(v, func(b byte) bool { return b != 0 }) }) {
			t.Errorf("%s: the value was not cleared", name)
		}
	}

	// The shortest that is taken for whole.
	shortest := newRun(t, recording(t, "success"), artifacts.Specification)
	shortest.store.value = []byte(token[:90])
	result(t, shortest.start(t))

	// Close to its end, a token still runs.
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.store.saved = time.Now().Add(-360*day + 2*time.Hour)
	result(t, f.start(t))
}
