package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/workspace"
)

// programMac is a Mac as a test has it: what its programs say, which are missing and what the forge of
// each project, by its folder's name, holds. It counts what it was asked.
type programMac struct {
	// Machine is what else starts runs need; the page "This Mac" asks none of it.
	runs.Machine

	missing  []string
	said     map[string]string
	services map[string]forge.Words
	logins   map[string][]string
	fails    map[string]error

	mu    sync.Mutex
	asked []string
}

func (m *programMac) asks(what string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, what)
}

func (m *programMac) questions() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(slices.Values(m.asked))
}

func (m *programMac) ProgramVersion(_ context.Context, program string, tools []workspace.HomeTool) (string, bool, error) {
	m.asks("version " + program)
	switch said, ok := m.said[program]; {
	case len(tools) != 0:
		return "", false, errors.New("no tool of the home folder is one of Reel's")
	case !ok:
		return "", false, nil
	case said == "":
		return "", false, errors.New("dyld: not loaded at /Users/ada/bin/" + program)
	default:
		return said, true, nil
	}
}

func (m *programMac) Accounts(_ context.Context, root string) ([]string, forge.Words, error) {
	name := filepath.Base(root)
	m.asks("accounts " + m.services[name].SignIn)
	return m.logins[name], m.services[name], m.fails[name]
}

var (
	onGitHub = forge.Words{Service: "GitHub", SignIn: "gh auth login"}
	onGitLab = func(host string) forge.Words {
		return forge.Words{Service: "GitLab", SignIn: "glab auth login --hostname " + host}
	}
)

type shownProgram struct {
	Name  string `json:"name"`
	Found bool   `json:"found"`
}

type shownAnswer struct {
	Version string `json:"version"`
	Account string `json:"account"`
	Project string `json:"project"`
}

// machinePage serves a Reel on that Mac with a project for each service named, "app" first.
func machinePage(t *testing.T, m *programMac) (*reeltest.Env, string) {
	t.Helper()
	e := reeltest.New(t)
	for _, name := range slices.Sorted(maps.Keys(m.services)) {
		if name != "app" {
			e.AddProject(name)
		}
	}
	d := e.Deps()
	d.Programs, d.Missing, d.Machine = m, func() []string { return m.missing }, m
	d.Words = func(_ context.Context, root string) forge.Words {
		if words, ok := m.services[filepath.Base(root)]; ok {
			return words
		}
		return forge.Words{Service: "origin"}
	}
	e.Serve(d)
	return e, "/projects/" + e.Project.ID + "/machine"
}

// answered asks for the answers as the page does right after it is shown.
func answered(t *testing.T, e *reeltest.Env, at, version string) (map[string]shownAnswer, string) {
	t.Helper()
	page := e.Get(at, "X-Inertia: true", "X-Inertia-Version: "+version, "X-Inertia-Partial-Component: Machine", "X-Inertia-Partial-Data: answers")
	var out map[string]shownAnswer
	page.Prop(t, "answers", &out)
	return out, page.HTML
}

func TestThisMacListsTheProgramsReelUses(t *testing.T) {
	m := &programMac{
		missing:  []string{"glab"},
		said:     map[string]string{"git": "git version 2.51.0", "gh": "gh version 2.80.0 (2026-09-30)", "claude": "2.1.345 (Claude Code)"},
		services: map[string]forge.Words{"app": onGitHub},
		logins:   map[string][]string{"app": {"ada-secret"}},
	}
	e, at := machinePage(t, m)
	full := e.Get(at)
	var listed []shownProgram
	full.Prop(t, "programs", &listed)
	if want := []shownProgram{{"git", true}, {"gh", true}, {"glab", false}, {"claude", true}}; !slices.Equal(listed, want) {
		t.Errorf("%+v", listed)
	}
	// The page is shown at once: the answers are asked for after it, and nothing was asked yet.
	if _, ok := full.Props["answers"]; ok || !strings.Contains(full.HTML, `"deferredProps":{"default":["answers"]}`) || len(m.questions()) != 0 {
		t.Fatalf("answers came with the page: %v", m.questions())
	}
	// And kept for a minute, so that a setting saved on the page asks nothing again.
	if !strings.Contains(full.HTML, `"onceProps":{"answers":{"prop":"answers","expiresAt":`) {
		t.Error("the answers are not kept:", full.HTML)
	}
	answers, body := answered(t, e, at, full.Version)
	want := map[string]shownAnswer{
		"git":    {Version: "2.51.0"},
		"gh":     {Version: "2.80.0", Account: "yes", Project: "app"},
		"glab":   {},
		"claude": {Version: "2.1.345"},
	}
	if !maps.Equal(answers, want) {
		t.Errorf("%+v", answers)
	}
	if got := m.questions(); !slices.Equal(got, []string{"accounts gh auth login", "version claude", "version gh", "version git"}) {
		t.Error(got)
	}
	if strings.Contains(full.HTML+body, "ada-secret") {
		t.Error("a login reached the page")
	}
	again := e.Get(at, "X-Inertia: true", "X-Inertia-Version: "+full.Version, "X-Inertia-Except-Once-Props: answers")
	if strings.Contains(again.HTML, "deferredProps") || len(m.questions()) != 4 {
		t.Error("asked again:", again.HTML)
	}
}

