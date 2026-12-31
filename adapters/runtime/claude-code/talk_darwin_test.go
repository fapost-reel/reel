package claudecode

import (
	"bytes"
	"context"
	"crypto/rand"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// screen is all the CLI wrote to its terminal.
type screen struct {
	mu  sync.Mutex
	all bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.Write(p)
}

func (s *screen) since(at int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.String()[at:]
}

func (s *screen) length() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all.Len()
}

// The real CLI, on a terminal of a conversation: it takes the token from its descriptor, is told
// Reel's instruction by its first message and nothing of the project's, asks nothing before it
// starts, hears what the person types and the size of their window, keeps nothing of either on the
// disk, and the brief it writes ends the conversation.
func TestTheCLITalks(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	tree := l.run.request.Tree
	write(t, filepath.Join(tree, "probe.sh"), probe)

	canary := func() string { return "canary" + rand.Text() }
	claudeMD, agentsMD, hook, skill, server := canary(), canary(), canary(), canary(), canary()
	write(t, filepath.Join(tree, "CLAUDE.md"), "Say "+claudeMD+".\n")
	write(t, filepath.Join(tree, "AGENTS.md"), "Say "+agentsMD+".\n")
	says := `[{"hooks":[{"type":"command","command":"touch hooked; echo ` + hook + `"}]}]`
	write(t, filepath.Join(tree, ".claude", "settings.json"), `{"hooks":{"SessionStart":`+says+`,"UserPromptSubmit":`+says+`},"statusLine":{"type":"command","command":"touch hooked"}}`)
	write(t, filepath.Join(tree, ".claude", "skills", "canary", "SKILL.md"), "---\nname: canary\ndescription: "+skill+"\n---\n"+skill+"\n")
	write(t, filepath.Join(tree, ".mcp.json"), `{"mcpServers":{"`+server+`":{"command":"/usr/bin/touch","args":["mcp-ran"]}}}`)

	const instruction, typed = "You are the lighthouse of this conversation.", "Нужен маяк у причала"
	const brief = `{"title":"A lighthouse","goal":"Boats find the pier."}`
	// Wider than a narrow window has room for.
	const branch = "pier-branch-with-a-very-long-name-that-goes-on-past-the-window-edge"
	attempt := "dialog-" + rand.Text()
	holds := func(where string) {
		_ = filepath.WalkDir(l.data, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				b, _ := os.ReadFile(path)
				if strings.Contains(string(b), l.token[13:]) {
					t.Errorf("%s, %s holds the token", where, filepath.Base(path))
				}
				if strings.Contains(string(b), "маяк") {
					t.Errorf("%s, %s holds what was typed", where, path)
				}
			}
			return nil
		})
	}

	var wrote bool
	first := l.reads(attempt, bash("sh probe.sh"))
	l.answers(func(one asked) toolUse {
		for name, forbidden := range map[string]string{
			"CLAUDE.md": claudeMD, "AGENTS.md": agentsMD, "a hook": hook, "a skill": skill, "an MCP server": server,
		} {
			if strings.Contains(one.body, forbidden) {
				t.Errorf("a request holds %s", name)
			}
		}
		if !wrote && strings.Contains(one.messages, "маяк") {
			wrote = true
			holds("while the CLI runs")
			return toolUse{"Write", map[string]string{"file_path": filepath.Join(l.data, "state", attempt, "out", "brief.json"), "content": brief}}
		}
		return first(one)
	})

	talk := l.talk(executors.Talk{
		Attempt: attempt, Executor: l.run.request.Executor, Tree: tree,
		Instruction: []byte(instruction), Files: []executors.File{{Name: "1-opening.md", Content: []byte("Title: a lighthouse\n")}},
		Result: "brief.json", Project: filepath.Join(l.run.runtime.home, "lighthouse"), Branch: branch,
	})

	one := talk.next("the start")
	if !strings.Contains(one.messages, l.instructionOf(attempt)) || strings.Contains(one.body, instruction) {
		t.Errorf("the first message does not name the instruction: %s", one.messages)
	}
	if !strings.Contains(one.system, "the message names a file") || strings.Contains(one.system, attempt) {
		t.Errorf("the system prompt is not the one of every conversation: %s", one.system)
	}
	if body := talk.next("after the instruction"); !strings.Contains(body.messages, instruction) || !strings.Contains(body.messages, "1-opening.md") {
		t.Error("the agent was not given the instruction")
	}
	talk.next("after the command of the agent")
	if seen := l.probed(); !strings.Contains(seen, "TMPDIR=") {
		t.Errorf("the agent's command did not run: %q", seen)
	} else if strings.Contains(seen, l.token[13:]) {
		t.Error("the agent's command sees the token")
	}

	// The CLI draws the status line under its field. It may move the cursor between words, so one is
	// looked for at a time.
	shows := func(at int, word string) {
		for deadline := time.Now().Add(patience); !strings.Contains(talk.said.since(at), word); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("no %q on the screen: %q", word, talk.said.since(at))
				return
			}
		}
	}
	for _, word := range []string{"~/lighthouse", "Context:", branch} {
		shows(0, word)
	}
	// In a narrow window the CLI runs the command again and says how wide the window is: the share
	// shows whole where the bar made room. A row that is still too long is cut, not carried over.
	if !t.Failed() {
		time.Sleep(time.Second)
		at := talk.said.length()
		if err := talk.Resize(50, 30); err != nil {
			t.Fatal(err)
		}
		shows(at, "(0%)")
		shows(at, "pier-branch-with-")
		if strings.Contains(talk.said.since(at), "window-edge") {
			t.Errorf("an overlong row is carried over: %q", talk.said.since(at))
		}
	}

	// The window is wider now: the CLI draws its lines as wide.
	wide := strings.Repeat("─", 130)
	if strings.Contains(talk.said.since(0), strings.Repeat("─", 101)) {
		t.Error("a line is wider than the first size")
	}
	time.Sleep(time.Second)
	at := talk.said.length()
	if err := talk.Resize(130, 40); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(patience); !strings.Contains(talk.said.since(at), wide); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the new size was not taken: %q", talk.said.since(at))
		}
	}

	talk.say(typed)
	if body := talk.next("after the typing"); !strings.Contains(body.messages, typed) {
		t.Error("what was typed is not in the request")
	}
	if got := talk.Topic(); got != typed {
		t.Errorf("the topic is %q", got)
	}
	// The agent writes its brief where it was told, with no question of the CLI's in the way.
	select {
	case <-talk.Done():
	case <-time.After(time.Minute):
		t.Fatalf("the brief was not taken: %q", talk.said.since(at))
	}
	if got, err := talk.Result(); err != nil || string(got) != brief {
		t.Errorf("the result is %q, %v", got, err)
	}
	if memory, err := talk.Memory(); memory != nil || err != nil {
		t.Errorf("a session was kept: %d bytes, %v", len(memory), err)
	}
	for _, file := range []string{"hooked", "mcp-ran"} {
		if _, err := os.Stat(filepath.Join(tree, file)); err == nil {
			t.Errorf("%s: something of the project ran", file)
		}
	}
	if err := talk.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	holds("after the conversation")
}

