// Package launchd has Reel started when the person logs in to this Mac, and started again after a
// crash, by a launchd agent of theirs. The agent runs a copy of the program in a folder of its own,
// outside the data folder, so that a data folder that is gone can still be told.
//
// Nothing here has a default for the person's home or for launchctl: whoever uses an Agent says
// both, so that a test cannot reach the Mac's launchd by forgetting to.
package launchd

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fapost-reel/reel/internal/putfile"
)

// Agent is the one launchd agent of Reel.
type Agent struct {
	Home, Launchctl string
	UID             int
	// Bound is how long a call of launchctl is waited for, 5 s where zero.
	Bound time.Duration
}

// Made is what turning on wrote down of itself, and what a start at login goes by.
type Made struct {
	Data    string            `json:"data"`
	Port    int               `json:"port"`
	Env     map[string]string `json:"env"`
	LeftOut []string          `json:"leftOut,omitempty"`
	Commit  string            `json:"commit,omitempty"`
	// At tells one turning on from another.
	At time.Time `json:"at"`
}

// stamp is At as launchd's file hands it to the start: launchd may go by an earlier file than the
// one that is there.
func (m Made) stamp() string { return m.At.UTC().Format(time.RFC3339Nano) }

// Loaded says whether launchd has the job.
type Loaded string

const (
	LoadedYes     Loaded = "yes"
	LoadedNo      Loaded = "no"
	LoadedUnknown Loaded = "unknown"
)

// State is how starting at login stands.
type State struct {
	// On says that the agent's file is there; Broken that what it runs or goes by is not.
	On, Broken bool
	Data       string
	Commit     string
	Loaded     Loaded
	// Running says that the Reel of the login runs, PID is its process.
	Running bool
	PID     int
	// Pending: that Reel was started with what stood before the last turning on.
	Pending          bool
	Missing, LeftOut []string
	GaveUp           bool
	Failure          *Failure
	Log              string
}

// Failure is why a start did not end well.
type Failure struct {
	Why string    `json:"why"`
	At  time.Time `json:"at"`
}

const (
	label       = "com.fapost.reel"
	programName = "reel"
	madeName    = "made.json"
	runsName    = "runs.json"
	lockName    = "lock"
	logName     = "reel.log"
	crashName   = "crash.log"

	// launchd starts a failed Reel no sooner than throttle after its last start, and gives it
	// exitWithin to end: Reel gives a build 45 s.
	throttle   = 30 * time.Second
	exitWithin = 60 * time.Second
	bound      = 5 * time.Second
	// notLoaded is the status "launchctl print" ends with for a job launchd does not have.
	notLoaded = 113
	// said is how much of what launchctl wrote goes into an error.
	said = 300
)

func (a Agent) plist() string {
	return filepath.Join(a.Home, "Library", "LaunchAgents", label+".plist")
}

func (a Agent) folder() string {
	return filepath.Join(a.Home, "Library", "Application Support", "Reel Login")
}

func (a Agent) file(name string) string { return filepath.Join(a.folder(), name) }

func (a Agent) usable() error {
	if a.Home == "" || a.Launchctl == "" {
		return errors.New("launchd: this Reel was given no home or no launchctl to start at login with")
	}
	return nil
}

// On has a copy of program started at each login from now on, and at once. running says that the
// Reel of the login runs already, so that the change holds from the next one.
func (a Agent) On(ctx context.Context, made Made, program string) (running bool, err error) {
	if err := a.usable(); err != nil {
		return false, err
	}
	if a.UID == 0 {
		return false, errors.New("Reel is not started at login as root: turn it on as the person who uses it")
	}
	wasOn, err := there(a.plist())
	if err != nil {
		return false, err
	}
	if wasOn {
		var before Made
		if err := readJSON(a.file(madeName), &before); err == nil && !sameFolder(before.Data, made.Data) {
			return false, fmt.Errorf("starting at login is on for %s: turn it off first", before.Data)
		}
	}
	// Rendered before anything is written: a value no file of launchd's holds leaves all as it is.
	content, err := a.render(made)
	if err != nil {
		return false, err
	}
	// A failure from here on leaves nothing of it, and nothing of what stood before.
	failed := func(why error) (bool, error) {
		why = errors.Join(why, a.remove())
		if wasOn {
			return false, fmt.Errorf("%w. Starting at login is turned off now: turn it on again", why)
		}
		return false, fmt.Errorf("%w. Nothing was turned on", why)
	}
	if err := a.place(made, program, content); err != nil {
		return failed(err)
	}
	switch running, _, err = a.held(); {
	case err != nil:
		return failed(err)
	case running:
		// launchd takes the new file at the next login: nothing that works is touched.
		return true, nil
	}
	// What earlier starts came to says nothing of what is turned on now.
	if err := gone(a.file(runsName)); err != nil {
		return failed(err)
	}
	if loaded := a.loaded(ctx); loaded != LoadedNo {
		// Where it cannot be told whether it is loaded, bootstrap is what says so.
		if err := a.call(ctx, "bootout", a.job()); err != nil && loaded == LoadedYes {
			return failed(err)
		}
		a.awaitUnloaded(ctx)
	}
	if err := a.call(ctx, "bootstrap", "gui/"+strconv.Itoa(a.UID), a.plist()); err != nil {
		return failed(err)
	}
	return false, nil
}

