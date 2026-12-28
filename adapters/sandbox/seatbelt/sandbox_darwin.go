package seatbelt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	spareProxies = 32
	outputLimit  = 64 << 20
	tailLimit    = 2 << 10
)

// Sandbox runs the processes of nodes under Seatbelt. It implements workspace.Sandbox.
type Sandbox struct {
	// The three are fields so that a test can stand for a macOS that answers differently.
	mark  markReader
	kill  func(pid int) error
	bound time.Duration

	// dial reaches a host for a proxy, the network's own dialer when nil; a test stands for the host.
	dial dialer

	// docker are the paths StartDocker starts, the fixed ones unless a test sets it.
	docker []string

	// spare is how many ports for proxies are taken and closed before a command reaches the loopback.
	spare int

	mu       sync.Mutex
	proxies  map[string][]*proxy
	commands map[string][]*process // started here, for Stop
	// reaching are the attempts with a command that reaches the loopback and was not stopped, reserve
	// the ports taken for proxies and live the proxies there are. freed is closed when one of
	// reaching is stopped.
	reaching map[string]bool
	// unended marks those of them whose last Stop failed, looking says that somebody is asking
	// whether a process of one is left.
	unended map[string]*int
	looking bool
	reserve []net.Listener
	live    []*proxy
	freed   chan struct{}
}

var _ workspace.Sandbox = (*Sandbox)(nil)

// interrupts takes SIGINT when Reel was started with it ignored: a child inherits an ignored signal
// but not a handled one, and Interrupt has to reach the command.
var interrupts = make(chan os.Signal, 1)

// New returns the sandbox of this machine.
func New() *Sandbox { return newFor(nil) }

// newFor is New with another way to the hosts.
func newFor(dial dialer) *Sandbox {
	if signal.Ignored(os.Interrupt) {
		signal.Notify(interrupts, os.Interrupt)
	}
	return &Sandbox{
		dial:  dial,
		mark:  sandboxCheck,
		kill:  func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) },
		bound: 5 * time.Second, spare: spareProxies,
		proxies: map[string][]*proxy{}, commands: map[string][]*process{}, reaching: map[string]bool{}, unended: map[string]*int{}, freed: make(chan struct{}),
	}
}

type process struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error // of the wait, set before done is closed
}

func (p *process) over() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *process) Interrupt() error { return p.cmd.Process.Signal(os.Interrupt) }

