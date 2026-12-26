package claudecode

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/hometools"
	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The version is that of the program a check would start: the person's own shell may find another, in a
// home folder the sandbox does not read. Whatever ends the question, nothing of it stays.
func TestAProgramIsAskedForItsVersionInTheRealSandbox(t *testing.T) {
	t.Parallel()
	const stubbed = "#!/bin/sh\n[ \"$1\" = --version ] && [ \"$(ls -A)\" = '' ] && echo v18.1.0\n"
	for name, c := range map[string]struct {
		program, text string
		// away has the program lie where the sandbox does not read, behind a link.
		away  bool
		limit time.Duration
		said  string
		found bool
		fails bool
	}{
		"there":              {program: "node", text: stubbed, said: "v18.1.0", found: true},
		"not there":          {program: "no-such-program"},
		"in the home folder": {program: "reel-away", text: stubbed, away: true, fails: true},
		"does not start":     {program: "node", text: "#!/bin/sh\necho 'dyld: Library not loaded' >&2\nexit 134\n", fails: true},
		"hangs":              {program: "node", text: "#!/bin/sh\nsleep 300 &\nsleep 300\n", limit: 3 * time.Second, fails: true},
		"leaves a process":   {program: "node", text: stubbed + "sleep 301 >/dev/null 2>&1 &\n", said: "v18.1.0", found: true},
		"no name":            {program: "node; touch x", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRun(t, nil, "")
			box := &counted{Sandbox: seatbelt.New()}
			f.runtime.Sandbox, f.runtime.programLimit = box, c.limit
			at := filepath.Join(filepath.Dir(f.runtime.Program), c.program)
			if c.text != "" {
				real := at
				if c.away {
					real = filepath.Join(realDir(t), "node")
					if err := os.Symlink(real, at); err != nil {
						t.Fatal(err)
					}
				}
				stub(t, real, c.text)
			}
			// Finder leaves a file of its own in any folder it shows.
			write(t, filepath.Join(f.runtime.Data, "programs", ".DS_Store"), "")
			said, found, err := f.runtime.ProgramVersion(context.Background(), c.program, nil)
			if said != c.said || found != c.found || (err != nil) != c.fails {
				t.Errorf("%q %v %v", said, found, err)
			}
			if left, err := os.ReadDir(filepath.Join(f.runtime.Data, "programs")); len(left) != 1 || err != nil {
				t.Errorf("left %v %v", left, err)
			}
			for _, id := range box.ids {
				if alive, err := box.Alive(context.Background(), id); alive || err != nil {
					t.Errorf("a process of the question stays: %v %v", alive, err)
				}
			}
		})
	}
}

// What a Reel that was killed left of a question is stopped and removed by the next one.
func TestTheNextQuestionClearsWhatAKilledReelLeft(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, "")
	box := &counted{Sandbox: seatbelt.New(), keep: true}
	f.runtime.Sandbox, f.runtime.programLimit = box, 2*time.Second
	stub(t, filepath.Join(filepath.Dir(f.runtime.Program), "node"), "#!/bin/sh\n[ -e "+f.runtime.Program+".on ] || sleep 302\necho v20.0.0\n")
	if _, _, err := f.runtime.ProgramVersion(context.Background(), "node", nil); err == nil {
		t.Fatal("control: the first question was answered")
	}
	left, err := os.ReadDir(filepath.Join(f.runtime.Data, "programs"))
	if err != nil || len(left) != 1 {
		t.Fatalf("control: nothing is left: %v %v", left, err)
	}
	stub(t, f.runtime.Program+".on", "")
	box.keep, f.runtime.programLimit = false, 0
	if said, found, err := f.runtime.ProgramVersion(context.Background(), "node", nil); said != "v20.0.0" || !found || err != nil {
		t.Errorf("%q %v %v", said, found, err)
	}
	if left, err := os.ReadDir(filepath.Join(f.runtime.Data, "programs")); err != nil || len(left) != 0 {
		t.Errorf("left %v %v", left, err)
	}
	if out, _ := exec.Command("/bin/ps", "-axo", "command").Output(); strings.Contains(string(out), "sleep 302") {
		t.Error("a process of the first question stays")
	}
}

