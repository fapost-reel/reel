package laravel_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/forge"
)

var gitlab = forge.Words{Service: "GitLab", Request: "merge request", SignIn: "glab auth login"}

// teamless is a checkout whose commit has no team's file.
type teamless struct{}

func (teamless) Base(context.Context, string) (string, error)              { return "abc1234", nil }
func (teamless) HasTeamFile(context.Context, string, string) (bool, error) { return false, nil }

type shownForge struct{ Service, Request, Tool string }

// A project's page has the words of its forge; a live refresh asks for none, since asking may start
// git or glab, and the asking has a limit of its own.
func TestAPageHasTheForgesWords(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	var asked atomic.Int32
	var left atomic.Int64
	d.Words = func(ctx context.Context, root string) forge.Words {
		asked.Add(1)
		if deadline, ok := ctx.Deadline(); ok {
			left.Store(int64(time.Until(deadline)))
		}
		if root != e.Project.Path {
			t.Errorf("asked about %q", root)
		}
		return gitlab
	}
	e.Serve(d)
	at := "/projects/" + e.Project.ID + "/queue"

	page := e.Get(at)
	var got shownForge
	page.Prop(t, "forge", &got)
	if got != (shownForge{"GitLab", "merge request", "glab"}) {
		t.Errorf("%+v", got)
	}
	if limit := time.Duration(left.Load()); limit <= 0 || limit > 2*time.Second {
		t.Errorf("asked with %v left", limit)
	}

	before := asked.Load()
	reload := e.Get(at, "X-Inertia: true", "X-Inertia-Version: "+page.Version,
		"X-Inertia-Partial-Component: "+page.Component, "X-Inertia-Partial-Data: projects,autopilot,runs,now")
	if reload.Status != 200 || reload.Props["projects"] == nil || reload.Props["forge"] != nil || asked.Load() != before {
		t.Errorf("a refresh: %d, asked %d more, %s", reload.Status, asked.Load()-before, reload.Props["forge"])
	}

	if unknown := e.Get("/projects/nobody/queue"); unknown.Status != 404 || unknown.Props["forge"] != nil || asked.Load() != before {
		t.Errorf("no such project: %d %s", unknown.Status, unknown.Props["forge"])
	}
}

func TestAPageWithoutAForgeHasNoWords(t *testing.T) {
	e := reeltest.New(t)
	e.Serve(e.Deps())
	if page := e.Get("/projects/" + e.Project.ID + "/queue"); page.Status != 200 || page.Props["forge"] != nil {
		t.Errorf("%d %s", page.Status, page.Props["forge"])
	}
}

// What a handler says of a pull request is said in the forge's words.
func TestTheLabelsOfTheServerHaveTheForgesWords(t *testing.T) {
	e := reeltest.New(t)
	d := e.Deps()
	d.Repository = teamless{}
	var asked atomic.Int32
	d.Words = func(context.Context, string) forge.Words {
		asked.Add(1)
		return gitlab
	}
	e.Serve(d)
	project := "/projects/" + e.Project.ID
	from := project + "/queue"

	for name, try := range map[string]struct{ to, field, says string }{
		"dismiss": {project + "/runs/r/dismiss", "action", "with the finding into the merge request."},
		"waive":   {project + "/runs/r/waive", "action", "with the script into the merge request."},
		"title":   {project + "/tasks", "title", "names the run and the merge request."},
	} {
		var errs map[string]string
		e.Post(from, try.to, `{"id":"a","title":"","goal":"It changes.","priority":2,"reason":" "}`).Prop(t, "errors", &errs)
		if !strings.Contains(errs[try.field], try.says) {
			t.Errorf("%s: %q", name, errs[try.field])
		}
	}

	var team struct {
		Rows []struct{ Key, Means string }
	}
	page := e.Get(project + "/settings")
	page.Prop(t, "team", &team)
	// The live refresh of Settings leaves the team's part alone, and so asks nothing.
	before := asked.Load()
	reload := e.Get(project+"/settings", "X-Inertia: true", "X-Inertia-Version: "+page.Version,
		"X-Inertia-Partial-Component: Settings", "X-Inertia-Partial-Data: projects,own,teamChange")
	if reload.Status != 200 || reload.Props["own"] == nil || asked.Load() != before {
		t.Errorf("a refresh of Settings: %d, asked %d more", reload.Status, asked.Load()-before)
	}
	said := map[string]string{}
	for _, row := range team.Rows {
		said[row.Key] = row.Means
	}
	for key, means := range map[string]string{
		"git.base_branch": "Where a merge request goes.",
		"forge":           "With none Reel opens no merge request. Else Reel goes by the address of origin, whatever is named here; Jig reads the name.",
	} {
		if said[key] != means {
			t.Errorf("%s: %q of %v", key, said[key], said)
		}
	}
}
