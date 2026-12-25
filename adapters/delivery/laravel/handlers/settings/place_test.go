package settings_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/workspace"
)

// shared is a Docker whose Devilbox shares the folder above the project, with invented names.
type shared struct {
	workspace.Containers
	mu  sync.Mutex
	box workspace.Container
}

func (s *shared) Find(context.Context, string) (workspace.Container, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.box, true, nil
}

type placeAnswer struct {
	Choice, Found, Error, Shared, Trees string
	Changed                             bool
	Tampered                            []string
	AllowedAt                           *string
	Container                           *struct {
		Name, Folder, Digest, Start string
		Mounts                      []struct {
			Source string
			New    bool
		}
	}
}

// The yes is for the container whose digest the page was given; paths of the home folder read "~".
func TestAContainerIsAllowedAsThePageShowsIt(t *testing.T) {
	e := reeltest.New(t)
	home := filepath.Dir(e.Project.Path)
	docks := &shared{box: workspace.Container{
		Name: "box-php-1", User: "devilbox", Running: true, Dir: "/shared/httpd/app", StackDir: filepath.Join(home, "stack"),
		Mounts: []workspace.Mount{{Source: home, Target: workspace.Shared, Write: true}},
	}}
	d := e.Deps()
	d.Home = home
	d.Places = &lead.Leader{Engine: e.Engine, Containers: docks, Head: func(context.Context, string) (string, error) { return "abc", nil }}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	read := func() (out placeAnswer) {
		t.Helper()
		response, err := e.Client().Get(url + at + "/place")
		e.Must(err)
		defer response.Body.Close()
		e.Must(json.NewDecoder(response.Body).Decode(&out))
		return out
	}
	project := func() (p nodes.Project) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(e.Project.ID); return err }))
		return p
	}
	first := read()
	if first.Choice != "" || first.Found != "container" || first.Container == nil || first.Shared != "~" || first.Container.Start != "docker compose up -d in ~/stack" ||
		first.Trees != "~/app.worktrees/reel-runs" || first.Container.Mounts[0].Source != "~" {
		t.Fatalf("%+v %+v", first, first.Container)
	}
	if got := refusal(e, e.Post(at, at+"/place/allow", `{"digest":"old"}`), "action"); got == "" || project().CheckPlace != nodes.PlaceUnchosen {
		t.Errorf("another container was allowed: %q, %+v", got, project())
	}
	e.Post(at, at+"/place/allow", `{"digest":"`+first.Container.Digest+`"}`)
	if got := read(); got.Choice != "container" || got.AllowedAt == nil || got.Changed {
		t.Fatalf("%+v", got)
	}
	docks.mu.Lock()
	docks.box.Mounts = append(slices.Clone(docks.box.Mounts), workspace.Mount{Source: filepath.Join(home, "docs"), Target: "/docs", Write: true})
	docks.mu.Unlock()
	changed := read()
	if !changed.Changed || changed.Container.Mounts[1].Source != "~/docs" || !changed.Container.Mounts[1].New || changed.Container.Mounts[0].New {
		t.Errorf("%+v %+v", changed, changed.Container)
	}
	e.Post(at, at+"/place", `{"value":"mac"}`)
	if got := project(); got.CheckPlace != nodes.PlaceMac || got.PlaceDigest != "" {
		t.Errorf("%+v", got)
	}
	e.Post(at, at+"/place", `{"value":""}`)
	if got := project(); got.CheckPlace != nodes.PlaceUnchosen {
		t.Errorf("%+v", got)
	}
	if got := refusal(e, e.Post(at, at+"/place", `{"value":"container"}`), "action"); got == "" {
		t.Error("a container was chosen with nothing shown")
	}
}

// A project git is held off still has its settings: they name the changed files, ask git nothing and
// take the person's look.
func TestTheSettingsOpenWhileGitIsHeld(t *testing.T) {
	e := reeltest.New(t)
	e.Must(os.MkdirAll(e.Project.Path, 0o755))
	e.Must(e.Engine.HoldGit(e.Ctx, e.Project.Path, []string{".git/config", "<tree>/.reel"}))
	t.Cleanup(func() { workspace.ReleaseGit(e.Project.Path) })
	signs := processtest.New()
	signs.InContainer = "asked git"
	e.Engine.Source = signs
	d := e.Deps()
	d.Places = &lead.Leader{Engine: e.Engine, Head: func(context.Context, string) (string, error) { return "abc", nil }}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	if page := e.Get(at); page.Component != "Settings" {
		t.Fatalf("%d %s", page.Status, page.HTML)
	}
	response, err := e.Client().Get(url + at + "/place")
	e.Must(err)
	defer response.Body.Close()
	var got placeAnswer
	e.Must(json.NewDecoder(response.Body).Decode(&got))
	if !slices.Equal(got.Tampered, []string{".git/config", "<tree>/.reel"}) || got.Found == "other" || strings.Contains(got.Error, e.Project.Path) {
		t.Errorf("%+v", got)
	}
	e.Post(at, at+"/place/looked", `{}`)
	if workspace.GitHeld(e.Project.Path) != nil {
		t.Error("git is still held after the look")
	}
}
