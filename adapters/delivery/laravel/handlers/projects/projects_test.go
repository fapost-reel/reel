package projects_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/nodes"
)

// AC-10: a project is added on the page, under one name, and a path that is none says why.
func TestProjectsAreAdded(t *testing.T) {
	e := reeltest.Empty(t)
	home := t.TempDir()
	d := e.Deps()
	d.Home = home
	e.Serve(d)

	repo := func(name string) string {
		e.Must(os.MkdirAll(filepath.Join(home, name, ".git"), 0o700))
		return filepath.Join(home, name)
	}
	first, second := repo("first"), repo("second")
	e.Must(os.Symlink(first, filepath.Join(home, "link")))
	file := filepath.Join(home, "file")
	e.Must(os.WriteFile(file, nil, 0o600))
	worktree := filepath.Join(home, "worktree")
	e.Must(os.Mkdir(worktree, 0o700))
	e.Must(os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: x\n"), 0o600))

	add := func(path string) (reeltest.Page, string) {
		b, err := json.Marshal(map[string]string{"path": path})
		e.Must(err)
		page := e.Post("/", "/projects", string(b))
		var errs map[string]string
		page.Prop(t, "errors", &errs)
		return page, errs["path"]
	}
	// The first one leads out of the page that asks for a project.
	page, said := add("~/first/../first/")
	if said != "" || page.Component != "Settings" {
		t.Fatalf("%q at %s", said, page.Component)
	}
	if page, said := add(second); said != "" || page.Component != "Settings" || !strings.HasSuffix(page.URL, "/settings") {
		t.Errorf("%q", said)
	}
	for path, why := range map[string]string{
		first:                       "already a project",
		filepath.Join(home, "link"): "already a project",
		home:                        "git repository",
		worktree:                    "git repository",
		file:                        "not a folder",
		filepath.Join(home, "no"):   "not a folder",
		"first":                     "whole path",
		"":                          "whole path",
	} {
		if _, said := add(path); !strings.Contains(said, why) || strings.Contains(said, "constraint") {
			t.Errorf("%q: %q, want %q", path, said, why)
		}
	}
	var all []nodes.Project
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) (err error) {
		all, err = tx.Projects()
		return err
	}))
	if len(all) != 2 || all[0].Path != first {
		t.Errorf("%+v", all)
	}
}

// branched are folders whose default branch describes a board, or cannot be read.
type branched struct {
	attach.Folder
	board  bool
	failed error
}

func (b branched) Free(context.Context, string) error { return nil }

func (b branched) Empty(context.Context, string) (bool, error) { return false, nil }

func (b branched) Branch(context.Context, string) (attach.Branch, error) {
	return attach.Branch{Board: b.board}, b.failed
}

// AC-08: a project that brings a board opens where its moves are allowed. One whose branch cannot be read is added too.
func TestAProjectWithABoardOpensAtIt(t *testing.T) {
	e := reeltest.Empty(t)
	home := t.TempDir()
	for name, c := range map[string]struct {
		folder branched
		at     string
	}{
		"board":   {branched{board: true}, "/settings#team"},
		"none":    {branched{}, "/settings"},
		"unknown": {branched{failed: errors.New("git did not answer")}, "/settings"},
	} {
		d := e.Deps()
		d.Home, d.Acts = home, acts.New(e.Engine, nil, "")
		d.Acts.Folder = c.folder
		e.Serve(d)
		e.Must(os.MkdirAll(filepath.Join(home, name, ".git"), 0o700))
		led := ""
		e.Client().CheckRedirect = func(r *http.Request, _ []*http.Request) error { led = r.URL.String(); return nil }
		b, err := json.Marshal(map[string]string{"path": filepath.Join(home, name)})
		e.Must(err)
		if got := e.Post("/", "/projects", string(b)); got.Component != "Settings" || !strings.HasSuffix(led, c.at) {
			t.Errorf("%s: %s at %q, want %q", name, got.Component, led, c.at)
		}
	}
}
