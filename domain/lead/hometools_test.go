package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// shelf is a home folder that holds the versions of Node it names.
type shelf struct{ versions []string }

func (s *shelf) Versions(manager string) ([]string, error) {
	if manager != "nvm" {
		return nil, nil
	}
	return s.versions, nil
}

func (s *shelf) Open(tool workspace.HomeTool) (workspace.HomeFolder, error) {
	if tool.Manager != "nvm" || !slices.Contains(s.versions, tool.Version) {
		return workspace.HomeFolder{}, workspace.ErrNoHomeTool
	}
	return workspace.HomeFolder{Bin: "/h/bin", Read: []string{"/h/bin"}}, nil
}

func (w *world) shelved(l *lead.Leader, versions ...string) *shelf {
	s := &shelf{versions: versions}
	l.HomeTools = s
	return s
}

var chosen = []workspace.HomeTool{{Manager: "nvm", Version: "v20.1.0"}}

// A person chooses among what is there: a version that is not there is not kept.
func TestOnlyAVersionThatIsThereIsChosen(t *testing.T) {
	w := newWorld(t)
	l := w.leader(w.store)
	if err := l.ChooseHomeTool(w.ctx, w.project, "nvm", "v20.1.0"); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a Reel that knows no home folder: %v", err)
	}
	s := w.shelved(l, "v20.1.0", "v18.0.0")
	for _, c := range [][2]string{{"nvm", "v1.0.0"}, {"pyenv", "3.12.1"}, {"ssh", "v20.1.0"}} {
		if err := l.ChooseHomeTool(w.ctx, w.project, c[0], c[1]); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%q: %v", c, err)
		}
	}
	w.must(l.ChooseHomeTool(w.ctx, w.project, "nvm", "v20.1.0"))
	found, err := l.FoundHomeTools(w.ctx, w.project)
	if err != nil || len(found) != 3 || found[0].Name != "nvm" || found[0].Program != "Node" || found[0].Chosen != "v20.1.0" ||
		!slices.Equal(found[0].Versions, s.versions) || found[1].Name != "pyenv" || found[1].Chosen != "" || found[1].Versions != nil ||
		found[2].Name != "herd" || found[2].Program != "PHP" || found[2].Versions != nil {
		t.Errorf("%+v %v", found, err)
	}
	// One that is gone can still be taken back.
	s.versions = nil
	w.must(l.ChooseHomeTool(w.ctx, w.project, "nvm", ""))
}

// The choice is read at each attempt and told to every stage that runs something, and the files of the
// project have no say in it.
func TestEachAttemptIsToldTheToolsOfItsMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.guarded()
		w.source.Settings = settings.Team{Profiles: []string{"node"}, HooksShip: []string{"send.sh"}}
		e := w.engine(w.store)
		w.must(e.SetHomeTool(w.ctx, w.project, "nvm", "v20.1.0"))
		told := map[string][]workspace.HomeTool{}
		w.agent.do = func(req executors.Request) turn {
			told[req.Stage] = req.Tools
			if req.Stage == "verify" {
				w.must(e.SetHomeTool(w.ctx, w.project, "nvm", ""))
			}
			return turn{}
		}
		l := w.leader(w.store)
		w.shelved(l, "v20.1.0")
		w.auto("a", nodes.Free)
		defer run(w, l)()
		settle()
		if len(told) < 4 {
			t.Fatalf("told %v", told)
		}
		for stage, tools := range told {
			if after := stage == "consolidate" || stage == "ship"; after && tools != nil || !after && !slices.Equal(tools, chosen) {
				t.Errorf("%s: %v", stage, tools)
			}
		}
	})
}

// The scripts of the ship gate run where those of the others do.
func TestShipIsToldTheTools(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetHomeTool(w.ctx, w.project, "nvm", "v20.1.0"))
		l := w.leader(w.store)
		w.shelved(l, "v20.1.0")
		w.auto("a", nodes.Free)
		defer run(w, l)()
		settle()
		all := w.agent.requests()
		if last := all[len(all)-1]; last.Stage != "ship" || !slices.Equal(last.Tools, chosen) {
			t.Errorf("%s %v", last.Stage, last.Tools)
		}
	})
}

// A chosen version that is gone starts no run, by hand or by the autopilot, and the person is told
// which one and where to choose.
func TestAGoneVersionStartsNoRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.must(w.engine(w.store).SetHomeTool(w.ctx, w.project, "nvm", "v20.1.0"))
		l := w.leader(w.store)
		s := w.shelved(l)
		w.task("a")
		told := func(said string) bool {
			return strings.Contains(said, "v20.1.0") && strings.Contains(said, "nvm") && strings.Contains(said, "choose another in the project's settings")
		}
		if _, err := l.StartManual(w.ctx, w.project, "a"); !errors.Is(err, nodes.ErrRefused) || !told(err.Error()) {
			t.Errorf("by hand: %v", err)
		}
		w.enqueue("a", 1)
		w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, nodes.Free))
		defer run(w, l)()
		settle()
		var p nodes.Project
		w.read(func(tx nodes.Tx) (err error) { p, err = tx.Project(w.project); return err })
		if !told(p.Suspended) || len(w.agent.requests()) != 0 || len(w.trees.made()) != 0 {
			t.Errorf("suspended %q, started %v, trees %v", p.Suspended, w.agent.stages(), w.trees.made())
		}
		s.versions = []string{"v20.1.0"}
		w.must(w.engine(w.store).ResumeAutopilot(w.ctx, w.project))
		settle()
		if len(w.agent.requests()) == 0 {
			t.Error("nothing starts once the version is back")
		}
	})
}

// Both kinds of conversation are told the tools of the project.
func TestAConversationIsToldTheTools(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, l := newTalks(t)
		d.must(d.engine(d.store).SetHomeTool(d.ctx, d.project, "nvm", "v20.1.0"))
		d.shelved(l, "v20.1.0")
		r := d.auto("a", nodes.Free)
		defer run(d.world, l)()
		settle()
		c, _ := d.discuss(l, r.ID, "implement")
		if talk := d.heard(); !slices.Equal(talk.Tools, chosen) {
			t.Errorf("about a step: %v", talk.Tools)
		}
		d.must(c.Close(d.ctx))
		c, err := d.talk(l)
		d.must(err)
		if talk := d.heard(); !slices.Equal(talk.Tools, chosen) {
			t.Errorf("about a new task: %v", talk.Tools)
		}
		d.must(c.Close(d.ctx))
	})
}
