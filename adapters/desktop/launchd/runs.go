package launchd

// What the starts at login came to, so that a Reel that cannot start is left alone in the end, and
// the person is told why.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	// ErrRunning says that the Reel of the login runs already.
	ErrRunning = errors.New("launchd: Reel of this login runs already")
	// ErrOff says that starting at login was turned off.
	ErrOff = errors.New("launchd: starting at login is turned off")
	// ErrGaveUp says that too many starts did not end well.
	ErrGaveUp = errors.New("launchd: Reel gave up")
)

// Reel is given up on after fastStarts starts within fastWithin, or slowStarts within slowWithin,
// that did not end well: the second ends a loop whose Reel runs for a while each time.
const (
	fastStarts, fastWithin = 5, 15 * time.Minute
	slowStarts, slowWithin = 20, 24 * time.Hour
)

var (
	// now and logMax are variables so that a test need not wait a day or write a megabyte.
	now    = time.Now
	logMax = 1 << 20
	// lockWait is how long a start waits for a lock somebody only looks at.
	lockWait = 500 * time.Millisecond
)

// runs is runs.json.
type runs struct {
	// Starts are the times of the starts that did not end well, of the last slowWithin.
	Starts []time.Time `json:"starts"`
	// Open says that the last of them has no end written: it runs, or it was killed.
	Open    bool       `json:"open"`
	GaveUp  *time.Time `json:"gaveUp,omitempty"`
	Failure *Failure   `json:"failure,omitempty"`
}

// Run is one start at login.
type Run struct {
	agent Agent
	lock  *os.File
	log   *boundedLog
}

// Begin takes this start for the Reel of the login. ErrRunning, ErrOff and ErrGaveUp each say that
// there is nothing to start. stamp is what launchd's file handed over. Whatever the error, launchd is
// not to try again: a start that cannot be written down would never be given up on.
func (a Agent) Begin(stamp string) (*Run, error) {
	if err := a.usable(); err != nil {
		return nil, err
	}
	lock, err := a.take()
	if err != nil {
		return nil, err
	}
	r := &Run{agent: a, lock: lock, log: &boundedLog{path: a.file(logName)}}
	if err := r.start(stamp); err != nil {
		r.release()
		return nil, err
	}
	return r, nil
}

