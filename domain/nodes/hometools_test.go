package nodes_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A project begins with nothing allowed. A person allows one version of each manager, changes one
// without the other and takes each back; every change is theirs in the journal.
func TestAPersonAllowsToolsOneByOne(t *testing.T) {
	h := newHarness(t, nodes.Off)
	if p := h.projectNow(); p.HomeTools != "" {
		t.Fatalf("a new project has %q", p.HomeTools)
	}
	for _, c := range []struct{ manager, version, want string }{
		{"pyenv", "3.12.1", "pyenv/3.12.1"},
		{"nvm", "v20.1.0", "nvm/v20.1.0 pyenv/3.12.1"},
		{"nvm", "v22.0.0", "nvm/v22.0.0 pyenv/3.12.1"},
		{"nvm", "v22.0.0", "nvm/v22.0.0 pyenv/3.12.1"},
		{"pyenv", "", "nvm/v22.0.0"},
		{"nvm", "", ""},
	} {
		h.must(h.engine.SetHomeTool(h.ctx, h.project, c.manager, c.version))
		if p := h.projectNow(); p.HomeTools != c.want {
			t.Errorf("%s %s: %q", c.manager, c.version, p.HomeTools)
		}
	}
	var said []string
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(0, 0)
		for _, ev := range events {
			if ev.Type == "project.home_tools" {
				said = append(said, string(ev.Actor)+" "+ev.Reason)
			}
		}
		return err
	}))
	if want := []string{"person pyenv 3.12.1", "person nvm v20.1.0", "person nvm v22.0.0", "person pyenv off", "person nvm off"}; !slices.Equal(said, want) {
		t.Errorf("the journal says %q", said)
	}
}

func TestWhatIsNoToolIsNotAllowed(t *testing.T) {
	h := newHarness(t, nodes.Off)
	for _, c := range [][2]string{{"ssh", "v1"}, {"", "v1"}, {"rustup", "stable"}, {"nvm", ".."}, {"nvm", "."}, {"nvm", "a/b"}, {"nvm", "/"},
		{"nvm", "~"}, {"nvm", "v20 pyenv/3"}, {"nvm", "v20\npyenv/3"}, {"nvm", ".ssh"}, {"../..", "x"}} {
		if err := h.engine.SetHomeTool(h.ctx, h.project, c[0], c[1]); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%q: %v", c, err)
		}
	}
	if p := h.projectNow(); p.HomeTools != "" {
		t.Errorf("allowed %q", p.HomeTools)
	}
}

// An agent that reached this way allows itself nothing, and takes back nothing of a person's.
func TestAnAgentAllowsItselfNoTool(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.SetHomeTool(h.ctx, h.project, "nvm", "v20.1.0"))
	agent := nodes.As(h.ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})
	for _, version := range []string{"v22.0.0", ""} {
		if err := h.engine.SetHomeTool(agent, h.project, "nvm", version); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%q: %v", version, err)
		}
	}
	if p := h.projectNow(); p.HomeTools != "nvm/v20.1.0" {
		t.Errorf("now %q", p.HomeTools)
	}
}

// A PHP of Herd's is allowed and taken back beside the others, under the name of its one program.
func TestAPersonAllowsAndTakesBackAPHPOfHerds(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.must(h.engine.SetHomeTool(h.ctx, h.project, "nvm", "v20.1.0"))
	h.must(h.engine.SetHomeTool(h.ctx, h.project, "herd", "php84"))
	if p := h.projectNow(); p.HomeTools != "herd/php84 nvm/v20.1.0" {
		t.Errorf("kept %q", p.HomeTools)
	}
	for _, name := range []string{"composer", "expose", "php", "php84-fpm", "v8.4"} {
		if err := h.engine.SetHomeTool(h.ctx, h.project, "herd", name); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%q: %v", name, err)
		}
	}
	h.must(h.engine.SetHomeTool(h.ctx, h.project, "herd", ""))
	if p := h.projectNow(); p.HomeTools != "nvm/v20.1.0" {
		t.Errorf("taken back: %q", p.HomeTools)
	}
}