// Code is -1 until the command is over.
func (p *process) Code() int {
	if !p.over() || p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

// Wait reports no exit status as an error.
func (p *process) Wait() error {
	<-p.done
	var exit *exec.ExitError
	if errors.As(p.err, &exit) {
		return nil
	}
	return p.err
}

// Start runs a command in the tree. ctx bounds the start and not the process.
func (s *Sandbox) Start(ctx context.Context, l workspace.Limits, c workspace.Command) (workspace.Process, error) {
	p, way, err := s.start(ctx, l, c)
	if err != nil {
		return nil, err
	}
	// The way out stays until Stop: descendants may work after the command.
	if way != nil {
		s.mu.Lock()
		s.proxies[l.Attempt] = append(s.proxies[l.Attempt], way)
		s.mu.Unlock()
	}
	return p, nil
}

// start runs the command and returns the proxy it was given, for the caller to close.
func (s *Sandbox) start(ctx context.Context, l workspace.Limits, c workspace.Command) (*process, *proxy, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if !filepath.IsAbs(c.Path) {
		return nil, nil, fmt.Errorf("seatbelt: the command %q is not an absolute path", c.Path)
	}
	// A missing file would shift the descriptors of those after it.
	if slices.Contains(c.Extra, nil) {
		return nil, nil, errors.New("seatbelt: a file to hand over is missing")
	}
	if c.Terminal && c.Stdin == nil {
		return nil, nil, errors.New("seatbelt: the terminal is missing")
	}
	if l.Loopback {
		if len(l.Closed) == 0 {
			return nil, nil, errors.New("seatbelt: the loopback is not opened while Reel's own ports are not closed")
		}
		// A proxy is allowed after the denials of the ports, which a rule of that order does not hold
		// for every port.
		if len(l.Hosts)+len(l.Own) > 0 {
			return nil, nil, errors.New("seatbelt: a command that reaches the loopback gets no hosts")
		}
		ports, err := s.reach(l.Attempt)
		if err != nil {
			return nil, nil, err
		}
		l.Closed = slices.Concat(l.Closed, ports)
	}
	text, params, err := profile(l)
	if err != nil {
		return nil, nil, err
	}
	env := append([]string{}, c.Env...) // never nil, which would hand over Reel's own environment
	var out *proxy
	// The proxy is there before the command, which is asked about once it has started.
	var command holder
	if len(l.Hosts)+len(l.Own) > 0 {
		command.set = make(chan struct{})
		defer close(command.set)
		if out, err = s.wayOut(ctx, l.Hosts, gate{own: l.Own, ask: command.why, refused: c.Refused}); err != nil {
			return nil, nil, fmt.Errorf("seatbelt: the proxy: %w", err)
		}
		_, port, _ := net.SplitHostPort(out.addr())
		text += "(allow network-outbound (remote ip (param \"PROXY\")))\n"
		params = append(params, "-D", "PROXY=localhost:"+port)
		env = append(env, "HTTPS_PROXY=http://"+out.addr(), "https_proxy=http://"+out.addr())
	}
	args := append(params, "-p", text, c.Path)
	cmd := exec.Command("/usr/bin/sandbox-exec", append(args, c.Args...)...)
	cmd.Dir, cmd.Env, cmd.ExtraFiles = l.Tree, env, c.Extra
	// The terminal is made the command's own before the profile is in force, by descriptor 0, its
	// input: nothing of the profile is opened for it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: c.Terminal}
	// Only a file that is there: a nil *os.File in the interface is not a nil interface.
	if c.Stdin != nil {
		cmd.Stdin = c.Stdin
	}
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	}
	if c.Stderr != nil {
		cmd.Stderr = c.Stderr
	}
	if err := cmd.Start(); err != nil {
		if out != nil {
			out.Close()
		}
		return nil, nil, fmt.Errorf("seatbelt: %w", err)
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	// Before the reaping: until then the pid is nobody else's, so what the kernel says is of this one.
	if len(l.Own) > 0 {
		command.owner = newOwner(cmd.Process.Pid, p.over)
	}
	// Reaped at once, whoever waits or not.
	go func() { p.err = cmd.Wait(); close(p.done) }()
	s.mu.Lock()
	s.commands[l.Attempt] = append(slices.DeleteFunc(s.commands[l.Attempt], (*process).over), p)
	s.mu.Unlock()
	return p, out, nil
}

// Run runs a command to its end and returns its standard output; its way out closes with it. A
// cancelled one stops the whole attempt.
func (s *Sandbox) Run(ctx context.Context, l workspace.Limits, c workspace.Command) ([]byte, error) {
	// Nothing stops the attempt after it, so the ports taken for it would stay.
	if l.Loopback {
		return nil, errors.New("seatbelt: a short command gets no loopback")
	}
	stdout, err := scratch()
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	stderr, err := scratch()
	if err != nil {
		return nil, err
	}
	defer stderr.Close()
	c.Stdout, c.Stderr = stdout, stderr
	p, way, err := s.start(ctx, l, c)
	if err != nil {
		return nil, err
	}
	if way != nil {
		defer way.Close()
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		p.cmd.Process.Kill()
		// Stop waits for the command, as long as it waits for anything.
		return nil, errors.Join(ctx.Err(), s.Stop(context.WithoutCancel(ctx), l.Attempt))
	}
	if p.err != nil {
		info, err := stderr.Stat()
		if err != nil {
			return nil, err
		}
		tail, _ := io.ReadAll(io.NewSectionReader(stderr, max(0, info.Size()-tailLimit), tailLimit))
		return nil, fmt.Errorf("seatbelt: %s: %w: %s", filepath.Base(c.Path), p.err, tail)
	}
	out, err := io.ReadAll(io.NewSectionReader(stdout, 0, outputLimit+1))
	if err == nil && len(out) > outputLimit {
		err = fmt.Errorf("seatbelt: %s wrote more than %d bytes", filepath.Base(c.Path), outputLimit)
	}
	return out, err
}

// scratch is a file that has no name any more, so no node can reach it by one.
func scratch() (*os.File, error) {
	f, err := os.CreateTemp("", "reel-run-*")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
