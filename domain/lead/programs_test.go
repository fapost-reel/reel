package lead_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// mac is what the sandbox finds: one version of whatever it is asked for, "" for none, and home of a
// project whose person allowed a tool of the home folder. by holds the answers of single programs, and
// deaf the ones that do not answer.
type mac struct {
	mu    sync.Mutex
	has   string
	home  string
	err   error
	by    map[string]string
	deaf  map[string]bool
	asked []string
}

func (m *mac) ProgramVersion(_ context.Context, program string, tools []workspace.HomeTool) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, program)
	if m.deaf[program] {
		return "", false, errors.New("no answer")
	}
	if said, ok := m.by[program]; ok {
		return said, said != "", nil
	}
	if len(tools) > 0 {
		return m.home, true, nil
	}
	return m.has, m.has != "" && m.err == nil, m.err
}

func (m *mac) set(has string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.has = has
}

func (m *mac) times() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.asked)
}

// commit is the files of one, for what verify reads of them.
type commit map[string]string

func (c commit) Files() map[string]bool {
	out := map[string]bool{}
	for name := range c {
		out[name] = false
	}
	return out
}
func (c commit) Read(name string) ([]byte, error) { return []byte(c[name]), nil }
func (commit) Shebang(string) string              { return "" }

// wanting is a world whose project asks for a Node, by the profile that checks it.
func wanting(t *testing.T, m *mac, profile, node string) *world {
	w := placing(t, &docks{})
	w.source.Settings.Profiles = []string{"generic", profile}
	files := commit{".ai/profiles/node/profile.yaml": "name: node\nchecks: [tests]\n"}
	if node != "" {
		files["package.json"] = `{"engines": {"node": "` + node + `"}, "scripts": {"test": "node t.js"}}`
	}
	var err error
	w.source.Asks, err = verify.Programs(w.source.Settings.Profiles, files)
	w.must(err)
	w.programs = m
	return w
}

const wantedNode = "the project asks for Node >=22 (engines.node in package.json), and the sandbox finds "

// A project whose checks need a newer Node than the sandbox finds, or any where it finds none, gets no
// run: nothing is made and nothing is spent, and the person reads both versions and the file.
func TestNoRunIsStartedThatAnOldProgramWouldFail(t *testing.T) {
	for name, c := range map[string]struct{ has, says string }{
		"older": {"v18.19.0", wantedNode + "18.19.0"}, "none": {"", wantedNode + "none"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &mac{has: c.has}
				w := wanting(t, m, "node", ">=22")
				w.queued("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if p := w.now(); !strings.Contains(p.Suspended, c.says) || !strings.Contains(p.Suspended, "brew install node") || !strings.Contains(p.Suspended, "Tools in your home folder") ||
					len(w.trees.made()) != 0 || len(w.agent.requests()) != 0 || len(w.runs()) != 0 {
					t.Fatalf("suspended %q, trees %v, runs %v", p.Suspended, w.trees.made(), w.runs())
				}
				w.task("b")
				l := w.leader(w.store)
				_, by := l.StartManual(w.ctx, w.project, "b")
				_, anew := l.StartNew(w.ctx, w.project, fresh("c"))
				for _, err := range []error{by, anew} {
					if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) {
						t.Errorf("by hand: %v", err)
					}
				}
				if _, err := w.tasks.Read(root, "c"); err == nil {
					t.Error("the refused task was made")
				}

				// Once it is installed the autopilot goes on by one press.
				m.set("v22.3.0")
				w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
				settle()
				if len(w.runs()) != 1 || w.now().Suspended != "" {
					t.Errorf("after the install: %q, runs %v", w.now().Suspended, w.runs())
				}
			})
		})
	}
}

// The Node a person let the project read from their home folder is the project's Node: with a fitting one
// every start goes, and with an old one none does.
func TestTheNodeAPersonAllowedCounts(t *testing.T) {
	for name, c := range map[string]struct {
		home string
		goes bool
	}{"it fits": {"v22.3.0", true}, "it is old too": {"v20.1.0", false}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := wanting(t, &mac{has: "v18.0.0", home: c.home}, "node", ">=22")
				w.fixes()
				w.must(w.engine(w.store).SetHomeTool(w.ctx, w.project, "nvm", c.home))
				l := w.fixer()
				w.shelved(l, c.home)
				w.task("b")
				_, by := l.StartManual(w.ctx, w.project, "b")
				_, fix := l.StartFix(w.ctx, w.project, smallFix("f"), false, nil)
				for _, err := range []error{by, fix} {
					if (err == nil) != c.goes || err != nil && !strings.Contains(err.Error(), "finds "+c.home[1:]+": choose") {
						t.Errorf("by hand: %v", err)
					}
				}
				before := len(w.runs())
				w.queued("a")
				defer run(w, l)()
				settle()
				if (w.now().Suspended == "") != c.goes || (len(w.runs()) > before) != c.goes {
					t.Errorf("the autopilot: %q, runs %d after %d", w.now().Suspended, len(w.runs()), before)
				}
			})
		})
	}
}

