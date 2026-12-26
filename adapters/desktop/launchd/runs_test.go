package launchd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clock stands for the wall clock for the length of a test. The tests that set it do not run beside
// each other.
func clock(t *testing.T) (pass func(time.Duration)) {
	t.Helper()
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	before := now
	t.Cleanup(func() { now = before })
	now = func() time.Time { return at }
	return func(d time.Duration) { at = at.Add(d) }
}

// fail is a start that ended with an error.
func (m mac) fail(why string) {
	m.t.Helper()
	r := m.begin()
	if err := r.End(errors.New(why)); err == nil || err.Error() != why {
		m.t.Fatal("the failure is not what the start ends with:", err)
	}
	r.release()
}

func (m mac) gaveUp() {
	m.t.Helper()
	if _, err := m.agent.Begin(""); !errors.Is(err, ErrGaveUp) {
		m.t.Fatal("it did not give up:", err)
	}
}

func TestACrashLoopEnds(t *testing.T) {
	for name, loop := range map[string]struct {
		starts int
		apart  time.Duration
	}{"fast": {5, 30 * time.Second}, "slow": {20, time.Hour}} {
		t.Run(name, func(t *testing.T) {
			pass := clock(t)
			m := newMac(t)
			m.on(m.made())
			for range loop.starts {
				m.fail("the port 4747 is taken\nby another program")
				pass(loop.apart)
			}
			m.gaveUp()
			s := m.state()
			if !s.GaveUp || s.Failure == nil || s.Failure.Why != "the port 4747 is taken by another program" || s.Failure.At.IsZero() {
				t.Fatalf("%+v %+v", s, s.Failure)
			}
			if b, err := os.ReadFile(s.Log); err != nil || !strings.Contains(string(b), "gave up") {
				t.Fatal("the log does not say so:", string(b), err)
			}
			// launchd starts nothing again after that end, so the next start is a new login.
			m.begin().release()
			if m.state().GaveUp {
				t.Fatal("the giving up outlived the login")
			}
		})
	}
}

// A disk that is full, or a file nobody may write: what is not counted is not started again.
func TestAStartThatCannotBeCountedIsNotRepeated(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	runs := filepath.Join(m.folder(), "runs.json")
	for name, cause := range map[string]error{"a stop": nil, "a failure": errors.New("it broke")} {
		r := m.begin()
		// A folder in its place takes no file, for root either.
		if err := errors.Join(os.Remove(runs), os.MkdirAll(filepath.Join(runs, "x"), 0o700)); err != nil {
			t.Fatal(err)
		}
		if err := r.End(cause); err != nil {
			t.Errorf("%s ends with an error: %v", name, err)
		}
		if _, err := m.agent.Begin(""); err == nil {
			t.Error("a start that cannot be counted began")
		}
		if err := os.RemoveAll(runs); err != nil {
			t.Fatal(err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(m.folder(), "reel.log")); !strings.Contains(string(b), "not started again") {
		t.Errorf("the log does not say so: %q", b)
	}
}

func TestStartsThatEndedWellDoNotCount(t *testing.T) {
	pass := clock(t)
	m := newMac(t)
	m.on(m.made())
	for range 30 {
		r := m.begin()
		if err := r.End(nil); err != nil {
			t.Fatal(err)
		}
		r.release()
		pass(time.Minute)
	}
}

// Old starts fall out of the windows, and starts of a clock that went back are not counted.
func TestOnlyRecentStartsCount(t *testing.T) {
	pass := clock(t)
	m := newMac(t)
	m.on(m.made())
	for range 4 {
		m.fail("it broke")
	}
	pass(16 * time.Minute)
	for range 4 {
		m.fail("it broke")
	}
	pass(-time.Hour)
	for range 4 {
		m.fail("it broke")
	}
}

func TestAStartWithNoEndSaysWhy(t *testing.T) {
	clock(t)
	m := newMac(t)
	m.on(m.made())
	crash := filepath.Join(m.folder(), "crash.log")
	// Killed: nothing is said.
	m.begin().release()
	r := m.begin()
	if f := m.state().Failure; f == nil || f.Why != "it was killed" {
		t.Fatalf("%+v", f)
	}
	r.release()
	for said, why := range map[string]string{
		"starting\npanic: boom\n\ngoroutine 1 [running]:\n": "panic: boom",
		"fatal error: concurrent map writes\n":              "fatal error: concurrent map writes",
	} {
		m.write(crash, said)
		r := m.begin()
		if f := m.state().Failure; f == nil || f.Why != why {
			t.Fatalf("%+v, want %q", f, why)
		}
		if b, err := os.ReadFile(crash); err != nil || len(b) != 0 {
			t.Fatal("crash.log is not emptied:", string(b), err)
		}
		if err := r.End(nil); err != nil {
			t.Fatal(err)
		}
		r.release()
		m.begin().release()
	}
}

func TestOneStartIsTheReelOfTheLogin(t *testing.T) {
	m := newMac(t)
	m.on(m.made())
	r := m.begin()
	if _, err := m.agent.Begin(""); !errors.Is(err, ErrRunning) {
		t.Fatal(err)
	}
	r.release()
	if _, err := m.agent.Off(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.agent.Begin(""); !errors.Is(err, ErrOff) || present(m.folder()) {
		t.Fatal(err)
	}
}

func TestTheLogDoesNotGrowForEver(t *testing.T) {
	before := logMax
	t.Cleanup(func() { logMax = before })
	logMax = 100
	m := newMac(t)
	m.on(m.made())
	r := m.begin()
	log := r.Log()
	for range 50 {
		if _, err := log.Write([]byte("a line of the log\n")); err != nil {
			t.Fatal(err)
		}
	}
	// One write longer than the log may be.
	if _, err := log.Write([]byte(strings.Repeat("x", 350))); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	logs, err := filepath.Glob(filepath.Join(m.folder(), "reel.log*"))
	if err != nil || len(logs) != 2 {
		t.Fatal(logs, err)
	}
	for _, path := range logs {
		if info, err := os.Stat(path); err != nil || info.Size() > 100 || info.Size() == 0 {
			t.Fatal(path, info.Size(), err)
		}
	}
}
