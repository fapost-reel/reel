package tools_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

// own is the fixture's first project, whose conversation the bound socket serves.
func (f *fixture) own() nodes.Project { return f.projects()[0] }

func (f *fixture) projects() []nodes.Project {
	f.Helper()
	var list []nodes.Project
	if err := f.store.Read(f.ctx, func(tx nodes.Tx) (err error) {
		list, err = tx.Projects()
		return err
	}); err != nil {
		f.Fatal(err)
	}
	return list
}

// claiming calls a tool over a conversation's socket with whatever the agent says of itself.
func (f *fixture) claiming(h http.Handler, header map[string]string, name, args string) (string, bool) {
	f.Helper()
	req := httptest.NewRequest(http.MethodPost, "/tool/"+name, strings.NewReader(args))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var reply tools.Reply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		f.Fatalf("%s: %d %q", name, w.Code, w.Body.String())
	}
	return reply.Text, reply.Error
}

// What a conversation's socket serves is bound to its project and its conversation: nothing the agent
// says of itself, in a header or an argument, names another.
func TestAConversationIsBoundToItsProject(t *testing.T) {
	f := newFixture(t)
	own := f.own()
	other := f.projects()[1]
	bound := f.tools.Bound(own, "dialog-mine")
	lies := map[string]string{
		tools.HeaderDir: url.PathEscape(f.other), tools.HeaderConversation: "dialog-other", tools.HeaderClient: "claude-code",
		"x-reel-cwd": url.PathEscape(f.other),
	}
	call := func(name, args string) (string, bool) { f.Helper(); return f.claiming(bound, lies, name, args) }

	text, failed := call("projects", `{}`)
	if failed || !strings.Contains(text, `"`+own.ID+`"`) || strings.Contains(text, `"`+other.ID+`"`) {
		t.Errorf("projects gave %v %s", failed, text)
	}
	const refusal = "A conversation reads its own project only"
	for _, c := range []struct{ name, args string }{
		{"queue", `{"project":"` + other.ID + `"}`},
		{"queue", `{"Project":"` + other.ID + `"}`},
		{"queue", `{"project":"` + own.ID + `","project":"` + other.ID + `"}`},
		{"runs", `{"project":"` + other.ID + `"}`},
		{"run", `{"project":"` + other.ID + `","run":"x"}`},
		{"task", `{"project":"` + other.ID + `","task":"a"}`},
		{"specs", `{"project":"` + other.ID + `"}`},
		{"spec", `{"project":"` + other.ID + `","spec":"x"}`},
		{"waiting", `{"project":"` + other.ID + `"}`},
	} {
		if text, failed := call(c.name, c.args); !failed || text != refusal {
			t.Errorf("%s %s: %v %q", c.name, c.args, failed, text)
		}
	}
	// Its own project, named or not, is read.
	for _, args := range []string{`{}`, `{"project":"` + own.ID + `"}`} {
		if text, failed := call("queue", args); failed {
			t.Errorf("queue %s: %s", args, text)
		}
	}
	// An action is done in the bound project, recorded as the bound conversation.
	if text, failed := call("file_tasks", `{"tasks":[{"id":"mine","title":"Mine","goal":"Here."}]}`); failed {
		t.Fatal(text)
	}
	var events []journal.Event
	if err := f.store.Read(f.ctx, func(tx nodes.Tx) (err error) {
		events, err = tx.Events(0, 0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	agents := 0
	for _, e := range events {
		if e.Actor != journal.Agent {
			continue
		}
		agents++
		if e.Project != own.ID || e.Conversation != "dialog-mine" || e.Client != "reel-conversation" {
			t.Errorf("%s: %s %q %q", e.Type, e.Project, e.Conversation, e.Client)
		}
	}
	if agents == 0 {
		t.Error("filing left no event of the agent")
	}
	// A run of another project is not reached by its id.
	f.must(f.other, "file_tasks", `{"tasks":[{"id":"theirs","title":"Theirs","goal":"There."}]}`)
	var started struct{ Run string }
	if err := json.Unmarshal([]byte(f.must(f.other, "start_task", `{"task":"theirs"}`)), &started); err != nil || started.Run == "" {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, args string }{
		{"run", `{"run":"` + started.Run + `"}`},
		{"pause_run", `{"run":"` + started.Run + `","reason":"why"}`},
		{"propose", `{"kind":"cancel_run","run":"` + started.Run + `","reason":"why"}`},
	} {
		if text, failed := call(c.name, c.args); !failed {
			t.Errorf("%s reached another project's run: %s", c.name, text)
		}
	}
}