// A small fix is held and told as any other run.
func TestASmallFixAsksForItsProgramsToo(t *testing.T) {
	w := wanting(t, &mac{has: "v18.0.0"}, "node", ">=22")
	w.fixes()
	if _, err := w.fixer().StartFix(w.ctx, w.project, smallFix("a"), false, nil); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), wantedNode+"18.0.0") {
		t.Errorf("an old Node: %v", err)
	}
	if _, err := w.tasks.Read(root, "a"); err == nil || len(w.trees.made()) != 0 {
		t.Errorf("something was made: %v, trees %v", err, w.trees.made())
	}
	w = wanting(t, &mac{has: "v26.0.0"}, "node", "^22")
	w.fixes()
	w.told(w.fix("a").ID, "26.0.0")
}

// Where the version may do, or no check starts the program here, the run begins and its journal says so
// before the first stage does anything.
func TestARunSaysThatItGoesOnWithAnotherVersion(t *testing.T) {
	for name, c := range map[string]struct {
		has, profile, says string
		contained, ci      bool
	}{
		"newer than asked":       {has: "v26.1.0", profile: "node", says: "26.1.0"},
		"older, and not checked": {has: "v18.0.0", profile: "go", says: "18.0.0"},
		"nothing is checked":     {has: "v18.0.0", profile: "generic", says: "18.0.0"},
		"checked in a container": {has: "v18.0.0", profile: "node", says: "18.0.0", contained: true},
		"the full set is CI's":   {has: "v18.0.0", profile: "node", says: "18.0.0", ci: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				wants := ">=22"
				if name == "newer than asked" {
					wants = "^22"
				}
				w := wanting(t, &mac{has: c.has}, c.profile, wants)
				if c.ci {
					w.source.Settings.FullRun = "ci"
				}
				if c.contained {
					w.containers = &docks{found: devilbox()}
					w.must(w.engine(w.store).AllowContainer(w.ctx, w.project, *devilbox()))
				}
				w.task("b")
				r, err := w.leader(w.store).StartManual(w.ctx, w.project, "b")
				w.must(err)
				w.told(r.ID, c.says)
				w.must(w.engine(w.store).Cancel(w.ctx, r.ID, ""))

				w.queued("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				at := slices.IndexFunc(w.runs(), func(r nodes.Run) bool { return r.Task == "a" })
				if at < 0 {
					t.Fatalf("not started: %q", w.now().Suspended)
				}
				w.told(w.runs()[at].ID, c.says)
			})
		})
	}
}

// told holds the second event of a run to be the words about its programs.
func (w *world) told(run, says string) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: run})
		if err == nil && (len(events) < 2 || events[1].Type != "run.programs" || !strings.HasSuffix(events[1].Reason, "the sandbox finds "+says)) {
			w.t.Errorf("the run began with %+v", events[:min(3, len(events))])
		}
		return err
	})
}

// A project that asks for nothing, or for what is there, hears nothing, and only one that names a version
// has the sandbox asked. What cannot be learnt holds nobody.
func TestAFittingOrUnknownVersionHoldsNobody(t *testing.T) {
	for name, c := range map[string]struct {
		node  string
		has   string
		err   error
		files error
		asks  bool
	}{
		"nothing asked":         {has: "v18.0.0"},
		"it fits":               {node: ">=22", has: "v22.0.0", asks: true},
		"no answer":             {node: ">=22", err: errors.New("the sandbox does not work here"), asks: true},
		"an answer of nonsense": {node: ">=22", has: "Welcome!", asks: true},
		"files not to be read":  {node: ">=22", has: "v18.0.0", files: errors.New("git did not answer")},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &mac{has: c.has, err: c.err}
				w := wanting(t, m, "node", c.node)
				w.source.AsksErr = c.files
				w.queued("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if len(w.runs()) != 1 || w.now().Suspended != "" {
					t.Fatalf("%q, runs %v", w.now().Suspended, w.runs())
				}
				if said := w.events(w.runs()[0].ID, "run.programs"); len(said) != 0 {
					t.Errorf("said %+v", said)
				}
				if (m.times() > 0) != c.asks {
					t.Errorf("the sandbox was asked %d times", m.times())
				}
			})
		})
	}
}

