package settings_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// chooser gives one manager with versions, one that is not there, and takes one version.
type chooser struct{ chosen string }

func (c *chooser) FoundHomeTools(context.Context, string) ([]lead.HomeManager, error) {
	all := workspace.HomeManagers()
	return []lead.HomeManager{{HomeManager: all[0], Versions: []string{"v20.1.0"}, Chosen: c.chosen}, {HomeManager: all[1]}}, nil
}

func (c *chooser) ChooseHomeTool(_ context.Context, _, manager, version string) error {
	if manager != "nvm" || version != "" && version != "v20.1.0" {
		return fmt.Errorf("%w: it is not there", nodes.ErrRefused)
	}
	c.chosen = version
	return nil
}

// answer is the text a page asks for on its own.
func answer(e *reeltest.Env, url string) string {
	response, err := e.Client().Get(url)
	e.Must(err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	e.Must(err)
	return strings.TrimSpace(string(body))
}

func TestTheToolsOfTheHomeFolderAreShownAndChosen(t *testing.T) {
	e := reeltest.New(t)
	d, home := e.Deps(), &chooser{}
	d.HomeTools = home
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	if body := answer(e, url+at+"/home_tools"); body != `{"managers":[{"name":"nvm","program":"Node","folder":"~/.nvm/versions/node","versions":["v20.1.0"],"chosen":"","problem":""}],"error":""}` {
		t.Errorf("%s", body)
	}
	if page := e.Post(at, at+"/home_tools", `{"manager":"nvm","version":"v20.1.0"}`); refusal(e, page, "action") != "" || home.chosen != "v20.1.0" {
		t.Errorf("%q, chosen %q", refusal(e, page, "action"), home.chosen)
	}
	if page := e.Post(at, at+"/home_tools", `{"manager":"nvm","version":"v1"}`); !strings.Contains(refusal(e, page, "action"), "it is not there") || home.chosen != "v20.1.0" {
		t.Errorf("%q, chosen %q", refusal(e, page, "action"), home.chosen)
	}
	if body := answer(e, url+"/projects/none/settings/home_tools"); strings.Contains(body, "managers") {
		t.Errorf("another project: %s", body)
	}
}

// Where Reel runs nothing, the page is told so and nothing is chosen.
func TestWithoutAMachineNoToolIsChosen(t *testing.T) {
	e := reeltest.New(t)
	url := e.Serve(e.Deps())
	at := "/projects/" + e.Project.ID + "/settings"
	if body := answer(e, url+at+"/home_tools"); !strings.Contains(body, `"managers":[]`) || strings.Contains(body, `"error":""`) {
		t.Errorf("%s", body)
	}
	if page := e.Post(at, at+"/home_tools", `{"manager":"nvm","version":"v20.1.0"}`); refusal(e, page, "action") == "" {
		t.Error("something was chosen")
	}
}
