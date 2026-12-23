package macos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// No test here may call Choose on the zero value: on a Mac it opens a window in front of the person.

// standIn is a shell script in place of osascript. It runs body in a directory of its own.
func standIn(t *testing.T, body string) (Folders, string) {
	t.Helper()
	dir := t.TempDir()
	program := filepath.Join(dir, "osascript")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncd '"+dir+"' || exit 9\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return Folders{program: program, bound: 20 * time.Second}, dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pid waits for the process number a stand-in writes.
func pid(t *testing.T, path string) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		b, err := os.ReadFile(path)
		if n, bad := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && bad == nil && strings.HasSuffix(string(b), "\n") {
			return n
		}
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not start")
		}
	}
}

func gone(t *testing.T, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("process %d is still there: %v", pid, err)
	}
}

func TestTheScriptGoesOnStandardInput(t *testing.T) {
	f, dir := standIn(t, `printf '%s\n' "$@" > args; cat > stdin; printf '/x/\n'`)
	if path, err := f.Choose(context.Background()); path != "/x/" || err != nil {
		t.Fatalf("%q, %v", path, err)
	}
	if args := read(t, filepath.Join(dir, "args")); args != "-\n" {
		t.Errorf("the arguments are %q", args)
	}
	if in := read(t, filepath.Join(dir, "stdin")); in != script {
		t.Errorf("standard input is %q", in)
	}
	for _, part := range []string{"activate", "choose folder", "on error number -128"} {
		if !strings.Contains(script, part) {
			t.Errorf("the script has no %q", part)
		}
	}
}

// Only the line break osascript adds is taken off: the rest is the folder's name.
func TestAPathComesBackExactly(t *testing.T) {
	for _, want := range []string{
		"/Users/a b/c/", `/x/"q" 'r' \s $HOME/`, "/x/Проект й й/", "/x/a\nb/", "/x/ends\n/", "/x/ends \n", " /x/: \r/ ",
	} {
		f, dir := standIn(t, `cat out`)
		if err := os.WriteFile(filepath.Join(dir, "out"), []byte(want+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := f.Choose(context.Background()); got != want || err != nil {
			t.Errorf("%q, %v, want %q", got, err, want)
		}
	}
}

func TestACancelIsNoPathAndNoError(t *testing.T) {
	f, _ := standIn(t, `printf '\n'`)
	if path, err := f.Choose(context.Background()); path != "" || err != nil {
		t.Errorf("%q, %v", path, err)
	}
}

func TestAWindowThatCannotBeOpenedIsAnError(t *testing.T) {
	f, _ := standIn(t, `printf 'No user interaction allowed. (-1713)\n' >&2; printf '%05000d' 0 >&2; exit 1`)
	path, err := f.Choose(context.Background())
	if path != "" || err == nil || !strings.Contains(err.Error(), "-1713") || len(err.Error()) > 600 {
		t.Errorf("%q, %v", path, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a failure reads as one that was waited for too long: %v", err)
	}
	f = Folders{program: filepath.Join(t.TempDir(), "no")}
	if path, err := f.Choose(context.Background()); path != "" || err == nil {
		t.Errorf("without the program: %q, %v", path, err)
	}
}

func TestAWindowNobodyAnswersIsClosed(t *testing.T) {
	f, dir := standIn(t, `echo $$ > pid; exec sleep 30`)
	f.bound = 500 * time.Millisecond
	path, err := f.Choose(context.Background())
	if path != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%q, %v", path, err)
	}
	gone(t, pid(t, filepath.Join(dir, "pid")))
}

func TestTheWindowClosesWithItsContext(t *testing.T) {
	f, dir := standIn(t, `echo $$ > pid; exec sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := f.Choose(ctx); done <- err }()
	n := pid(t, filepath.Join(dir, "pid"))
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Choose goes on")
	}
	gone(t, n)
}

// A child that holds the output open does not hold Choose.
func TestAChildThatHoldsTheOutputDoesNotHang(t *testing.T) {
	f, dir := standIn(t, `sleep 20 & echo $! > child; echo $$ > pid; wait`)
	f.bound = 500 * time.Millisecond
	started := time.Now()
	_, err := f.Choose(context.Background())
	t.Cleanup(func() { _ = syscall.Kill(pid(t, filepath.Join(dir, "child")), syscall.SIGKILL) })
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 10*time.Second {
		t.Errorf("%v after %s", err, time.Since(started))
	}
	gone(t, pid(t, filepath.Join(dir, "pid")))
}