// several is a world whose project names a Node, a PHP and a Python, with checks that start the first two.
func several(t *testing.T, m *mac, node string) *world {
	w := placing(t, &docks{})
	w.source.Settings.Profiles = []string{"generic", "node", "php"}
	files := commit{
		".ai/profiles/node/profile.yaml": "name: node\nchecks: [tests]\n",
		".ai/profiles/php/profile.yaml":  "name: php\nchecks: [tests]\n",
		"package.json":                   `{"engines": {"node": "` + node + `"}, "scripts": {"test": "node t.js"}}`,
		"composer.json":                  `{"require": {"php": "^8.4"}, "require-dev": {"phpunit/phpunit": "^11"}}`,
		".python-version":                "3.12\n",
	}
	var err error
	w.source.Asks, err = verify.Programs(w.source.Settings.Profiles, files)
	w.must(err)
	w.programs = m
	return w
}

const (
	oldPHP    = "the project asks for PHP ^8.4 (require.php in composer.json), and the sandbox finds 8.1.0"
	oldPython = "the project asks for Python 3.12 (.python-version), and the sandbox finds 3.11.4"
)

// Each program a project names is asked once, and each that stops the run is named with what mends it.
// Another Python is told and stops nothing.
func TestEveryProgramAProjectNamesIsAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mac{by: map[string]string{"node": "v22.3.0", "php": "PHP 8.1.0 (cli)", "python3": "Python 3.11.4"}}
		w := several(t, m, ">=22")
		w.task("b")
		_, err := w.leader(w.store).StartManual(w.ctx, w.project, "b")
		if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), oldPHP+": ") || !strings.Contains(err.Error(), "brew install php") ||
			!strings.Contains(err.Error(), "brew install composer") || !strings.Contains(err.Error(), "Herd") || !strings.Contains(err.Error(), "Tools in your home folder") ||
			strings.Contains(err.Error(), "Node") || strings.Contains(err.Error(), "Python") {
			t.Errorf("an old PHP: %v", err)
		}
		if !slices.Equal(m.asked, []string{"node", "php", "python3"}) {
			t.Errorf("asked %q", m.asked)
		}

		m.by["node"] = "v18.0.0"
		_, err = w.leader(w.store).StartManual(w.ctx, w.project, "b")
		if err == nil || !strings.Contains(err.Error(), wantedNode+"18.0.0: install a newer one with `brew install node`") ||
			!strings.Contains(err.Error(), "read; "+oldPHP+": ") {
			t.Errorf("an old Node too: %v", err)
		}

		m.by = map[string]string{"node": "v22.3.0", "php": "PHP 8.4.1 (cli)", "python3": "Python 3.11.4"}
		r, err := w.leader(w.store).StartManual(w.ctx, w.project, "b")
		w.must(err)
		w.told(r.ID, "3.11.4")
	})
}

// What is only told is told whole, and a question that fails says nothing of its program.
func TestWhatIsToldOfSeveralPrograms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &mac{by: map[string]string{"node": "v26.0.0", "php": "PHP 8.4.1 (cli)", "python3": "Python 3.11.4"}}
		w := several(t, m, "^22")
		w.task("b")
		r, err := w.leader(w.store).StartManual(w.ctx, w.project, "b")
		w.must(err)
		said := w.events(r.ID, "run.programs")
		want := "the project asks for Node ^22 (engines.node in package.json), and the sandbox finds 26.0.0; " + oldPython
		if len(said) != 1 || said[0].Reason != want {
			t.Errorf("told %+v", said)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		m := &mac{by: map[string]string{"php": "PHP 8.1.0 (cli)", "python3": "Python 3.12.1"}, deaf: map[string]bool{"node": true}}
		w := several(t, m, ">=22")
		w.task("b")
		_, err := w.leader(w.store).StartManual(w.ctx, w.project, "b")
		if err == nil || !strings.Contains(err.Error(), oldPHP) || strings.Contains(err.Error(), "Node") {
			t.Errorf("beside a question that failed: %v", err)
		}
	})
}

// Where a PHP of Herd's is allowed already, it goes before any that is installed: another choice there
// is what mends an old one.
func TestAnOldPHPOfHerdsIsMendedByAnotherChoice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := several(t, &mac{by: map[string]string{"node": "v22.3.0", "php": "PHP 8.1.0 (cli)", "python3": "Python 3.12.1"}}, ">=22")
		w.fixes()
		w.must(w.engine(w.store).SetHomeTool(w.ctx, w.project, "herd", "php81"))
		l := w.fixer()
		l.HomeTools = phps{}
		w.task("b")
		_, err := l.StartManual(w.ctx, w.project, "b")
		if err == nil || !strings.Contains(err.Error(), oldPHP+": choose a newer version of Herd's") || strings.Contains(err.Error(), "brew install") {
			t.Errorf("an old PHP of Herd's: %v", err)
		}
	})
}

// phps is a home folder whose every PHP of Herd's is there.
type phps struct{}

func (phps) Versions(string) ([]string, error) { return nil, nil }
func (phps) Open(workspace.HomeTool) (workspace.HomeFolder, error) {
	return workspace.HomeFolder{Program: "/h/php81", Command: "php", Read: []string{"/h/php81"}}, nil
}
