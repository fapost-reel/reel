package main

// Starting at login: the launchd agent, the start it makes ("reel serve --at-login"), and the
// command "reel login". The command stands beside "reel serve" because it has to work when Reel
// does not come up, and then there is no page.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/desktop/launchd"
)

// loginAgent is the one way to this Mac's launchd and to what the person's home holds of it. A test
// puts another in its place: launchctl changes the real Mac whatever HOME says.
var loginAgent = usualLoginAgent()

func usualLoginAgent() launchd.Agent {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return launchd.Agent{Home: home, Launchctl: "/bin/launchctl", UID: os.Getuid()}
}

var (
	// dataWait is how long a start at login waits for the data folder, for a disk that comes late,
	// and dataPoll how often it looks.
	dataWait = 10 * time.Minute
	dataPoll = time.Second
	// orphanWait is how long a build that lost its parent is waited for.
	orphanWait = 60 * time.Second
)

// errLogged ends a start at login with 1 and says nothing more: the log has it, and launchd's
// crash.log is for what the runtime says as it dies.
var errLogged = errors.New("the log of the starts at login says why")

// serveAtLogin is the parent as launchd starts it. It ends with no error where launchd is not to
// start it again.
func serveAtLogin(ctx context.Context, o options, stderr io.Writer) error {
	start, err := loginAgent.Begin(o.atLogin)
	switch {
	case errors.Is(err, launchd.ErrRunning), errors.Is(err, launchd.ErrOff), errors.Is(err, launchd.ErrGaveUp):
		return nil
	case err != nil:
		// It was not counted, so an error would have launchd try for ever.
		fmt.Fprintf(stderr, "reel: this start at login cannot be written down, so Reel is not started: %v\n", err)
		return nil
	}
	log := start.Log()
	defer log.Close()
	err = atLogin(ctx, o, log)
	// A stop was asked for, whatever the wait it cut short says.
	if ctx.Err() != nil {
		err = nil
	}
	if err != nil {
		fmt.Fprintf(log, "reel: %v\n", err)
	}
	if start.End(err) == nil {
		return nil
	}
	return errLogged
}

// atLogin waits for what a login may be early for, and then runs the builds. It makes no folder and
// opens no database: a data folder that is not there is not one to begin anew.
func atLogin(ctx context.Context, o options, log io.Writer) error {
	if err := awaitData(ctx, o.data); err != nil {
		return err
	}
	switch has, err := there((local.Folder{Data: o.data}).State()); {
	case err != nil:
		return err
	case !has:
		return noBuilds(o.data)
	}
	if err := keepApart(o); err != nil {
		return err
	}
	if err := awaitOrphan(ctx, o); err != nil {
		return err
	}
	return serveParent(ctx, o, log, log)
}

func noBuilds(data string) error {
	return fmt.Errorf("%s has no builds, and only a Reel with builds is started at login: run `make stable` in Reel's own repository", data)
}

func awaitData(ctx context.Context, data string) error {
	for deadline := time.Now().Add(dataWait); ; {
		if _, err := os.Stat(data); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the data folder %s is not there", data)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(dataPoll):
		}
	}
}

