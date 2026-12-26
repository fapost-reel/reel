package runs_test

import (
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// What an agent did is shown as the agent's, with the program of its conversation, never as "you".
func TestAnAgentIsNotCalledYou(t *testing.T) {
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	r := e.Start("a")
	e.Claim(r.ID)
	for client, name := range map[string]string{"claude-code": "Claude Code", "codex-mcp-client": "Codex"} {
		agent := nodes.As(e.Ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: client})
		e.Must(e.Engine.Pause(agent, r.ID, "the API is down"))
		var run struct {
			Pause   *struct{ By, Client string }
			History []struct{ By, Client, Kind string }
		}
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "run", &run)
		if run.Pause == nil || run.Pause.By != "agent" || run.Pause.Client != name {
			t.Fatalf("%s: %+v", client, run.Pause)
		}
		if last := run.History[len(run.History)-1]; last.By != "agent" || last.Client != name {
			t.Errorf("%s: %+v", client, last)
		}
		e.Must(e.Engine.Resume(agent, r.ID, ""))
	}
}
