package local

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// followedVar makes the test binary stand for a next under a follower.
const followedVar = "REEL_TEST_FOLLOWED"

// said collects what a child writes.
type said struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// follow is a next of another commit: it says what it was given and what a program it starts is
// given, and ends with the follower. Told to be deaf, it ends neither then nor on SIGTERM.
func follow(mode string) int {
	f, ok, err := FromFollower()
	if err != nil {
		fmt.Fprintln(os.Stderr, "reel:", err)
		return 1
	}
	if !ok {
		return 3
	}
	if mode == "deaf" {
		signal.Ignore(syscall.SIGTERM)
		fmt.Println("given")
		time.Sleep(time.Minute)
		return 0
	}
	// A shell, since a Go program may open a descriptor 3 of its own. The look is in a shell inside, since
	// that of Linux ends where the descriptor is closed.
	child, err := exec.Command("/bin/sh", "-c", `env; if ( : <&3 ) 2>/dev/null; then echo "descriptor 3 is open"; fi`).CombinedOutput()
	if err != nil {
		fmt.Fprintln(os.Stderr, "the shell:", err)
		return 4
	}
	fmt.Printf("token=%s args=%q env=%q\nchild: %s\ngiven\n", f.Token, os.Args[1:], os.Environ(), child)
	<-f.Gone
	fmt.Println("gone")
	return 0
}

func followedChild(t *testing.T, mode, token string) (*Followed, *said) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(followedVar, mode)
	out := &said{}
	f, err := RunFollowed(StartFollowed{Program: self, Args: []string{"serve", "--next"}, Token: token, Stdout: out, Stderr: out})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Kill)
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), "given\n"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it says nothing:", out.String())
		}
	}
	return f, out
}

// The token is given on the descriptor alone: not in the environment, not in the arguments, and no
// program the next starts gets it, the descriptor or the variable.
func TestAFollowedBuildKeepsItsToken(t *testing.T) {
	t.Setenv("MAKEFLAGS", "w")
	t.Setenv("MAKELEVEL", "1")
	t.Setenv("MFLAGS", "-w")
	f, out := followedChild(t, "say", "SECRETTOKEN")
	f.Stop(20 * time.Second)
	text := out.String()
	if !strings.Contains(text, "token=SECRETTOKEN ") || strings.Count(text, "SECRETTOKEN") != 1 {
		t.Error(text)
	}
	for _, kept := range []string{FollowVar + "=", "MAKEFLAGS=", "MAKELEVEL=", "MFLAGS=", "descriptor 3 is open"} {
		if strings.Contains(text, kept) {
			t.Error("it has", kept, text)
		}
	}
}

// What crosses from a follower to a next of another commit. A change that fails here would leave a
// newer next that does not know its follower.
func TestTheFollowersContractIsPinned(t *testing.T) {
	if FollowVar != "REEL_FOLLOWED" || followFD != 3 {
		t.Error(FollowVar, followFD)
	}
	// The first line is the token, and the end of the stream says that the follower is gone.
	f, gone, err := followerFrom(strings.NewReader("tok\n"))
	if err != nil || f != "tok" {
		t.Fatal(f, err)
	}
	select {
	case <-gone:
	case <-time.After(20 * time.Second):
		t.Error("the end is not heard")
	}
	read, write := io.Pipe()
	defer write.Close()
	go func() { _, _ = io.WriteString(write, "tok\nsomething a newer follower says\n") }()
	_, gone, err = followerFrom(read)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-gone:
		t.Error("gone while the follower is there")
	case <-time.After(100 * time.Millisecond):
	}
	for _, line := range []string{"", "\n", strings.Repeat("a", 300) + "\n", "cut off"} {
		if _, _, err := followerFrom(strings.NewReader(line)); err == nil {
			t.Errorf("%q is taken for a token", line)
		}
	}
}

// Stop ends the build and, when it does not end by itself, kills it.
func TestStopOfAFollowedBuild(t *testing.T) {
	f, out := followedChild(t, "say", "tok")
	f.Stop(20 * time.Second)
	if !strings.Contains(out.String(), "gone") && f.Why() == "" {
		t.Error("it did not hear of the end:", out.String())
	}
	f, _ = followedChild(t, "deaf", "tok")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go f.Stop(100 * time.Millisecond)
	select {
	case <-f.Done:
	case <-ctx.Done():
		t.Error("it is not killed")
	}
}
