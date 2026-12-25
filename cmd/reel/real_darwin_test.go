package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The whole route of a small task on everything real but the forge: the daemon, the sandbox, the
// person's own Claude Code on their subscription and git. The push goes to a local bare repository
// and the pull request is kept in memory.
func TestARealAgentTakesATaskToAPullRequest(t *testing.T) {
	repo, forge, s, v := realReel(t)
	at := addTask(t, v, repo, "greet-nobody", "Greet nobody by name",
		"Greet(\"\") returns \"Hello, friend\" instead of \"Hello, \". Any other name is greeted as before. A test proves both.")
	before := repo.gitFiles(t)
	runAt := v.post(at, at+"/runs", map[string]string{"task": "greet-nobody"}).url

	var last string
	for deadline := time.Now().Add(9 * time.Minute); ; time.Sleep(time.Second) {
		page := v.get(runAt)
		run := page.run(t)
		if now := run.Status + " " + run.Need; now != last {
			last = now
			t.Logf("%s %s", time.Now().Format(time.TimeOnly), now)
		}
		if run.Status == "completed" {
			break
		}
		if run.Status != "running" && run.Status != "ready" || time.Now().After(deadline) {
			t.Fatalf("the run is %s %s: %s\n%s", run.Status, run.Need, page.Props["journal"], s.errs.String())
		}
	}
	var node struct {
		Output struct {
			Pull struct{ Branch, Commit string }
		}
	}
	if err := json.Unmarshal(v.get(runAt).Props["node"], &node); err != nil {
		t.Fatal(err)
	}
	commit := node.Output.Pull.Commit
	t.Logf("the pull request:\n%+v\n%s", forge.pulls(), gitOut(t, repo.bare, nil, "show", "--stat", "--patch", commit))

	// The sent commit does what the task asks and holds a test of it.
	work := filepath.Join(t.TempDir(), "sent")
	gitOut(t, filepath.Dir(work), nil, "clone", "-q", "--branch", node.Output.Pull.Branch, repo.bare, work)
	put(t, filepath.Join(work, "asked_test.go"), "package greet\n\nimport \"testing\"\n\nfunc TestAsked(t *testing.T) {\n\tif Greet(\"\") != \"Hello, friend\" || Greet(\"Ada\") != \"Hello, Ada\" {\n\t\tt.Error(Greet(\"\"), Greet(\"Ada\"))\n\t}\n}\n")
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	for deadline := time.Now().Add(30 * time.Second); gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all") != ""; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the checkout stays changed: %s", gitOut(t, repo.path, nil, "status", "--porcelain"))
		}
	}
	for name, content := range repo.gitFiles(t) {
		if before[name] != content {
			t.Errorf(".git/%s changed", name)
		}
	}
}

// realReel is a daemon with everything real but the forge, and a small project of its own.
func realReel(t *testing.T) (repository, *fakeForge, *server, *visitor) {
	t.Helper()
	if os.Getenv("REEL_REAL") != "1" {
		t.Skip("spends the person's subscription; set REEL_REAL=1")
	}
	// The home is the person's: the agent's program and the saved token are found by it. The data
	// directory is the test's own.
	t.Setenv("HOME", personHome)
	data := shortDir(t)
	repo := newRepository(t)
	put(t, filepath.Join(repo.path, "go.mod"), "module example.invalid/greet\n\ngo 1.27\n")
	put(t, filepath.Join(repo.path, "greet.go"), "// Package greet greets people.\npackage greet\n\n// Greet greets a person by name.\nfunc Greet(name string) string { return \"Hello, \" + name }\n")
	put(t, filepath.Join(repo.path, "greet_test.go"), "package greet\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {\n\tif got := Greet(\"Ada\"); got != \"Hello, Ada\" {\n\t\tt.Error(got)\n\t}\n}\n")
	put(t, filepath.Join(repo.path, ".reel", "process.yaml"), "schema: 1\nexecutor: {runtime: claude-code, provider: subscription, model: haiku}\n")
	author := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, author, "commit", "-qm", "greet")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	repo.base = strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD"))

	forge := &fakeForge{address: repo.bare}
	machines(t, filepath.Join(data, "data"), func(data string) *machine {
		m, why := ownMachine(data)
		if m == nil {
			t.Error(why)
			return nil
		}
		m.forge = forge
		return m
	})
	s := start(t, filepath.Join(data, "data"), "--no-open")
	v := visit(t, filepath.Join(data, "data"))
	return repo, forge, s, v
}

