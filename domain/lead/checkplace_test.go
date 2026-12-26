package lead_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// docks stands for Docker: what it shows of the project's folder, and how often it was asked.
type docks struct {
	workspace.Containers
	mu    sync.Mutex
	found *workspace.Container
	err   error
	asked int
}

func (d *docks) Find(context.Context, string) (workspace.Container, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	if d.found == nil || d.err != nil {
		return workspace.Container{}, false, d.err
	}
	return *d.found, true, nil
}

func (d *docks) set(found *workspace.Container, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.found, d.err = found, err
}

// devilbox is a container that shares the folder above the project's, with invented names.
func devilbox() *workspace.Container {
	return &workspace.Container{Name: "box-php-1", User: "devilbox", Running: true,
		Mounts: []workspace.Mount{{Source: "/work", Target: workspace.Shared, Write: true}}}
}

// placing is a world whose verify stage has Reel run the checks where the project lives.
func placing(t *testing.T, d *docks) *world {
	w := newWorld(t)
	route := processtest.Shipping(process.T1)
	for i := range route.Stages {
		route.Stages[i].Checks = route.Stages[i].Name == "verify"
		route.Stages[i].Place = route.Stages[i].Checks
	}
	w.source.Proc.Routes[process.T1] = route
	w.source.Settings = settings.Team{Profiles: []string{"go"}}
	w.containers = d
	return w
}

func (w *world) now() (p nodes.Project) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(w.project); return err })
	return p
}

// queued files a task and switches the autopilot on, with a daemon that runs until the test ends.
func (w *world) queued(id string) {
	w.t.Helper()
	w.task(id)
	w.must(w.tasks.Enqueue(root, id, 3))
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
}

// checked is where each verification was told to run.
func (w *world) checked() (out []executors.Place) {
	for _, req := range w.agent.requests() {
		if req.Stage == "verify" && req.Checks != nil {
			out = append(out, req.Checks.Place)
		}
	}
	return out
}

// Nothing is spent on a task whose checks have nowhere to run: the autopilot is suspended before a
// tree is made, and a run by hand is refused.
func TestNoTaskIsStartedThatHasNowhereToBeChecked(t *testing.T) {
	allowed := devilbox().Digest()
	stopped := devilbox()
	stopped.Running = false
	socket := devilbox()
	socket.Socket = true
	wider := devilbox()
	wider.Mounts = append(wider.Mounts, workspace.Mount{Source: "/private/docs", Target: "/docs", Write: true})
	for name, c := range map[string]struct {
		docks  *docks
		signs  string
		shared string
		allow  bool
		says   string
	}{
		"gone, never chosen": {docks: &docks{}, shared: "/work", says: "Devilbox shared"},
		"not chosen":         {docks: &docks{found: devilbox()}, says: "not chosen"},
		"changed":            {docks: &docks{found: wider}, allow: true, says: "has changed"},
		"stopped":            {docks: &docks{found: stopped}, allow: true, says: "is not running"},
		"holds Docker":       {docks: &docks{found: socket}, allow: true, says: "Docker's socket"},
		"silent":             {docks: &docks{err: workspace.ErrDockerSilent}, allow: true, says: "Docker does not answer"},
		"gone":               {docks: &docks{}, allow: true, says: "no container shares"},
		"another kind":       {docks: &docks{found: devilbox()}, signs: "a DDEV project (.ddev/)", allow: true, says: "a DDEV project"},
		"signs, no yes":      {signs: "a Lando project (.lando.yml)", says: "a Lando project"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := placing(t, c.docks)
				w.source.InContainer = c.signs
				w.must(w.engine(w.store).SawShared(w.ctx, c.shared))
				if c.allow {
					box := devilbox()
					if box.Digest() != allowed {
						t.Fatal("the digest moves by itself")
					}
					w.must(w.engine(w.store).AllowContainer(w.ctx, w.project, *box))
				}
				w.queued("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				p := w.now()
				if !strings.Contains(p.Suspended, c.says) || !strings.Contains(p.Suspended, "settings") || len(w.trees.made()) != 0 || len(w.agent.requests()) != 0 {
					t.Errorf("suspended %q, trees %v", p.Suspended, w.trees.made())
				}
				w.task("b")
				if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "b"); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says) {
					t.Errorf("by hand: %v", err)
				}
			})
		})
	}
}

