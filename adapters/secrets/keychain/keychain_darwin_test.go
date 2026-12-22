package keychain

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/secrets"
)

// security runs the real tool on a keychain of the test. It is never run without one.
func security(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
		t.Fatalf("security %s: %v %s", args[0], err, out)
	}
}

// testKeychain makes a keychain of its own. It never locks by itself: reading a locked one asks
// the person on screen.
func testKeychain(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.keychain-db")
	security(t, "create-keychain", "-p", "x", path)
	t.Cleanup(func() { security(t, "delete-keychain", path) })
	security(t, "set-keychain-settings", path)
	return path
}

// stub stands for security where the real one cannot be made to answer so.
func stub(t *testing.T, script string) Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "security")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Store{keychain: "no.keychain", program: path, bound: 10 * time.Second}
}

func TestStoreRefusals(t *testing.T) {
	ctx := context.Background()
	const name = secrets.ClaudeCode
	// Made up, and of no shape anything knows.
	const value = "lantern-under-the-stairs"

	t.Run("a keychain", func(t *testing.T) {
		s := Store{keychain: testKeychain(t)}
		save := func(value string) {
			security(t, "add-generic-password", "-U", "-s", "reel.node-token", "-a", string(name), "-w", value, s.keychain)
		}
		if _, err := s.SavedAt(ctx, name); !errors.Is(err, secrets.ErrMissing) {
			t.Errorf("nothing saved: %v", err)
		}
		if _, err := s.Read(ctx, name); !errors.Is(err, secrets.ErrMissing) {
			t.Errorf("nothing saved: %v", err)
		}
		before := time.Now().Truncate(time.Second)
		save(value)
		first, err := s.SavedAt(ctx, name)
		if err != nil || first.Before(before) || first.After(time.Now()) {
			t.Errorf("saved at %v, %v", first, err)
		}
		if got, err := s.Read(ctx, name); err != nil || string(got) != value {
			t.Errorf("read %q, %v", got, err)
		}
		for _, other := range []secrets.Name{"", "claude", "other"} {
			if got, err := s.Read(ctx, other); err == nil {
				t.Errorf("under the name %q: %q", other, got)
			}
		}
		// The date has whole seconds.
		time.Sleep(1100 * time.Millisecond)
		save(value + "-again")
		if second, err := s.SavedAt(ctx, name); err != nil || !second.After(first) {
			t.Errorf("replaced: saved at %v after %v, %v", second, first, err)
		}
		if got, err := s.Read(ctx, name); err != nil || string(got) != value+"-again" {
			t.Errorf("replaced: read %q, %v", got, err)
		}
	})

	t.Run("what is asked", func(t *testing.T) {
		t.Setenv("REEL_CANARY", "1")
		said := filepath.Join(t.TempDir(), "said")
		s := stub(t, `{ echo "$@"; /usr/bin/env; /bin/cat; } >> '`+said+`'; printf "%s\n" '    "mdat"<timedate>=0x00  "20300102030405Z\000"'`)
		at, err := s.SavedAt(ctx, name)
		if err != nil || !at.Equal(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)) {
			t.Errorf("saved at %v, %v", at, err)
		}
		if _, err := s.Read(ctx, name); err != nil {
			t.Error(err)
		}
		got, err := os.ReadFile(said)
		if err != nil {
			t.Fatal(err)
		}
		asked := "find-generic-password -s reel.node-token -a claude-code"
		if !strings.Contains(string(got), asked+" no.keychain\n") || !strings.Contains(string(got), asked+" -w no.keychain\n") {
			t.Errorf("asked:\n%s", got)
		}
		if strings.Contains(string(got), "REEL_CANARY") || !strings.Contains(string(got), "HOME="+os.Getenv("HOME")+"\n") {
			t.Errorf("the environment:\n%s", got)
		}
	})

	for what, c := range map[string]struct {
		script  string
		missing bool
		// readOnly marks what only asking for the date can find wrong.
		dateOnly bool
	}{
		"exits oddly":                    {script: `exit 51`},
		"fails after the value":          {script: `echo ` + value + `; echo ` + value + ` >&2; exit 1`},
		"nothing saved, after the value": {script: `echo ` + value + `; exit 44`, missing: true},
		"is killed":                      {script: `echo ` + value + `; kill -9 $$`},
		"no date":                        {script: `printf "%s\n" '    "cdat"<timedate>=0x00  "20300102030405Z\000"'; echo ` + value, dateOnly: true},
		"a date nobody can read":         {script: `printf "%s\n" '    "mdat"<timedate>=0x00  "20309902030405Z\000"'`, dateOnly: true},
		"a date in another attribute":    {script: `printf "%s\n" '    "icmt"<blob>="mdat"<timedate>=0x00  "20300102030405Z\000""'`, dateOnly: true},
		// More than the one array the answer is read into.
		"says too much": {script: `i=0; while [ $i -lt 400 ]; do echo '` + value + `'; i=$((i+1)); done`},
	} {
		t.Run(what, func(t *testing.T) {
			s := stub(t, c.script)
			_, errDate := s.SavedAt(ctx, name)
			errs := []error{errDate}
			if !c.dateOnly {
				got, err := s.Read(ctx, name)
				if len(got) != 0 {
					t.Errorf("a value of a failed read: %q", got)
				}
				errs = append(errs, err)
			}
			for _, err := range errs {
				if err == nil || errors.Is(err, secrets.ErrMissing) != c.missing || strings.Contains(err.Error(), value) {
					t.Errorf("%v", err)
				}
			}
		})
	}

	// A locked keychain waits for the person. With the second one a child keeps the output open.
	for what, script := range map[string]string{"hangs": `echo ` + value + `; exec sleep 30`, "leaves a child": `echo ` + value + `; sleep 5; true`} {
		t.Run(what, func(t *testing.T) {
			s := stub(t, script)
			s.bound = 500 * time.Millisecond
			start := time.Now()
			got, err := s.Read(ctx, name)
			if err == nil || got != nil || errors.Is(err, secrets.ErrMissing) || strings.Contains(err.Error(), value) {
				t.Errorf("%q, %v", got, err)
			}
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("waited %v", took)
			}
		})
	}

	t.Run("the caller gives up", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		if _, err := stub(t, `exec sleep 30`).SavedAt(ctx, name); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%v", err)
		}
	})

	if bound := (Store{}).limit(); bound != 10*time.Second {
		t.Errorf("the bound is %v", bound)
	}
}