func (a Agent) take() (*os.File, error) {
	if err := os.MkdirAll(a.folder(), 0o700); err != nil {
		return nil, err
	}
	// Each file Go opens is closed in the programs this one starts, so no build keeps the lock.
	lock, err := os.OpenFile(a.file(lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(lockWait); ; time.Sleep(10 * time.Millisecond) {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return lock, nil
		case !errors.Is(err, syscall.EWOULDBLOCK):
			_ = lock.Close()
			return nil, fmt.Errorf("cannot lock %s: %w", lock.Name(), err)
		case time.Now().After(deadline):
			_ = lock.Close()
			return nil, ErrRunning
		}
	}
}

func (r *Run) start(stamp string) error {
	a := r.agent
	if on, err := there(a.plist()); err != nil {
		return err
	} else if !on {
		if err := os.RemoveAll(a.folder()); err != nil {
			return err
		}
		return ErrOff
	}
	if err := r.say(lockContent{PID: os.Getpid(), Stamp: stamp}); err != nil {
		return err
	}
	var s runs
	if err := readJSON(a.file(runsName), &s); err != nil && !errors.Is(err, fs.ErrNotExist) && !bad(err) {
		return err
	}
	at := now().UTC()
	// launchd starts nothing again after the end that follows a giving up, so this is a new login.
	if s.GaveUp != nil {
		s = runs{Failure: s.Failure}
	}
	if s.Open {
		s.Failure = &Failure{Why: crashed(a.file(crashName)), At: at}
		s.Open = false
	}
	if err := os.Truncate(a.file(crashName), 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var recent []time.Time
	fast := 0
	for _, start := range s.Starts {
		age := at.Sub(start)
		if age < 0 || age >= slowWithin {
			continue
		}
		recent = append(recent, start)
		if age < fastWithin {
			fast++
		}
	}
	s.Starts = recent
	if fast >= fastStarts || len(recent) >= slowStarts {
		s.GaveUp = &at
		if err := writeJSON(a.file(runsName), s); err != nil {
			return err
		}
		why := "no reason was written"
		if s.Failure != nil {
			why = s.Failure.Why
		}
		fmt.Fprintf(r.log, "reel: gave up after %d starts that did not end well; the last: %s\n", len(recent), why)
		_ = r.log.Close()
		return ErrGaveUp
	}
	s.Starts, s.Open = append(s.Starts, at), true
	return writeJSON(a.file(runsName), s)
}

// say writes into the held lock who holds it.
func (r *Run) say(holder lockContent) error {
	content, err := json.Marshal(holder)
	if err != nil {
		return err
	}
	if err := r.lock.Truncate(0); err != nil {
		return err
	}
	_, err = r.lock.WriteAt(content, 0)
	return err
}

// crashed is why a start wrote no end, from what the runtime said as it died.
func crashed(path string) string {
	content, err := os.ReadFile(path)
	if err == nil {
		for line := range strings.Lines(string(content)) {
			if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") {
				return oneLine(line)
			}
		}
	}
	return "it was killed"
}

// Log is where the start writes what it has to say.
func (r *Run) Log() io.WriteCloser { return r.log }

// End writes what the start came to: cause is nil for a stop that was asked for and for a clean
// end. It returns cause where launchd is to start it again, and nil where it is not: after such an
// end, where starting at login was turned off meanwhile, which clears the folder, and where the
// failure cannot be written down, since a start that is not counted would never be given up on.
func (r *Run) End(cause error) error {
	// The start is over, and another may be made.
	defer r.release()
	a := r.agent
	if on, err := there(a.plist()); err == nil && !on {
		_ = r.log.Close()
		_ = os.RemoveAll(a.folder())
		return nil
	}
	var s runs
	err := readJSON(a.file(runsName), &s)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !bad(err) {
		return r.uncounted(err)
	}
	switch {
	case cause != nil:
		s.Failure = &Failure{Why: oneLine(cause.Error()), At: now().UTC()}
	case s.Open && len(s.Starts) > 0:
		s.Starts = s.Starts[:len(s.Starts)-1]
	}
	s.Open = false
	if err := writeJSON(a.file(runsName), s); err != nil {
		return r.uncounted(err)
	}
	return cause
}

// uncounted says in the log, as far as that can be written, why launchd is not to start Reel again.
func (r *Run) uncounted(err error) error {
	fmt.Fprintf(r.log, "reel: how this start ended cannot be written down, so Reel is not started again before the next login: %v\n", err)
	return nil
}

// release gives the lock up, as the end of the process does.
func (r *Run) release() {
	_ = r.log.Close()
	_ = r.lock.Close()
}

// boundedLog is the log of the starts at login: launchd rotates none. At logMax it takes the place
// of the one before, so that two files are all there is.
type boundedLog struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int
}

func (l *boundedLog) Write(p []byte) (n int, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for len(p) > 0 {
		if l.file == nil {
			if err := l.open(); err != nil {
				return n, err
			}
		}
		room := logMax - l.size
		// A line is kept whole where it fits a log of its own.
		if room <= 0 || l.size > 0 && len(p) > room && len(p) <= logMax {
			if err := l.rotate(); err != nil {
				return n, err
			}
			continue
		}
		part := p[:min(len(p), room)]
		written, err := l.file.Write(part)
		n, l.size = n+written, l.size+written
		if err != nil {
			return n, err
		}
		p = p[len(part):]
	}
	return n, nil
}

func (l *boundedLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	l.file, l.size = f, int(info.Size())
	return nil
}

func (l *boundedLog) rotate() error {
	err := l.file.Close()
	l.file = nil
	return errors.Join(err, os.Rename(l.path, l.path+".1"))
}

func (l *boundedLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