// A Reel beside the one that carries the work runs no check in a container, an earlier yes to it or
// not, and takes no yes: the two would share its databases and projects. This Mac stays open to it.
func TestAReelBesideAnotherChecksInNoContainer(t *testing.T) {
	for name, allow := range map[string]bool{"not chosen": false, "allowed before": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := placing(t, &docks{found: devilbox()})
				r := w.manual("a")
				w.closed = true
				if allow {
					w.must(w.engine(w.store).AllowContainer(w.ctx, w.project, *devilbox()))
				}
				if err := w.leader(w.store).AllowPlace(w.ctx, w.project, devilbox().Digest()); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "stands beside") {
					t.Errorf("a yes: %v", err)
				}
				if view, err := w.leader(w.store).LookPlace(w.ctx, w.project); err != nil || view.Closed == "" {
					t.Errorf("the page is told %+v, %v", view, err)
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if places := w.checked(); len(places) == 0 || places[0].Digest != "" || !strings.Contains(places[0].Why, "stands beside") {
					t.Errorf("a run begun before is checked in %+v: %v", places, w.state(r.ID))
				}
				w.queued("b")
				settle()
				if p := w.now(); !strings.Contains(p.Suspended, "stands beside") || len(w.trees.made()) != 0 {
					t.Errorf("suspended %q, trees %v", p.Suspended, w.trees.made())
				}
				w.must(w.engine(w.store).SetCheckPlace(w.ctx, w.project, nodes.PlaceMac))
				w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
				settle()
				if len(w.trees.made()) == 0 {
					t.Errorf("nothing is taken for this Mac: %q", w.now().Suspended)
				}
			})
		})
	}
}

// Docker that is silent does not send a project that Devilbox is known to hold to this Mac. A project
// elsewhere runs as before: a stopped Docker stops nothing that does not need it.
func TestASilentDockerDoesNotSendADevilboxProjectToTheMac(t *testing.T) {
	for name, c := range map[string]struct {
		shared string
		starts bool
	}{
		"inside the shared folder": {shared: "/work"},
		"the shared folder itself": {shared: "/work/app"},
		"a sibling of it":          {shared: "/work/ap", starts: true},
		"none ever seen":           {starts: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := placing(t, &docks{err: workspace.ErrDockerSilent})
				w.must(w.engine(w.store).SawShared(w.ctx, c.shared))
				w.queued("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				if got := len(w.trees.made()) > 0; got != c.starts {
					t.Fatalf("started %v: %q", got, w.now().Suspended)
				}
				if places := w.checked(); c.starts && (len(places) == 0 || places[0].Kind != "") {
					t.Errorf("checked in %+v", places)
				}
			})
		})
	}
}

// The checks of an allowed project run in its container, in a tree beside the project, and the shared
// folder is remembered.
func TestAnAllowedRunIsCheckedInATreeBesideTheProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &docks{found: devilbox()}
		w := placing(t, d)
		w.must(w.engine(w.store).AllowContainer(w.ctx, w.project, *devilbox()))
		w.queued("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if len(w.trees.placed) != 1 || !strings.HasPrefix(w.trees.placed[0], root+".worktrees/reel-runs/") {
			t.Fatalf("placed %v: %q", w.trees.placed, w.now().Suspended)
		}
		places := w.checked()
		if len(places) == 0 || places[0] != (executors.Place{Kind: verify.InContainer, Digest: devilbox().Digest()}) {
			t.Errorf("checked in %+v", places)
		}
		for _, req := range w.agent.requests() {
			if req.Tree != w.trees.placed[0] {
				t.Errorf("%s works in %s", req.Stage, req.Tree)
			}
		}
		w.read(func(tx nodes.Tx) error {
			m, err := tx.Machine()
			if m.SharedFolder != "/work" {
				t.Errorf("the shared folder is %q", m.SharedFolder)
			}
			return err
		})
	})
}

// Each attempt asks anew: what a person chose meanwhile holds for the next check, and a run begun
// before Reel ran checks in containers goes on on this Mac with nothing asked.
func TestWhatIsChosenHoldsFromTheNextCheck(t *testing.T) {
	for name, c := range map[string]struct {
		older  bool
		choose func(*world, *nodes.Engine) error
		want   executors.Place
		asks   bool
	}{
		"begun before": {older: true},
		"this Mac":     {choose: func(w *world, e *nodes.Engine) error { return e.SetCheckPlace(w.ctx, w.project, nodes.PlaceMac) }},
		"taken back": {
			choose: func(w *world, e *nodes.Engine) error { return e.SetCheckPlace(w.ctx, w.project, nodes.PlaceUnchosen) },
			want:   executors.Place{Kind: verify.InContainer}, asks: true,
		},
		"signs": {
			choose: func(w *world, _ *nodes.Engine) error { w.source.InContainer = "a devcontainer is defined"; return nil },
			want:   executors.Place{Kind: verify.InContainer}, asks: false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &docks{found: devilbox()}
				w := placing(t, d)
				if c.older {
					route := w.source.Proc.Routes[process.T1]
					for i := range route.Stages {
						route.Stages[i].Place = false
					}
				}
				w.must(w.engine(w.store).AllowContainer(w.ctx, w.project, *devilbox()))
				r := w.manual("a")
				if c.choose != nil {
					w.must(c.choose(w, w.engine(w.store)))
				}
				stop := w.daemon(w.store)
				defer stop()
				settle()
				places := w.checked()
				if len(places) == 0 {
					t.Fatal(w.state(r.ID))
				}
				got := places[0]
				why := got.Why
				got.Why = ""
				if got != c.want || (d.asked > 0) != c.asks {
					t.Errorf("checked in %+v, Docker asked %d times", places[0], d.asked)
				}
				if name == "signs" && !strings.Contains(why, "devcontainer") {
					t.Errorf("why: %q", why)
				}
			})
		})
	}
}