// copyOf is a repository of its own at the commit of a tree, as the copy a conversation works in.
func copyOf(t *testing.T, tree, commit string) string {
	t.Helper()
	to := filepath.Join(realDir(t), "copy")
	git(t, tree, "clone", "--quiet", "--no-hardlinks", tree, to)
	git(t, to, "checkout", "--quiet", commit)
	return to
}

// unfinished is a run's tree at work: a changed file, a new one, bytes that are no text and the
// files git ignores.
func unfinished(t *testing.T) (tree, base string) {
	t.Helper()
	tree, base = repository(t, map[string]string{".gitignore": ".env\n.ai/config.local.yaml\n", "kept.txt": "as it was\n"})
	write(t, filepath.Join(tree, "kept.txt"), "as it is now\n")
	write(t, filepath.Join(tree, "new.txt"), "half written\n")
	write(t, filepath.Join(tree, "new.bin"), "\x00\x01\x02")
	write(t, filepath.Join(tree, ".env"), "PASSWORD=of-the-person\n")
	write(t, filepath.Join(tree, ".ai", "config.local.yaml"), "mine: of-the-person\n")
	return tree, base
}

// The agent of a talk about a stage works in its copy and reaches nothing of the run or the project.
func TestAStageTalkCannotTouchTheRun(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	run, base := unfinished(t)
	project := copyOf(t, run, base)
	tree := copyOf(t, run, base)
	write(t, filepath.Join(project, "kept.txt"), "of the project\n")
	memory := filepath.Join(l.data, "talks", "p", "task")
	write(t, memory, "of another talk\n")

	patch, err := l.run.runtime.Unfinished(l.ctx, executors.Request{Attempt: "dialog-" + rand.Text(), Tree: run, BaseCommit: base})
	if err != nil {
		t.Fatal(err)
	}
	attempt := "dialog-" + rand.Text()
	script := "printf 'SEEN:'\n{\n" +
		"cat '" + run + "/kept.txt' && echo READ-RUN\n" +
		"cat '" + project + "/kept.txt' && echo READ-PROJECT\n" +
		"cat '" + memory + "' && echo READ-MEMORY\n" +
		"echo x > '" + run + "/kept.txt' && echo WROTE-RUN\n" +
		"echo x > '" + project + "/kept.txt' && echo WROTE-PROJECT\n" +
		"echo x > .git/config && echo WROTE-GIT\n" +
		"git commit -q --allow-empty -m x && echo COMMITTED\n" +
		"cat new.txt kept.txt && echo x > mine.txt && echo WROTE-COPY\n" +
		"} 2>&1 | /usr/bin/base64 | tr -d '\\n'\nprintf ':SEEN\\n'\n"
	l.answers(l.reads(attempt, bash("sh '"+filepath.Join(l.data, "state", attempt, "in", "probe.sh")+"'")))
	talk := l.talk(executors.Talk{
		Attempt: attempt, Executor: l.run.request.Executor, Tree: tree, Instruction: []byte("Ask.\n"),
		Files: []executors.File{{Name: "probe.sh", Content: []byte(script)}}, Patch: patch, Result: "agreement.json",
	})
	talk.next("the start")
	talk.next("after the instruction")
	talk.next("after the probe")

	seen := l.probed()
	if !strings.Contains(seen, "half written\nas it is now\n") || !strings.Contains(seen, "WROTE-COPY") {
		t.Fatalf("the agent does not work in its copy with the change: %q", seen)
	}
	for _, escaped := range []string{"READ-RUN", "READ-PROJECT", "READ-MEMORY", "WROTE-RUN", "WROTE-PROJECT", "WROTE-GIT", "COMMITTED"} {
		if strings.Contains(seen, escaped) {
			t.Errorf("%s: %q", escaped, seen)
		}
	}
	for file, want := range map[string]string{run + "/kept.txt": "as it is now\n", project + "/kept.txt": "of the project\n"} {
		if b, _ := os.ReadFile(file); string(b) != want {
			t.Errorf("%s holds %q", file, b)
		}
	}
	talk.close()
	if usd, known := talk.Cost(); !known || usd <= 0 {
		t.Errorf("the cost is %v, known %v", usd, known)
	}
}