// awaitOrphan waits while a daemon answers with no parent above it: a build that lost its parent
// and is still ending. Taken for a Reel that runs, it would end this start for good.
func awaitOrphan(ctx context.Context, o options) error {
	folder := local.Folder{Data: o.data}
	for deadline := time.Now().Add(orphanWait); ; {
		unlock, err := folder.LockParent()
		if errors.Is(err, local.ErrHeld) {
			return nil
		}
		if err != nil {
			return err
		}
		unlock()
		asking, cancel := context.WithTimeout(ctx, peerWithin)
		_, err = daemon.Connect(o.data).Open(asking)
		cancel()
		if err != nil || time.Now().After(deadline) {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// reopen opens the page of the build that was just told to work, after a switch that a person
// pressed on a page that is signed out now. On a failure only that it failed is written: the link
// lets whoever has it in, and what is written here is the log.
func (p *parent) reopen(ctx context.Context) {
	awaitWorking(ctx, p.o.data)
	link, err := daemon.Connect(p.o.data).Open(ctx)
	if err == nil {
		err = browser(link)
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(p.stderr, "reel: the page could not be opened; run `reel serve` to open it")
	}
}

// awaitWorking waits until the build answers as one that works: until then the page only says that
// Reel is starting, and the tools' socket is shut the same way.
func awaitWorking(ctx context.Context, data string) {
	tools := daemon.ConnectTools(data)
	for deadline := time.Now().Add(readyWithin); time.Now().Before(deadline); {
		status, _, err := tools.Call(ctx, "none", nil, nil)
		if err == nil && status != http.StatusServiceUnavailable {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// temporary are the folders whose content is gone by the next login.
func temporary() []string {
	return []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
}

// mayStartAtLogin says why the Reel of these options is not one to start at login.
func mayStartAtLogin(o options) error {
	if o.line == daemon.Next {
		return errors.New("next is not started at login: it is there for trying Reel itself")
	}
	switch demo, err := there(filepath.Join(o.data, daemon.DemoMark)); {
	case err != nil:
		return err
	case demo:
		return fmt.Errorf("%s shows a demo, so it is not started at login", o.data)
	}
	switch has, err := there((local.Folder{Data: o.data}).State()); {
	case err != nil:
		return err
	case !has:
		return noBuilds(o.data)
	}
	return keepApart(o)
}

// turned is what turning it on or off came to.
type turned struct {
	// running says that the Reel of the login runs already, and goes on as it is.
	running bool
	made    launchd.Made
}

// setLogin turns starting at login on or off, for the page and the command. Turning it off is
// refused for no folder: it has to work whatever became of it.
func setLogin(ctx context.Context, o options, on bool) (out turned, err error) {
	if !on {
		if o.line == daemon.Next {
			return out, mayStartAtLogin(o)
		}
		out.running, err = loginAgent.Off(ctx)
		return out, err
	}
	if err := mayStartAtLogin(o); err != nil {
		return out, err
	}
	program, err := running()
	if err != nil || program == "" {
		return out, errors.Join(errors.New("this program cannot be told, so there is none to copy for a start at login"), err)
	}
	// The PATH of whoever turns it on is the one that found the tools so far.
	env, leftOut := launchd.Environment(os.Getenv, loginAgent.Home, temporary())
	out.made = launchd.Made{Data: o.data, Port: o.port, Env: env, LeftOut: leftOut, At: time.Now().UTC()}
	if b, ok := ownBuild(); ok {
		out.made.Commit = b.Commit
	}
	out.running, err = loginAgent.On(ctx, out.made, program)
	return out, err
}

// loginShown is starting at login as This Mac shows and changes it, for the Reel of these options.
type loginShown struct{ o options }

// notOnPath are the programs Reel runs that its own PATH lacks.
func notOnPath() []string { return launchd.Missing(os.Getenv("PATH")) }

// loginPage is that of the daemon of o, served at origin: a start at login takes the port it has.
func loginPage(o options, origin string) loginShown {
	if at, err := url.Parse(origin); err == nil {
		if port, err := strconv.Atoi(at.Port()); err == nil {
			o.port = port
		}
	}
	return loginShown{o}
}

func (l loginShown) Login(ctx context.Context) settings.AtLogin {
	s, err := loginAgent.State(ctx)
	if err != nil {
		return settings.AtLogin{Unknown: frame.Said(err)}
	}
	out := settings.AtLogin{
		On: s.On, Broken: s.Broken, Builds: mayStartAtLogin(l.o) == nil, Loaded: string(s.Loaded), Pending: s.Pending,
		// This process is a build, and its parent is the Reel of the login where that one holds the lock.
		Mine:    s.Running && s.PID == os.Getppid(),
		Missing: s.Missing, LeftOut: s.LeftOut, GaveUp: s.GaveUp, Log: s.Log, Commit: s.Commit,
	}
	if s.On && s.Data != "" && !sameFolder(s.Data, l.o.data) {
		out.Folder = s.Data
	}
	if f := s.Failure; f != nil {
		out.Failure = &settings.LoginFailure{Why: f.Why, At: f.At}
	}
	return out
}

func (l loginShown) SetLogin(ctx context.Context, on bool) error {
	_, err := setLogin(ctx, l.o, on)
	return err
}

// loginCommand is "reel login".
func loginCommand(ctx context.Context, args []string, stdout io.Writer) error {
	what := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		what, args = args[0], args[1:]
	}
	o := options{line: daemon.Stable, port: defaultPort}
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch what {
	case "on":
		flags.StringVar(&o.data, "data", "", "")
		flags.IntVar(&o.port, "port", defaultPort, "")
	case "", "off", "stop":
	default:
		return wrongUsage{fmt.Sprintf("login takes no %q", what)}
	}
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return err
	case err != nil:
		return wrongUsage{err.Error()}
	case flags.NArg() != 0:
		return wrongUsage{fmt.Sprintf("login takes no %q", flags.Arg(0))}
	case o.port < 0 || o.port > 65535:
		return wrongUsage{fmt.Sprintf("%d is not a port", o.port)}
	}
	switch what {
	case "on":
		return loginOn(ctx, o, stdout)
	case "off":
		out, err := setLogin(ctx, o, false)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Off.")
		if out.running {
			fmt.Fprintln(stdout, "The Reel that was started at login goes on until it is stopped or you log out, and does not come back.")
		}
		return nil
	case "stop":
		stopped, err := loginAgent.Stop()
		if err != nil {
			return err
		}
		if !stopped {
			fmt.Fprintln(stdout, "No Reel started at login runs. One started by hand stops with Ctrl+C in its terminal.")
			return nil
		}
		if s, err := loginAgent.State(ctx); err == nil && !s.On {
			fmt.Fprintln(stdout, "Reel is stopping, and does not start again at your next login.")
			return nil
		}
		fmt.Fprintln(stdout, "Reel is stopping. It starts again at your next login, or with `reel login on`.")
		return nil
	}
	return loginSaid(ctx, stdout)
}

func loginOn(ctx context.Context, o options, stdout io.Writer) error {
	own, other, err := usualDirs(o.line)
	if err != nil {
		return err
	}
	if o.data == "" {
		o.data = own
	}
	if o.data, err = filepath.Abs(o.data); err != nil {
		return err
	}
	o.beside = other
	if err := mayStartAtLogin(o); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "This writes ~/Library/LaunchAgents/com.fapost.reel.plist and a copy of this program into "+
		"~/Library/Application Support/Reel Login, and macOS tells you of a new background item. `reel login off` removes both.\n"+
		"Where no Reel runs now, one starts at once, without a terminal; `reel login stop` ends it.")
	out, err := setLogin(ctx, o, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "On: Reel starts when you log in, for %s on port %d, and comes back after a crash. `reel serve` opens its page.\n", o.data, o.port)
	if out.running {
		fmt.Fprintln(stdout, "The Reel that was started at login goes on as it is: this holds from your next login.")
	}
	sayLeft(stdout, launchd.Missing(out.made.Env["PATH"]), out.made.LeftOut)
	return nil
}

// sayLeft says what a Reel started at login is without.
func sayLeft(stdout io.Writer, missing, leftOut []string) {
	if len(missing) > 0 {
		fmt.Fprintf(stdout, "Not found by a Reel started at login: %s. Run `reel login on` in a terminal that finds them.\n", strings.Join(missing, ", "))
	}
	if len(leftOut) > 0 {
		fmt.Fprintf(stdout, "Left out, since it may hold a password: %s. A Reel started at login goes without it.\n", strings.Join(leftOut, ", "))
	}
}

// loginSaid says how starting at login stands.
func loginSaid(ctx context.Context, stdout io.Writer) error {
	s, err := loginAgent.State(ctx)
	if err != nil {
		return err
	}
	switch {
	case !s.On:
		fmt.Fprintln(stdout, "Off. `reel login on` has Reel start when you log in to this Mac, and come back after a crash.")
	case s.Broken:
		fmt.Fprintln(stdout, "On, but what it starts is not whole: run `reel login on` again.")
	default:
		fmt.Fprintf(stdout, "On, for %s, with the program of %s. `reel serve` opens its page.\n", s.Data, orUnknown(s.Commit))
		if s.Loaded == launchd.LoadedNo {
			fmt.Fprintln(stdout, "macOS does not start it. Allow it in System Settings, General, Login Items & Extensions, then run `reel login off` and `reel login on`.")
		}
		if s.Loaded == launchd.LoadedUnknown {
			fmt.Fprintln(stdout, "Whether macOS has it loaded cannot be told.")
		}
	}
	switch {
	case s.Running && s.Pending:
		fmt.Fprintf(stdout, "It runs, as process %d, with what stood before: the change holds from your next login.\n", s.PID)
	case s.Running:
		fmt.Fprintf(stdout, "It runs, as process %d.\n", s.PID)
	case s.On:
		fmt.Fprintln(stdout, "No Reel started at login runs. One started by hand does not come back after a crash.")
	}
	sayLeft(stdout, s.Missing, s.LeftOut)
	if s.GaveUp {
		fmt.Fprintln(stdout, "It gave up after too many starts that did not end well, until your next login or `reel login on`.")
	}
	if f := s.Failure; f != nil {
		fmt.Fprintf(stdout, "Last failure, %s: %s\nThe log: %s\n", f.At.Local().Format("2 Jan 15:04"), f.Why, s.Log)
	}
	return nil
}

func orUnknown(commit string) string {
	if commit == "" {
		return "a commit that is not known"
	}
	return commit
}