// The version is the one the project's own checks find: that of the home folder a person allowed goes
// before the others, and without their word it is not seen.
func TestTheVersionAPersonAllowedIsTheOneAsked(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, "")
	f.runtime.Sandbox = seatbelt.New()
	stub(t, filepath.Join(filepath.Dir(f.runtime.Program), "node"), "#!/bin/sh\necho v18.1.0\n")
	home := realDir(t)
	f.runtime.HomeTools = hometools.Home{Dir: home}
	allowed := filepath.Join(home, ".nvm/versions/node/v22.3.0/bin/node")
	if err := os.MkdirAll(filepath.Dir(allowed), 0o755); err != nil {
		t.Fatal(err)
	}
	stub(t, allowed, "#!/bin/sh\necho v22.3.0\n")
	for _, c := range []struct {
		tools []workspace.HomeTool
		said  string
	}{{nil, "v18.1.0"}, {[]workspace.HomeTool{{Manager: "nvm", Version: "v22.3.0"}}, "v22.3.0"}} {
		if said, found, err := f.runtime.ProgramVersion(context.Background(), "node", c.tools); said != c.said || !found || err != nil {
			t.Errorf("%v: %q %v %v", c.tools, said, found, err)
		}
	}
	if _, found, err := f.runtime.ProgramVersion(context.Background(), "node", []workspace.HomeTool{{Manager: "nvm", Version: "v23.0.0"}}); found || err == nil {
		t.Errorf("a version that is gone: %v %v", found, err)
	}
}

// Without Claude Code another program still says its version, and Claude Code itself is not there
// rather than a question that failed. No stage starts for all that.
func TestWithoutClaudeCodeAProgramStillSaysItsVersion(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, "")
	f.runtime.Sandbox = seatbelt.New()
	f.runtime.Program = filepath.Join(realDir(t), "claude")
	home := realDir(t)
	f.runtime.HomeTools = hometools.Home{Dir: home}
	allowed := filepath.Join(home, ".nvm/versions/node/v22.3.0/bin/node")
	if err := os.MkdirAll(filepath.Dir(allowed), 0o755); err != nil {
		t.Fatal(err)
	}
	stub(t, allowed, "#!/bin/sh\necho v22.3.0\n")
	said, found, err := f.runtime.ProgramVersion(context.Background(), "node", []workspace.HomeTool{{Manager: "nvm", Version: "v22.3.0"}})
	if said != "v22.3.0" || !found || err != nil {
		t.Fatalf("%q %v %v", said, found, err)
	}
	if _, err := f.runtime.Start(context.Background(), f.request); err == nil {
		t.Error("a stage started with no Claude Code")
	}
	// Only on a Mac with none where a check looks: there nothing can hide one that is installed.
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if _, err := os.Stat(filepath.Join(dir, "claude")); err == nil {
			t.Log("a claude lies in " + dir)
			return
		}
	}
	if said, found, err := f.runtime.ProgramVersion(context.Background(), "claude", nil); found || err != nil {
		t.Errorf("%q %v %v", said, found, err)
	}
}

// An installed CLI lies under the number of its version, so no file named "claude" is in its folder.
// The version asked for is that of the program a stage starts.
func TestClaudeCodeSaysTheVersionOfTheProgramAStageStarts(t *testing.T) {
	t.Parallel()
	f := newRun(t, nil, "")
	f.runtime.Sandbox = seatbelt.New()
	at := filepath.Join(realDir(t), "versions", "9.8.7")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	stub(t, at, "#!/bin/sh\necho '9.8.7 (Claude Code)'\n")
	f.runtime.Program = at
	if said, found, err := f.runtime.ProgramVersion(context.Background(), "claude", nil); said != "9.8.7 (Claude Code)" || !found || err != nil {
		t.Errorf("%q %v %v", said, found, err)
	}
}

// counted is the real sandbox that notes whom it was asked to stop, and with keep stops nobody.
type counted struct {
	*seatbelt.Sandbox
	ids  []string
	keep bool
}

func (s *counted) Stop(ctx context.Context, attempt string) error {
	s.ids = append(s.ids, attempt)
	if s.keep {
		return errors.New("left running by the test")
	}
	return s.Sandbox.Stop(ctx, attempt)
}