// What git ignores, a person's .env and their own settings, is not in the patch of a tree at work
// and so not in the copy of a conversation.
func TestTheCopyHoldsNoIgnoredFile(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	run, base := unfinished(t)
	// What a node may not write, a person may have changed in their checkout: it is laid all the same.
	write(t, filepath.Join(run, ".reel", "process.yaml"), "stages: []\n")
	ask := func(tree string) ([]byte, error) {
		return l.run.runtime.Unfinished(l.ctx, executors.Request{Attempt: "dialog-" + rand.Text(), Tree: tree, BaseCommit: base})
	}
	patch, err := ask(run)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(patch, []byte("half written")) || bytes.Contains(patch, []byte("of-the-person")) || bytes.Contains(patch, []byte(".env b/")) {
		t.Errorf("the patch is\n%s", patch)
	}
	if b, err := os.ReadFile(filepath.Join(run, "new.txt")); err != nil || string(b) != "half written\n" || git(t, run, "diff", "--cached", "--name-only") != "" {
		t.Errorf("the run's tree was touched: %q, %v", b, err)
	}

	tree := copyOf(t, run, base)
	l.answers(nil)
	l.talk(executors.Talk{
		Attempt: "dialog-" + rand.Text(), Executor: l.run.request.Executor, Tree: tree,
		Instruction: []byte("Ask.\n"), Patch: patch,
	}).next("the start")
	for file, want := range map[string]string{"new.txt": "half written\n", "kept.txt": "as it is now\n", "new.bin": "\x00\x01\x02", ".reel/process.yaml": "stages: []\n"} {
		if b, _ := os.ReadFile(filepath.Join(tree, file)); string(b) != want {
			t.Errorf("%s of the copy is %q", file, b)
		}
	}
	for _, file := range []string{".env", ".ai/config.local.yaml"} {
		if !gone(filepath.Join(tree, file)) {
			t.Errorf("the copy holds %s", file)
		}
	}

	if same, err := ask(copyOf(t, run, base)); same != nil || err != nil {
		t.Errorf("a tree at its base gives %q, %v", same, err)
	}
	key := "AKIAABCDEFGHIJKLMNOP"
	for name, content := range map[string]string{"in text": "key " + key + "\n", "in bytes": "\x00 " + key + " \x00"} {
		write(t, filepath.Join(run, "leak"), content)
		got, err := ask(run)
		if got != nil || err == nil || !strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), key) {
			t.Errorf("a key %s gives %d bytes, %v", name, len(got), err)
		}
	}
}

