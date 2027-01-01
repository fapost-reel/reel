package runs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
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

// What a cut left unfinished is read at the attempt that wrote it, cut as any artifact is, and a file
// of it that is gone says so in its place.
func TestAnAttemptShowsTheChangeThatWasKept(t *testing.T) {
	e := reeltest.New(t)
	serveWith(e, &machine{e: e})
	e.Must(e.Engine.CreateTask(e.Ctx, e.Project.ID, nodes.NewTask{ID: "a", Title: "A small change", Goal: "It changes.", Class: process.T1}))
	e.Must(e.Engine.SetAutopilot(e.Ctx, e.Project.ID, nodes.Free))
	r, err := e.Engine.StartAutopilot(e.Ctx, e.Project.ID, "a", "abc", t.TempDir())
	e.Must(err)
	a := e.Claim(r.ID)
	type shown struct {
		Attempts []struct {
			Unfinished *struct {
				Digest, Text, Error string
				Truncated           bool
			}
		}
	}
	read := func() (node shown) {
		e.Get("/projects/"+e.Project.ID+"/runs/"+r.ID).Prop(e, "node", &node)
		return node
	}
	if got := read(); got.Attempts[0].Unfinished != nil {
		t.Fatalf("%+v before anything was kept", got.Attempts[0].Unfinished)
	}
	patch := "+<b>half a line</b>\n" + strings.Repeat("+more\n", 40_000)
	digest, err := e.Content.Put(e.Ctx, []byte(patch))
	e.Must(err)
	e.Must(e.Engine.KeepChange(e.Ctx, a.ID, digest, "tree-of-it"))
	got := read().Attempts[0].Unfinished
	if got == nil || got.Digest != digest || !got.Truncated || !strings.HasPrefix(got.Text, "+<b>half a line</b>") {
		t.Fatalf("%+v", got)
	}
	files, err := filepath.Glob(filepath.Join(e.Dir, "*", "*", strings.TrimPrefix(digest, "sha256:")+"*"))
	e.Must(err)
	more, err := filepath.Glob(filepath.Join(e.Dir, "*", strings.TrimPrefix(digest, "sha256:")+"*"))
	e.Must(err)
	for _, file := range append(files, more...) {
		e.Must(os.Remove(file))
	}
	if got := read().Attempts[0].Unfinished; got.Text != "" || !strings.Contains(got.Error, "removed") {
		t.Errorf("%+v", got)
	}
}