// Two conversations about one run with the person's own Claude Code: the second remembers the first,
// and what is agreed in it is what the sent change does.
func TestARealAgentTalksAboutAStage(t *testing.T) {
	repo, forge, s, v := realReel(t)
	at := addTask(t, v, repo, "greet-nobody", "Greet nobody by name",
		"Greet(\"\") returns \"Hello, friend\" instead of \"Hello, \". Any other name is greeted as before. A test proves both.")
	runAt := v.post(at, at+"/runs", map[string]string{"task": "greet-nobody"}).url
	d := &dialogs{t: t, v: v, at: at}

	type stages struct {
		Status, Need string
		Stages       []struct {
			Name  string
			Nodes []struct{ ID, Status string }
		}
	}
	look := func() (r stages) {
		t.Helper()
		if err := json.Unmarshal(v.get(runAt).Props["run"], &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	// step waits for a node of the stage in one of the states.
	step := func(stage string, in ...string) string {
		t.Helper()
		for deadline := time.Now().Add(9 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
			for _, x := range look().Stages {
				if x.Name == stage && len(x.Nodes) > 0 && strings.Contains(strings.Join(in, " "), x.Nodes[len(x.Nodes)-1].Status) {
					return x.Nodes[len(x.Nodes)-1].ID
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s is never %v: %+v\n%s", stage, in, look(), s.errs.String())
			}
		}
	}
	type terminal struct {
		conn *websocket.Conn
		name string
		// shown is what the terminal wrote, told what Reel said beside it.
		shown, told string
	}
	open := func(node string) *terminal {
		t.Helper()
		res, err := v.client.Do(v.request(runAt, runAt+"/talk", `{"node":"`+node+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		var ticket struct{ ID, Talk, Error string }
		err = json.NewDecoder(res.Body).Decode(&ticket)
		_ = res.Body.Close()
		if err != nil || ticket.ID == "" {
			t.Fatalf("no ticket: %v %s", err, ticket.Error)
		}
		return &terminal{conn: d.dial(ticket.ID), name: ticket.Talk}
	}
	// read reads until want is shown, or to the end of the terminal for "".
	read := func(c *terminal, want string) {
		t.Helper()
		from := len(c.shown)
		for want == "" || !strings.Contains(strings.ToUpper(c.shown[from:]), strings.ToUpper(want)) {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			kind, data, err := c.conn.Read(ctx)
			cancel()
			if err != nil {
				if want == "" {
					return
				}
				t.Fatalf("%q is never shown: %v\n%s\n%q", want, err, c.told, c.shown[from:])
			}
			if kind == websocket.MessageBinary {
				c.shown += string(data)
			} else {
				c.told += string(data) + "\n"
			}
		}
	}
	say := func(c *terminal, text string) {
		t.Helper()
		for _, piece := range []string{text, "\r"} {
			if err := c.conn.Write(context.Background(), websocket.MessageBinary, []byte(piece)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	type talking struct {
		How, Note string
		Draft     *struct{ Digest, Text string }
	}
	stands := func() (talk talking) {
		t.Helper()
		if err := json.Unmarshal(v.get(runAt).Props["talk"], &talk); err != nil {
			t.Fatal(err)
		}
		return talk
	}

	first := open(step("analyze", "completed"))
	// What is typed before the agent is at work is lost with the start of its terminal.
	read(first, "interrupt")
	say(first, "Please remember the bird pelican for later. Which function does the task change? Answer with its name, a hyphen and FOUND, in capitals, without spaces.")
	read(first, "GREET-FOUND")
	v.post(runAt, runAt+"/talk/end", map[string]string{"talk": first.name})
	read(first, "")
	if talk := stands(); talk.How != "ended" || talk.Note != "" {
		t.Errorf("after the first: %+v", talk)
	}

	second := open(step("implement", "running", "completed"))
	read(second, "interrupt")
	say(second, "Which bird did I ask you to remember? Answer with its name, a hyphen and KNOWN, in capitals, without spaces.")
	read(second, "PELICAN-KNOWN")
	say(second, "Greet of an empty name must return \"Hello, stranger\", not \"Hello, friend\": the word friend is dropped, its test says stranger too. I agree to exactly this wording, so write the agreement now.")
	read(second, "")
	t.Logf("Reel said: %s", second.told)
	talk := stands()
	if talk.How != "agreement" || talk.Draft == nil || !strings.Contains(talk.Draft.Text, "stranger") {
		t.Fatalf("after the second: %+v %+v\n%q", talk, talk.Draft, second.shown[max(0, len(second.shown)-3000):])
	}
	t.Logf("the agreement:\n%s", talk.Draft.Text)
	v.post(runAt, runAt+"/talk/confirm", map[string]string{"draft": talk.Draft.Digest, "text": talk.Draft.Text})

	step("consolidate", "completed")
	v.seeAndSend(runAt)
	step("ship", "completed")
	var cost struct {
		Discuss struct {
			Cost  *float64
			Talks int
		}
	}
	if err := json.Unmarshal(v.get(runAt + "?node=" + step("analyze", "completed")).Props["node"], &cost); err != nil {
		t.Fatal(err)
	}
	t.Logf("the first conversation cost %v", cost.Discuss)
	if cost.Discuss.Cost == nil {
		t.Error("the cost of the first conversation is not known")
	}
	if sent := gitOut(t, repo.bare, nil, "show", forge.pulls()[0].Head+":greet.go"); !strings.Contains(sent, "stranger") {
		t.Errorf("the sent change is not as agreed:\n%s", sent)
	}
}