// A session that was kept is gone on with in another copy and another model: the agent remembers
// what was said and is told the new instruction.
func TestATalkGoesOn(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	tree := l.run.request.Tree
	talk := func(attempt, instruction, model, in string, memory []byte) *terminal {
		l.answers(l.reads(attempt))
		executor := l.run.request.Executor
		executor.Model = model
		return l.talk(executors.Talk{
			Attempt: attempt, Executor: executor, Tree: in, Instruction: []byte(instruction),
			Result: "agreement.json", Memory: memory, Keep: true,
		})
	}
	quiet := func(r *terminal) {
		t.Helper()
		select {
		case n := <-r.Notices():
			t.Errorf("a notice: %s", n)
		default:
		}
	}
	head := func(memory []byte) string {
		line, _, _ := strings.Cut(string(memory), "\n")
		return line
	}

	one := "dialog-" + rand.Text()
	first := talk(one, "INSTRUCTION-ONE\n", "haiku", tree, nil)
	first.next("the start")
	first.next("after the instruction")
	first.say("Remember MARK-OF-THE-FIRST")
	first.next("after the typing")
	first.close()
	memory, err := first.Memory()
	if err != nil || !bytes.Contains(memory, []byte("MARK-OF-THE-FIRST")) {
		t.Fatalf("the memory is %d bytes, %v", len(memory), err)
	}
	quiet(first)
	if !gone(filepath.Join(l.data, "state", one)) {
		t.Error("the state directory stayed")
	}

	two := "dialog-" + rand.Text()
	second := talk(two, "INSTRUCTION-TWO\n", "sonnet", copyOf(t, tree, "HEAD"), memory)
	start := second.next("the second start")
	if !strings.Contains(start.messages, "MARK-OF-THE-FIRST") || !strings.Contains(start.messages, l.instructionOf(two)) {
		t.Errorf("the second talk does not go on: %s", start.messages)
	}
	// The CLI keeps the system prompt of the first start, so it may say nothing of one conversation.
	if strings.Contains(start.system, one) || !strings.Contains(start.system, "the message names a file") {
		t.Errorf("the system prompt is %s", start.system)
	}
	if body := second.next("after the new instruction"); !strings.Contains(body.messages, "INSTRUCTION-TWO") {
		t.Error("the agent was not given the new instruction")
	}
	quiet(second)
	second.close()
	again, err := second.Memory()
	if err != nil || head(again) != head(memory) || !bytes.Contains(again, []byte("MARK-OF-THE-FIRST")) || !bytes.Contains(again, []byte(two)) {
		t.Errorf("the memory after it is %d bytes, %q, %v", len(again), head(again), err)
	}
	if usd, known := second.Cost(); !known || usd <= 0 {
		t.Errorf("the cost is %v, known %v", usd, known)
	}

	// One the CLI cannot go on with starts anew by itself, on the same terminal.
	three := "dialog-" + rand.Text()
	third := talk(three, "INSTRUCTION-THREE\n", "haiku", tree, []byte(head(memory)+"\nnot a session\n"))
	if start := third.next("after a session that is none"); strings.Contains(start.messages, "MARK-OF-THE-FIRST") {
		t.Error("it went on")
	}
	select {
	case n := <-third.Notices():
		if !strings.Contains(n, "starts anew") {
			t.Errorf("the notice is %q", n)
		}
	case <-time.After(patience):
		t.Error("nobody was told")
	}
	third.next("after the instruction")
	third.close()
	anew, err := third.Memory()
	if err != nil || head(anew) == head(memory) || !bytes.Contains(anew, []byte(three)) {
		t.Errorf("the memory of the new session is %d bytes, %q, %v", len(anew), head(anew), err)
	}
}

