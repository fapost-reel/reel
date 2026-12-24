package seatbelt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// scripted is the profile of a script a person allowed: everything is open, and only the mark of
// processes is set. No name of Reel's marks but its own is allowed, by which Stop tells it from every
// other process.
const scripted = `(version 1)
(allow default)
(deny mach-lookup (global-name-prefix "reel."))
(allow mach-lookup (global-name (param "MARK")))
`

// personal are the person's variables a script gets beside its own. Nothing else of Reel's
// environment reaches it.
var personal = []string{"HOME", "USER", "LOGNAME", "SHELL", "LANG", "TMPDIR", "SSH_AUTH_SOCK", "PATH"}

// drained is how long the end of the output is waited for, once the processes are stopped.
const drained = 5 * time.Second

// Scripts starts the scripts a person allowed. It is a type of its own, made from the sandbox, so that
// what holds the sandbox cannot start one.
type Scripts struct{ box *Sandbox }

var _ workspace.Scripts = (*Scripts)(nil)

// NewScripts runs scripts beside the sandbox, which finds and stops their processes.
func NewScripts(box *Sandbox) *Scripts { return &Scripts{box: box} }

// Alive reports whether a process of the start runs.
func (s *Scripts) Alive(ctx context.Context, id string) (bool, error) { return s.box.Alive(ctx, id) }

// Stop kills every process of the start.
func (s *Scripts) Stop(ctx context.Context, id string) error { return s.box.Stop(ctx, id) }

// StartScript writes the allowed files into the tree, in place of what the checkout made of them, and
// starts the one of them that was asked for, with the person's rights.
func (s *Scripts) StartScript(ctx context.Context, c workspace.Script) (workspace.ScriptProcess, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !plainID.MatchString(c.ID) || !strings.HasPrefix(c.ID, workspace.ScriptPrefix) {
		return nil, fmt.Errorf("seatbelt: %q is not the id of a script", c.ID)
	}
	if err := real(c.Dir); err != nil {
		return nil, err
	}
	path, executable, err := lay(c)
	if err != nil {
		return nil, err
	}
	env := []string{}
	for _, name := range personal {
		if value, set := os.LookupEnv(name); set {
			env = append(env, name+"="+value)
		}
	}
	args := []string{"-D", "MARK=" + markPrefix + c.ID, "-p", scripted}
	// git keeps whether a file is run by its path or is a text for a shell.
	if executable {
		args = append(args, path)
	} else {
		args = append(args, "bash", "./"+c.Path)
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("seatbelt: %w", err)
	}
	cmd := exec.Command("/usr/bin/sandbox-exec", args...)
	cmd.Dir, cmd.Env = c.Dir, append(env, c.Env...)
	cmd.Stdout, cmd.Stderr = write, write
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	write.Close()
	if err != nil {
		read.Close()
		return nil, fmt.Errorf("seatbelt: %w", err)
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	// Known to Stop by its handle before it carries the mark.
	s.box.mu.Lock()
	s.box.commands[c.ID] = append(s.box.commands[c.ID], p)
	s.box.mu.Unlock()
	out := &script{process: p, keep: c.Keep, read: read, over: make(chan struct{})}
	go out.collect()
	return out, nil
}

// lay puts the allowed files where the folder of the tree was, and returns the one to start.
func lay(c workspace.Script) (start string, executable bool, err error) {
	folder, err := inTree(c.Dir, c.Folder)
	if err != nil {
		return "", false, err
	}
	if err := os.RemoveAll(folder); err != nil {
		return "", false, fmt.Errorf("seatbelt: %w", err)
	}
	for _, f := range c.Files {
		if !filepath.IsLocal(f.Path) || !strings.HasPrefix(filepath.Clean(f.Path), filepath.Clean(c.Folder)+"/") {
			return "", false, fmt.Errorf("seatbelt: %q is not in %s", f.Path, c.Folder)
		}
		at := filepath.Join(c.Dir, f.Path)
		mode := os.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(at), 0o755), os.WriteFile(at, f.Content, mode)); err != nil {
			return "", false, fmt.Errorf("seatbelt: %w", err)
		}
	}
	i := slices.IndexFunc(c.Files, func(f workspace.ScriptFile) bool { return f.Path == c.Path })
	if i < 0 {
		return "", false, fmt.Errorf("seatbelt: there is no script %q", c.Path)
	}
	return filepath.Join(c.Dir, c.Path), c.Files[i].Executable, nil
}

// script is a started one with the end of what it prints.
type script struct {
	*process
	keep int
	read *os.File
	// over is closed when nothing holds the other end of the output any more.
	over chan struct{}

	mu   sync.Mutex
	tail []byte
}

var _ workspace.ScriptProcess = (*script)(nil)

// Done is closed when the script itself has ended.
func (p *script) Done() <-chan struct{} { return p.done }

// collect keeps the end of the output, so that a script that prints without end takes no more.
func (p *script) collect() {
	defer close(p.over)
	defer p.read.Close()
	buffer := make([]byte, 32<<10)
	for {
		n, err := p.read.Read(buffer)
		p.mu.Lock()
		p.tail = append(p.tail, buffer[:n]...)
		if more := len(p.tail) - p.keep; more > p.keep {
			p.tail = append(p.tail[:0], p.tail[more:]...)
		}
		p.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// Output is the end of what was printed. After Stop nothing holds the pipe, and it is all there is; a
// program the mark does not follow cannot keep it open past a moment.
func (p *script) Output() []byte {
	select {
	case <-p.over:
	case <-time.After(drained):
		p.read.Close()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.tail[max(0, len(p.tail)-p.keep):])
}
