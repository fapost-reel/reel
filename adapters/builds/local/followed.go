package local

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The contract of a follower ("make follow") and the next it runs. The two may be of different
// commits, so it is small, only grows, and followed_test.go pins it.
//
// The follower runs the build's program, sets FollowVar and hands it one pipe on descriptor 3: the
// first line is the token of the page, the same for each build, so that an open page stays signed in.
// The end of the stream says that the follower is gone. A newer follower may write further lines. It
// asks over the data folder's socket whether the next may stop (daemon.Client.StopIfIdle).
const (
	// FollowVar is "1" where the process was started by a follower.
	FollowVar = "REEL_FOLLOWED"
	followFD  = 3
	// tokenLimit is longer than any token, so that another thing on the descriptor is not taken for one.
	tokenLimit = 256
)

// StartFollowed is what a followed build is started with.
type StartFollowed struct {
	Program        string
	Args           []string
	Token          string
	Stdout, Stderr io.Writer
}

// Followed is a build that runs under a follower.
type Followed struct {
	// Done is closed once the process has ended and all it wrote is read.
	Done <-chan struct{}

	cmd  *exec.Cmd
	out  *output
	err  error
	into *os.File
}

// RunFollowed starts the build in a group of processes of its own, so that what the terminal sends
// to the follower does not reach it: the follower says when it ends.
func RunFollowed(s StartFollowed) (*Followed, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	// A pipe takes this much at once, so the build finds it there.
	if _, err := io.WriteString(write, s.Token+"\n"); err != nil {
		return nil, errors.Join(err, read.Close(), write.Close())
	}
	out := &output{}
	cmd := exec.Command(s.Program, s.Args...)
	// The follower may run under make, whose settings are not for what next runs.
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "MAKEFLAGS" || name == "MAKELEVEL" || name == "MFLAGS"
	}), FollowVar+"=1")
	cmd.ExtraFiles = []*os.File{read}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = out.tee(s.Stdout), out.tee(s.Stderr)
	cmd.WaitDelay = time.Second
	err = cmd.Start()
	_ = read.Close()
	if err != nil {
		return nil, errors.Join(err, write.Close())
	}
	done := make(chan struct{})
	f := &Followed{Done: done, cmd: cmd, out: out, into: write}
	go func() {
		err := cmd.Wait()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		f.err = err
		// It may have ended by itself, with nobody to call Stop.
		_ = write.Close()
		close(done)
	}()
	return f, nil
}

// Stop says that the follower is gone and asks the build to end, and kills it with its group when it
// has not within grace. It returns once the build is gone.
func (f *Followed) Stop(grace time.Duration) {
	_ = f.into.Close()
	_ = f.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-f.Done:
	case <-time.After(grace):
		f.Kill()
		<-f.Done
	}
}

// Kill ends the build and what it left in its group.
func (f *Followed) Kill() { _ = syscall.Kill(-f.cmd.Process.Pid, syscall.SIGKILL) }

// Pid is the build's process.
func (f *Followed) Pid() int { return f.cmd.Process.Pid }

// Why is how a build that is Done ended, from what it wrote. A one-time link is not repeated.
func (f *Followed) Why() string {
	how := "it ended"
	if f.err != nil {
		how = "it ended with " + f.err.Error()
	}
	if said := f.out.reason(); said != "" && !strings.Contains(said, "/enter?code=") {
		how += ": " + said
	}
	return how
}

// Follower is a followed build's end of the contract.
type Follower struct {
	// Token is that of the page.
	Token string
	// Gone is closed when the follower is gone.
	Gone <-chan struct{}
}

// FromFollower is the follower that started this process; ok is false when none did. It takes the
// variable out of the environment and keeps the descriptor from every program this one starts.
func FromFollower() (f *Follower, ok bool, err error) {
	if os.Getenv(FollowVar) == "" {
		return nil, false, nil
	}
	_ = os.Unsetenv(FollowVar)
	syscall.CloseOnExec(followFD)
	token, gone, err := followerFrom(os.NewFile(followFD, "from the follower"))
	if err != nil {
		return nil, false, err
	}
	return &Follower{token, gone}, true, nil
}

// followerFrom reads the token and then waits for the end.
func followerFrom(from io.Reader) (token string, gone <-chan struct{}, err error) {
	r := bufio.NewReaderSize(from, tokenLimit)
	line, err := r.ReadSlice('\n')
	if token = strings.TrimSuffix(string(line), "\n"); err == nil && token == "" {
		err = errors.New("the line is empty")
	}
	if err != nil {
		return "", nil, fmt.Errorf("the follower gave no token: %w", err)
	}
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, r)
		close(ended)
	}()
	return token, ended, nil
}