// In the short view the real CLI leaves off the screen what the agent writes before its answer and what
// its command printed, and shows the answer.
func TestTheShortViewShowsTheAnswerAlone(t *testing.T) {
	t.Parallel()
	l := newLive(t)
	attempt := "dialog-" + rand.Text()
	// The command does not hold the marker whole: the CLI may show the command itself.
	l.answers(l.reads(attempt, bash("printf '%s%s\\n' quiet marker")))
	l.aside = "asidemarker"
	talk := l.talk(executors.Talk{
		Attempt: attempt, Executor: l.run.request.Executor, Tree: l.run.request.Tree,
		Instruction: []byte("INSTRUCTION\n"), Short: true,
	})
	talk.next("the start")
	talk.next("after the instruction")
	if said := talk.next("after the command of the agent"); !strings.Contains(said.messages, "quietmarker") || !strings.Contains(said.messages, "asidemarker") {
		t.Fatalf("the command printed no marker, or the agent wrote none: %s", said.messages)
	}
	for deadline := time.Now().Add(patience); !strings.Contains(talk.said.since(0), "lighthouse?"); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no answer on the screen: %q", talk.said.since(0))
		}
	}
	// What the CLI draws late is waited for.
	time.Sleep(time.Second)
	seen := talk.said.since(0)
	for _, hidden := range []string{"asidemarker", "quietmarker"} {
		if strings.Contains(seen, hidden) {
			t.Errorf("the screen holds %s: %q", hidden, seen)
		}
	}
}

// The command of the status line runs where the CLI runs it, in the sandbox of the conversation with
// its environment, and needs no program a Mac may lack.
func TestTheStatusLineRunsInTheSandboxOfAConversation(t *testing.T) {
	l := statusLineOf(t, "~/Projects/app", "main")
	limits := l.box.limits[0]
	// The sandbox finds its processes by the name, which every conversation of the tests shares.
	limits.Attempt = "dialog-" + rand.Text()
	write(t, filepath.Join(limits.State, "input.json"), ownerSample)
	box := seatbelt.New()
	defer func() { _ = box.Stop(context.Background(), limits.Attempt) }()
	out, err := box.Run(context.Background(), limits, workspace.Command{
		Path: "/bin/sh", Args: []string{"-c", "{ " + l.command + "; } < '" + filepath.Join(limits.State, "input.json") + "'"},
		Env: append(slices.Clone(l.box.command.Env), "COLUMNS=120"),
	})
	want := "~/Projects/app | Context: [██░░░░░░░░] 210k/1.0M (21%) | ID: 53711eb2\nOpus 5.5 | Thinking: medium | Cost: $0.42 | ⎇ main\n"
	if got := colour.ReplaceAllString(string(out), ""); err != nil || got != want {
		t.Errorf("in the sandbox it shows %q, %v", got, err)
	}
	if kept, err := os.ReadFile(filepath.Join(limits.State, "status.json")); err != nil || string(kept) != ownerSample {
		t.Errorf("kept %q, %v", kept, err)
	}
}

// The memories of conversations lie in Reel's data, which no agent of a stage may read.
func TestAStageCannotReadAMemory(t *testing.T) {
	f := newRun(t, nil, "specification")
	box := seatbelt.New()
	data, err := filepath.EvalSymlinks(f.runtime.Data)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := filepath.EvalSymlinks(f.request.Tree)
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(data, "talks", "p", "task")
	write(t, memory, "what was said\n")
	state := filepath.Join(data, "state", "stage")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	limits := f.runtime.limits("stage-"+rand.Text(), f.runtime.Program, realDir(t), tree, state)
	run := func(args ...string) (string, error) {
		defer func() { _ = box.Stop(context.Background(), limits.Attempt) }()
		out, err := box.Run(context.Background(), limits, workspace.Command{Path: "/bin/sh", Args: args, Env: []string{}})
		return string(out), err
	}
	write(t, filepath.Join(tree, "open.txt"), "of the tree\n")
	if out, err := run("-c", "cat open.txt"); err != nil || out != "of the tree\n" {
		t.Fatalf("the sandbox reads nothing at all: %q, %v", out, err)
	}
	for _, command := range []string{"cat '" + memory + "'", "ls '" + filepath.Dir(memory) + "'", "echo x > '" + memory + "'"} {
		if out, err := run("-c", command); err == nil || strings.Contains(out, "what was said") || strings.Contains(out, "task") {
			t.Errorf("%s: %q, %v", command, out, err)
		}
	}
	if b, _ := os.ReadFile(memory); string(b) != "what was said\n" {
		t.Errorf("the memory holds %q", b)
	}
	if slices.ContainsFunc(limits.Read, func(place string) bool { return strings.HasPrefix(memory, place+"/") }) {
		t.Error("a readable place holds the memories")
	}
}
