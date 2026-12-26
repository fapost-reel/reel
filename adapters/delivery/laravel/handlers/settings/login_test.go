package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
)

// atLogin is starting at login as a test has it.
type atLogin struct {
	state settings.AtLogin
	asked []bool
	// gone says that the press came with a context that ends with the request.
	gone bool
	fail error
}

func (a *atLogin) Login(context.Context) settings.AtLogin { return a.state }

func (a *atLogin) SetLogin(ctx context.Context, on bool) error {
	a.asked = append(a.asked, on)
	a.gone = ctx.Done() != nil
	return a.fail
}

func TestStartingAtLoginIsShownAndPressed(t *testing.T) {
	e := reeltest.New(t)
	login := &atLogin{state: settings.AtLogin{On: true, Mine: true, Builds: true, Loaded: "yes"}}
	d := e.Deps()
	d.Login = login
	e.Serve(d)
	machine := "/projects/" + e.Project.ID + "/machine"

	var shown settings.AtLogin
	e.Get(machine).Prop(t, "login", &shown)
	if !shown.On || !shown.Mine || shown.Loaded != "yes" {
		t.Fatalf("%+v", shown)
	}

	if said := e.Post(machine, "/reel/login", `{"on":false}`).HTML; !strings.Contains(said, `"message":""`) {
		t.Fatal(said)
	}
	if len(login.asked) != 1 || login.asked[0] {
		t.Fatal("asked", login.asked)
	}
	// What was begun is carried to its end though the page has gone.
	if login.gone {
		t.Fatal("the press ends with the request")
	}
	login.fail = errors.New("launchctl bootstrap: exit status 5")
	if said := e.Post(machine, "/reel/login", `{"on":true}`).HTML; !strings.Contains(said, "Launchctl bootstrap: exit status 5.") {
		t.Fatal(said)
	}
	// A request that says neither changes nothing.
	if page := e.Post(machine, "/reel/login", `{}`); page.Status < 400 || len(login.asked) != 2 {
		t.Fatal(page.Status, login.asked)
	}
}

func TestStartingAtLoginIsNotThereWithoutItAndInNext(t *testing.T) {
	for name, next := range map[string]bool{"with none": false, "in next": true} {
		t.Run(name, func(t *testing.T) {
			e := reeltest.New(t)
			login := &atLogin{}
			d := e.Deps()
			if next {
				d.Login, d.Next = login, true
				d.Stable = func(context.Context) settings.Stable { return settings.Stable{} }
			}
			e.Serve(d)
			machine := "/projects/" + e.Project.ID + "/machine"
			if _, ok := e.Get(machine).Props["login"]; ok {
				t.Fatal("the row is there")
			}
			if said := e.Post(machine, "/reel/login", `{"on":true}`).HTML; !strings.Contains(said, "not started at login") || len(login.asked) != 0 {
				t.Fatal(said, login.asked)
			}
		})
	}
}