// awaitUnloaded waits a little until launchd has let the job go: bootout may answer before that, and
// a bootstrap that comes too early is refused.
func (a Agent) awaitUnloaded(ctx context.Context) {
	for deadline := time.Now().Add(cmp.Or(a.Bound, bound)); a.loaded(ctx) == LoadedYes && time.Now().Before(deadline); {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// place writes the files, the agent's own last: it is what says that starting at login is on.
func (a Agent) place(made Made, program string, plist []byte) error {
	if err := os.MkdirAll(a.folder(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(a.folder(), 0o700); err != nil {
		return err
	}
	if err := putfile.Program(program, a.file(programName)); err != nil {
		return fmt.Errorf("the program cannot be copied: %w", err)
	}
	if err := writeJSON(a.file(madeName), made); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.plist()), 0o755); err != nil {
		return err
	}
	return putfile.Bytes(a.plist(), plist, 0o644)
}

// remove takes the agent's file away, and the folder where no Reel of the login runs from it.
func (a Agent) remove() error {
	if err := gone(a.plist()); err != nil {
		return err
	}
	running, _, err := a.held()
	if err != nil || running {
		return err
	}
	return os.RemoveAll(a.folder())
}

// Off ends starting at login and stops no Reel. running says that the Reel of the login runs and
// goes on: it clears the folder as it ends.
func (a Agent) Off(ctx context.Context) (running bool, err error) {
	if err := a.usable(); err != nil {
		return false, err
	}
	if err := gone(a.plist()); err != nil {
		return false, err
	}
	if running, _, err = a.held(); err != nil || running {
		return running, err
	}
	var unloaded error
	if loaded := a.loaded(ctx); loaded != LoadedNo {
		if err := a.call(ctx, "bootout", a.job()); err != nil && loaded == LoadedYes {
			unloaded = fmt.Errorf("its files are removed, and macOS has it loaded until you log out: %w", err)
		}
	}
	return false, errors.Join(unloaded, os.RemoveAll(a.folder()))
}

// State reads how it stands, each time from the files, the lock and launchctl.
func (a Agent) State(ctx context.Context) (s State, err error) {
	if err := a.usable(); err != nil {
		return State{}, err
	}
	if s.On, err = there(a.plist()); err != nil {
		return State{}, err
	}
	s.Log = a.file(logName)
	var made Made
	unread := readJSON(a.file(madeName), &made)
	if unread != nil && !errors.Is(unread, fs.ErrNotExist) && !bad(unread) {
		return State{}, unread
	}
	if s.On {
		s.Data, s.Commit, s.LeftOut = made.Data, made.Commit, made.LeftOut
		copied, err := there(a.file(programName))
		if err != nil {
			return State{}, err
		}
		s.Broken = unread != nil || !copied
		if unread == nil {
			s.Missing = Missing(made.Env["PATH"])
		}
	}
	var holder lockContent
	if s.Running, holder, err = a.held(); err != nil {
		return State{}, err
	}
	if s.Running {
		s.PID = holder.PID
		s.Pending = s.On && unread == nil && holder.Stamp != made.stamp()
	}
	var r runs
	switch err := readJSON(a.file(runsName), &r); {
	case err == nil:
		s.GaveUp, s.Failure = r.GaveUp != nil, r.Failure
	case !errors.Is(err, fs.ErrNotExist) && !bad(err):
		return State{}, err
	}
	s.Loaded = a.loaded(ctx)
	return s, nil
}

// Stop asks the Reel of the login to end. stopped is false where none runs.
func (a Agent) Stop() (stopped bool, err error) {
	if err := a.usable(); err != nil {
		return false, err
	}
	running, holder, err := a.held()
	// Only the process that holds the lock now: a number that was left there is nobody's to signal.
	if err != nil || !running || holder.PID <= 1 {
		return false, err
	}
	if err := syscall.Kill(holder.PID, syscall.SIGTERM); err != nil {
		return false, fmt.Errorf("Reel cannot be asked to stop: %w", err)
	}
	return true, nil
}

// lockContent is what the Reel of the login writes into the lock it holds.
type lockContent struct {
	PID int `json:"pid"`
	// Stamp is of the turning on that launchd started it by.
	Stamp string `json:"stamp"`
}

// held reports whether a process holds the lock, and what it wrote there.
func (a Agent) held() (bool, lockContent, error) {
	f, err := os.Open(a.file(lockName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, lockContent{}, nil
	}
	if err != nil {
		return false, lockContent{}, err
	}
	defer f.Close()
	// Shared, so that two who look do not take each other for the holder.
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	switch {
	case err == nil:
		return false, lockContent{}, nil
	case !errors.Is(err, syscall.EWOULDBLOCK):
		return false, lockContent{}, fmt.Errorf("cannot look at %s: %w", f.Name(), err)
	}
	var holder lockContent
	// Just taken, it may hold nothing yet.
	_ = json.NewDecoder(f).Decode(&holder)
	return true, holder, nil
}

func (a Agent) job() string { return "gui/" + strconv.Itoa(a.UID) + "/" + label }

// loaded asks launchctl, by the status alone: its manual says that what it prints is no interface.
func (a Agent) loaded(ctx context.Context) Loaded {
	err := a.call(ctx, "print", a.job())
	var exit *exec.ExitError
	switch {
	case err == nil:
		return LoadedYes
	case errors.As(err, &exit) && exit.ExitCode() == notLoaded:
		return LoadedNo
	}
	return LoadedUnknown
}

// call runs launchctl. The error holds one line of what it said.
func (a Agent) call(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(a.Bound, bound))
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, a.Launchctl, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err == nil {
		return nil
	}
	why := out.String()
	if args[0] == "print" {
		why = ""
	}
	return fmt.Errorf("launchctl %s: %w: %s", args[0], err, oneLine(why))
}

// oneLine is a text as one bounded line.
func oneLine(text string) string {
	line := strings.Join(strings.Fields(text), " ")
	if len(line) <= said {
		return line
	}
	return strings.ToValidUTF8(line[:said], "") + "…"
}

// render is the agent's file.
func (a Agent) render(made Made) ([]byte, error) {
	var b bytes.Buffer
	var refused error
	// text writes a value; what names it where it is refused, and never shows it.
	text := func(tag, what, value string) {
		if !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
			refused = cmp.Or(refused, fmt.Errorf("%s holds a control character, so it cannot be written for launchd", what))
		}
		b.WriteString("<" + tag + ">")
		_ = xml.EscapeText(&b, []byte(value))
		b.WriteString("</" + tag + ">\n")
	}
	key := func(name string) { text("key", "the name of a variable", name) }

	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	key("Label")
	text("string", "the label", label)
	key("ProgramArguments")
	b.WriteString("<array>\n")
	for _, arg := range []string{a.file(programName), "serve", "--at-login", made.stamp(), "--no-open", "--data", made.Data, "--port", strconv.Itoa(made.Port)} {
		text("string", "a path", arg)
	}
	b.WriteString("</array>\n")
	key("RunAtLoad")
	b.WriteString("<true/>\n")
	// Started again after an end with an error or a crash, and not after a clean one.
	key("KeepAlive")
	b.WriteString("<dict>\n<key>SuccessfulExit</key>\n<false/>\n</dict>\n")
	key("ThrottleInterval")
	text("integer", "", strconv.Itoa(int(throttle.Seconds())))
	key("ExitTimeOut")
	text("integer", "", strconv.Itoa(int(exitWithin.Seconds())))
	// Without it launchd throttles the CPU and disk of compilers, tests and agents.
	key("ProcessType")
	text("string", "", "Interactive")
	key("StandardErrorPath")
	text("string", "a path", a.file(crashName))
	key("EnvironmentVariables")
	b.WriteString("<dict>\n")
	for _, name := range slices.Sorted(maps.Keys(made.Env)) {
		key(name)
		text("string", name, made.Env[name])
	}
	b.WriteString("</dict>\n</dict>\n</plist>\n")
	return b.Bytes(), refused
}

// sameFolder reports whether two paths name one folder, whether it is there or not.
func sameFolder(a, b string) bool {
	first, errA := os.Stat(a)
	second, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(first, second)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func there(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// gone removes a file that may not be there.
func gone(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func readJSON(path string, v any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, v)
}

// bad reports whether a file was read and holds something else than it should.
func bad(err error) bool {
	var syntax *json.SyntaxError
	var other *json.UnmarshalTypeError
	return errors.As(err, &syntax) || errors.As(err, &other)
}

func writeJSON(path string, v any) error {
	content, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return putfile.Bytes(path, append(content, '\n'), 0o600)
}