// Of several servers the worst is told, with the project it is about and nothing of the server, the
// login or what was said of a failure.
func TestThisMacTellsTheWorstAccountOfAServiceAndNoMore(t *testing.T) {
	for name, c := range map[string]struct {
		fails   map[string]error
		logins  map[string][]string
		account string
		project string
	}{
		"one signed out": {
			logins:  map[string][]string{"one": {"ada-secret"}},
			account: "no", project: "two",
		},
		"refused": {
			logins:  map[string][]string{"one": {"ada-secret"}, "two": {"ada-secret"}},
			fails:   map[string]error{"two": fmt.Errorf("glab on two.example.org: %w", forge.ErrAccount)},
			account: "no", project: "two",
		},
		"one not known": {
			logins:  map[string][]string{"one": {"ada-secret"}},
			fails:   map[string]error{"two": errors.New("dial two.example.org: no route to host")},
			account: "unknown", project: "two",
		},
		"signed out is worse than not known": {
			fails:   map[string]error{"one": errors.New("dial one.example.org: no route to host")},
			account: "no", project: "two",
		},
		"both signed in": {
			logins:  map[string][]string{"one": {"ada-secret"}, "two": {"ada-secret"}},
			account: "yes", project: "one",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := &programMac{
				said:     map[string]string{"git": "", "glab": "glab dev"},
				services: map[string]forge.Words{"one": onGitLab("one.example.org"), "two": onGitLab("two.example.org")},
				logins:   c.logins, fails: c.fails,
			}
			e, at := machinePage(t, m)
			full := e.Get(at)
			answers, body := answered(t, e, at, full.Version)
			if got := answers["glab"]; got != (shownAnswer{Version: "glab dev", Account: c.account, Project: c.project}) {
				t.Errorf("%+v", got)
			}
			// Neither a program that did not answer nor one the sandbox does not find has a version.
			if answers["git"] != (shownAnswer{}) || answers["gh"] != (shownAnswer{}) || answers["claude"] != (shownAnswer{}) {
				t.Errorf("%+v", answers)
			}
			// The projects' folders are on the page anyway; the servers, the logins and the errors are not.
			for _, secret := range []string{"ada-secret", "example.org", "auth login", "no route", "dyld", "/Users/ada"} {
				if strings.Contains(body, secret) {
					t.Errorf("%q reached the page: %s", secret, body)
				}
			}
		})
	}
}

// A missing program is named with the project that needs it, and is asked nothing.
func TestThisMacNamesTheProjectThatNeedsAMissingProgram(t *testing.T) {
	m := &programMac{missing: []string{"gh", "claude"}, services: map[string]forge.Words{"app": onGitHub}, said: map[string]string{"gh": "gh version 9.9.9"}}
	e, at := machinePage(t, m)
	answers, _ := answered(t, e, at, e.Get(at).Version)
	if answers["gh"] != (shownAnswer{Project: "app"}) || answers["glab"] != (shownAnswer{}) {
		t.Errorf("%+v", answers)
	}
	if got := m.questions(); !slices.Equal(got, []string{"version git", "version glab"}) {
		t.Error(got)
	}
}

// Where no program can be asked, as with no machine to carry runs out, the page says nothing of them.
func TestThisMacHasNoListOfProgramsWhereNoneCanBeAsked(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	d.Missing = func() []string { return nil }
	e.Serve(d)
	page := e.Get("/projects/" + e.Project.ID + "/machine")
	raw, _ := json.Marshal(page.Props)
	if _, ok := page.Props["programs"]; ok || strings.Contains(page.HTML, "deferredProps") {
		t.Error(string(raw))
	}
}
