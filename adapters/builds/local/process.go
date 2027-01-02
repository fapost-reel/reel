package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Child is a build that runs.
type Child struct {
	sender
	// Said is closed when the build says no more.
	Said <-chan Message
	// Done is closed once the process has ended and all it wrote is read; Err says how.
	Done <-chan struct{}

	cmd  *exec.Cmd
	out  *output
	err  error
	from *os.File
	into *os.File
}

// Start is what a build is started with.
type Start struct {
	Program   string
	Args      []string
	Switching bool
	// Key is that of the page; a trial gets none.
	Key string
	// Stdout and Stderr get what the build writes, and Log gets both until Settled.
	Stdout, Stderr io.Writer
	Log            string
}

// Run starts the build in a group of processes of its own, so that what the terminal sends to the
// parent does not reach it: the parent says what is to happen.
func Run(s Start) (*Child, error) {
	downR, downW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	upR, upW, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, downR.Close(), downW.Close())
	}
	out := &output{}
	if s.Log != "" {
		if out.log, err = os.OpenFile(s.Log, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err != nil {
			return nil, errors.Join(err, downR.Close(), downW.Close(), upR.Close(), upW.Close())
		}
	}
	// Always written, and before the start, so that the build does not wait for it.
	if err := (&sender{to: downW}).send(Message{Say: SayKey, Key: s.Key}); err != nil {
		out.settle()
		return nil, errors.Join(err, downR.Close(), downW.Close(), upR.Close(), upW.Close())
	}
	cmd := exec.Command(s.Program, s.Args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", ParentVar, contract))
	if s.Switching {
		cmd.Env = append(cmd.Env, SwitchVar+"=1")
	}
	cmd.ExtraFiles = []*os.File{downR, upW}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = out.pass(s.Stdout), out.tee(s.Stderr)
	// A process the build left holds its output open: the end is not waited for long.
	cmd.WaitDelay = time.Second
	err = cmd.Start()
	_ = downR.Close()
	_ = upW.Close()
	if err != nil {
		out.settle()
		return nil, errors.Join(err, downW.Close(), upR.Close())
	}
	done := make(chan struct{})
	c := &Child{cmd: cmd, out: out, Done: done, from: upR, into: downW}
	c.to = downW
	c.Said = receive(upR)
	go func() {
		err := cmd.Wait()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		c.err = err
		out.settle()
		close(done)
	}()
	return c, nil
}

// Send says something to the build.
func (c *Child) Send(m Message) error { return c.send(m) }

// Pid is the build's process.
func (c *Child) Pid() int { return c.cmd.Process.Pid }

// Settled ends the writing of start.log: the build started.
func (c *Child) Settled() { c.out.settle() }

// Code is the status the build ended with, once Done.
func (c *Child) Code() int { return c.cmd.ProcessState.ExitCode() }

// Stop asks the build to end, and kills it with its group when it has not within grace. It returns
// once the build is gone.
func (c *Child) Stop(grace time.Duration) {
	_ = c.Send(Message{Say: SayStop})
	_ = c.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-c.Done:
	case <-time.After(grace):
		c.Kill()
		<-c.Done
	}
	_ = c.into.Close()
}

// Kill ends the build and what it left in its group.
func (c *Child) Kill() { _ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL) }

// Ready waits until the build says it is ready. The error is why it did not, in words for the person:
// it ended, or did not answer in time. The build is not stopped.
func (c *Child) Ready(ctx context.Context, within time.Duration) (Message, error) {
	timer := time.NewTimer(within)
	defer timer.Stop()
	said := c.Said
	for {
		select {
		case m, ok := <-said:
			if !ok {
				said = nil
				continue
			}
			if m.Say == SayReady {
				return m, nil
			}
		case <-c.Done:
			return Message{}, errors.New(c.ended())
		case <-timer.C:
			return Message{}, fmt.Errorf("it did not answer in %s", within)
		case <-ctx.Done():
			return Message{}, ctx.Err()
		}
	}
}

// Why is why a build that is Done ended, in words for the person.
func (c *Child) Why() string { return c.ended() }

// ended is why a build ended, from what it wrote.
func (c *Child) ended() string {
	how := "it ended"
	if c.err != nil {
		how = "it ended with " + c.err.Error()
	}
	if said := c.out.reason(); said != "" {
		return how + ": " + said
	}
	return how
}

// Try starts a build on a data directory of its own, waits until it is ready and stops it. The error
// is why it did not get ready.
func Try(ctx context.Context, program, data, assets, log string, within, grace time.Duration) error {
	// No Key: a trial runs on a copy of the records and never gets the real one.
	c, err := Run(Start{Program: program, Args: Args(data, 0, assets, true), Stdout: io.Discard, Stderr: io.Discard, Log: log})
	if err != nil {
		return err
	}
	defer c.Stop(grace)
	m, err := c.Ready(ctx, within)
	if err == nil && m.Unfit != "" {
		err = errors.New(m.Unfit)
	}
	return err
}

// tail is how much of what tee is given is kept to say why it ended: a build's stderr, and both streams of a follower.
const tail = 8 << 10

// output hands on what a build or a follower writes, to the terminal and to start.log, and keeps the
// end of what goes through tee.
type output struct {
	mu   sync.Mutex
	log  *os.File
	last []byte
}

type teed struct {
	o    *output
	to   io.Writer
	kept bool
}

// tee keeps what may say why it ended: a build's stderr, and both streams of a follower (followed.go).
func (o *output) tee(to io.Writer) io.Writer { return teed{o, to, true} }

// pass is for a build's stdout, whose lines are no reason of an end.
func (o *output) pass(to io.Writer) io.Writer { return teed{o, to, false} }

func (t teed) Write(p []byte) (int, error) {
	t.o.mu.Lock()
	defer t.o.mu.Unlock()
	if t.to != nil {
		// A terminal that is gone keeps nothing from the build.
		_, _ = t.to.Write(p)
	}
	if t.o.log != nil {
		_, _ = t.o.log.Write(p)
	}
	if !t.kept {
		return len(p), nil
	}
	t.o.last = append(t.o.last, p...)
	if len(t.o.last) > tail {
		t.o.last = t.o.last[len(t.o.last)-tail:]
	}
	return len(p), nil
}

func (o *output) settle() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.log != nil {
		_ = o.log.Close()
		o.log = nil
	}
}

// reason is the line of what was kept that says why: of a panic, else the last word of Reel itself, else the last line.
func (o *output) reason() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var last, own string
	for line := range strings.Lines(string(o.last)) {
		line = strings.TrimSpace(line)
		switch {
		case strings.Contains(line, "/enter?code="):
			// A link that lets a browser in is said nowhere else.
		case strings.HasPrefix(line, "panic: "), strings.HasPrefix(line, "fatal error: "):
			return line
		case strings.HasPrefix(line, "reel: "):
			own = strings.TrimPrefix(line, "reel: ")
		case line != "":
			last = line
		}
	}
	if own != "" {
		return own
	}
	return last
}