// Nothing of Reel's starts git in a project whose files a check changed: the autopilot takes nothing,
// a start by hand is refused and a run waits, until a person has looked.
func TestNothingGoesOnInAProjectGitIsHeldOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := placing(t, &docks{})
		r := w.manual("a")
		w.must(w.engine(w.store).HoldGit(w.ctx, root, []string{".git/config"}))
		t.Cleanup(func() { workspace.ReleaseGit(root) })
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting || len(w.agent.requests()) != 0 {
			t.Fatal(w.state(r.ID))
		}
		if a := w.attempts(r.ID); len(a) == 0 || !strings.Contains(a[len(a)-1].Failure.Message, "I have looked") {
			t.Errorf("the run does not say why it waits: %+v", a)
		}
		w.task("b")
		if _, err := w.leader(w.store).StartManual(w.ctx, w.project, "b"); !errors.Is(err, workspace.ErrGitHeld) {
			t.Errorf("by hand: %v", err)
		}
		w.queued("c")
		w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
		settle()
		if p := w.now(); !strings.Contains(p.Suspended, "I have looked") || len(w.trees.made()) != 0 {
			t.Errorf("suspended %q", p.Suspended)
		}
		w.must(w.engine(w.store).Looked(w.ctx, w.project))
		w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
		settle()
		if len(w.trees.made()) == 0 {
			t.Errorf("nothing is taken after the look: %q", w.now().Suspended)
		}
	})
}

// A run that waits because its checks could not run in the container, and an autopilot suspended for a
// reason of a container, are told away from the page, in Reel's words: no path of this Mac and nothing
// of the report goes out.
func TestAContainerThatStopsTheWorkIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := placing(t, &docks{found: devilbox()})
		p := &phone{token: []byte(bot("111111111"))}
		e := w.engine(w.store)
		w.must(e.SetChat(w.ctx, "42", "Ada"))
		w.must(e.SetNotify(w.ctx, nodes.NotifyManual, true))
		w.must(e.SetNotify(w.ctx, nodes.NotifyAutopilot, true))
		w.must(e.AllowContainer(w.ctx, w.project, *devilbox()))
		report := verify.Unplaced("the container box-php-1 stopped: " + root + " SECRET-WORD")
		w.agent.do = func(req executors.Request) turn {
			if req.Stage != "verify" {
				return turn{}
			}
			return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Verification,
				Artifact: []byte("---\nresult: failed\nchecks: blocked\n---\n# Verification\n" + report.Section())}}
		}
		r := w.manual("a")
		stop := run(w, w.teller(w.store, p))
		settle()
		stop()
		if got := w.run(r.ID); got.Status != nodes.RunWaiting {
			t.Fatal(w.state(r.ID))
		}
		said := p.messages()
		if len(said) != 1 || !strings.Contains(said[0], "a") {
			t.Fatalf("a waiting run made %q", said)
		}
		w.containers.(*docks).set(devilbox(), workspace.ErrDockerSilent)
		w.queued("b")
		stop = run(w, w.teller(w.store, p))
		settle()
		stop()
		if w.now().Suspended == "" {
			t.Fatal("nothing suspended the autopilot")
		}
		said = p.messages()
		if len(said) != 2 {
			t.Fatalf("a suspension made %q", said)
		}
		for _, message := range append(said, p.shown[0].Body, p.shown[len(p.shown)-1].Body) {
			if strings.Contains(message, root) || strings.Contains(message, "SECRET-WORD") || strings.Contains(message, devilbox().Digest()) {
				t.Errorf("the message tells too much: %q", message)
			}
		}
	})
}

// A script of a project git is held off runs outside the sandbox and may run git there: it waits, and
// does not fail, until a person has looked.
func TestAScriptWaitsWhileGitIsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newAfter(t)
		r := a.landed("a")
		a.must(a.engine(a.store).HoldGit(a.ctx, root, []string{".git/config"}))
		t.Cleanup(func() { workspace.ReleaseGit(root) })
		stop := a.serve()
		defer stop()
		settle()
		if got := a.script(r.ID); len(a.runner.starts()) != 0 || got.State == nodes.ScriptFailed {
			t.Fatalf("%+v, started %d", got, len(a.runner.starts()))
		}
		a.must(a.engine(a.store).Looked(a.ctx, a.project))
		settle()
		if len(a.runner.starts()) != 1 {
			t.Errorf("started %d times after the look: %+v", len(a.runner.starts()), a.script(r.ID))
		}
	})
}
