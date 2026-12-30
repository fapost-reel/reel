package main

// The line "next" beside stable: two daemons on folders of their own, asking each other over their
// sockets.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/board/httpapi"
	"github.com/fapost-reel/reel/adapters/board/youtrack"
	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/secrets"
)

// pair are the data folders of a stable and of a next.
type pair struct {
	t            *testing.T
	stable, next string
}

func newPair(t *testing.T) pair {
	t.Helper()
	return pair{t: t, stable: sandbox(t), next: filepath.Join(shortDir(t), "data")}
}

func (p pair) startStable() *server {
	p.t.Helper()
	return start(p.t, p.stable, "--beside", p.next, "--no-open")
}

func (p pair) startNext() *server {
	p.t.Helper()
	return start(p.t, p.next, "--next", "--beside", p.stable, "--no-open")
}

// add presses "add project" for a folder and returns why it was refused, "" when it was not.
func add(v *visitor, path string) string {
	v.t.Helper()
	_, refused := v.submit("/", "/projects", map[string]string{"path": path})
	return refused["path"]
}

// folderOf is everything in a folder, by name and content.
func folderOf(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSocket != 0 {
			return err
		}
		content, err := os.ReadFile(path)
		fmt.Fprintf(&out, "%s %x\n", strings.TrimPrefix(path, dir), sha256.Sum256(content))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// stableRecords makes the records of a stable that does not run.
func stableRecords(t *testing.T, data string) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), data)
	must(t, err)
	must(t, store.Close())
	must(t, os.Chmod(data, 0o700))
}

func TestNextHasItsOwnFolderAndPort(t *testing.T) {
	t.Parallel()
	stable, err := sqlite.DefaultDir()
	must(t, err)
	next := stable + " Next"
	if !strings.HasSuffix(next, "/Library/Application Support/Reel Next") {
		t.Fatal(next)
	}
	for _, c := range []struct {
		args         []string
		data, beside string
		port         int
	}{
		{nil, stable, next, 4747},
		{[]string{"--next"}, next, stable, 4749},
		{[]string{"--next", "--port", "5001"}, next, stable, 5001},
		{[]string{"--port", "0", "--next"}, next, stable, 0},
		{[]string{"--next", "--data", "/tmp/a", "--beside", "/tmp/b"}, "/tmp/a", "/tmp/b", 4749},
	} {
		o, err := parseServe(flag.NewFlagSet("serve", flag.ContinueOnError), c.args)
		if err != nil || o.data != c.data || o.beside != c.beside || o.port != c.port {
			t.Errorf("%q: %q beside %q on %d, %v", c.args, o.data, o.beside, o.port, err)
		}
	}
}

func TestOneFolderIsNotBothLines(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	stableRecords(t, p.stable)
	linked := filepath.Join(shortDir(t), "linked")
	must(t, os.Symlink(p.stable, linked))
	before := folderOf(t, p.stable)
	// refused runs a serve that has to end by itself with why.
	refused := func(why string, args ...string) {
		t.Helper()
		code, out, errs := reel(append([]string{"serve", "--port", "0", "--assets", page(t), "--no-open"}, args...)...)
		if code != 1 || !strings.Contains(errs, why) {
			t.Errorf("%q: %d, %q %q", args, code, out, errs)
		}
	}
	same := "the same folder"
	refused(same, "--next", "--data", p.stable, "--beside", p.stable)
	refused(same, "--next", "--data", linked, "--beside", p.stable)
	refused(same, "--next", "--data", p.stable, "--beside", linked)
	refused(same, "--data", linked, "--beside", p.stable)
	// Stable's records under another name than the one next was told.
	refused("records of stable", "--next", "--data", p.stable, "--beside", p.next)
	refused("records of stable", "--next", "--data", linked, "--beside", p.next)
	if got := folderOf(t, p.stable); got != before {
		t.Errorf("next wrote into stable's folder:\n%s\nnot\n%s", got, before)
	}

	// The other way round: what next wrote is next's from then on.
	s := p.startNext()
	s.stop()
	refused("records of next", "--data", p.next, "--beside", p.stable)
	// The usual folder of a line is no other's, however the folders were named.
	stable, err := sqlite.DefaultDir()
	must(t, err)
	refused(same, "--next", "--data", stable, "--beside", p.stable)
	refused(same, "--data", stable+" Next", "--beside", p.next)
	for _, dir := range []string{stable, stable + " Next"} {
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Error(dir, "was made", err)
		}
	}
}

func TestNextWritesNothingIntoStablesFolder(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	stableRecords(t, p.stable)
	before := folderOf(t, p.stable)
	s := p.startNext()
	v := visit(t, p.next)
	if why := add(v, newRepository(t).path); why == "" {
		t.Error("added while stable does not answer")
	}
	s.stop()
	if got := folderOf(t, p.stable); got != before {
		t.Errorf("next wrote into stable's folder:\n%s\nnot\n%s", got, before)
	}
	if info, err := os.Stat(p.next); err != nil || info.Mode().Perm() != 0o700 {
		t.Error(info, err)
	}
}

// otherDaemon listens on the socket of a data folder and is no daemon that knows the question: one
// of an earlier build answers 404, a silent one never.
func otherDaemon(t *testing.T, data string, silent bool) {
	t.Helper()
	must(t, os.MkdirAll(data, 0o700))
	l, err := net.Listen("unix", filepath.Join(data, "reel.sock"))
	must(t, err)
	over := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if silent {
			select {
			case <-over:
			case <-r.Context().Done():
			}
			return
		}
		http.NotFound(w, r)
	})}
	go func() { _ = server.Serve(l) }()
	t.Cleanup(func() { close(over); _ = server.Close() })
}

func TestNextTakesNoProjectOfStable(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	mine, yours, third := newRepository(t), newRepository(t), newRepository(t)
	stable := p.startStable()
	next := p.startNext()
	s, n := visit(t, p.stable), visit(t, p.next)
	if why := add(s, mine.path); why != "" {
		t.Fatal(why)
	}
	if why := add(n, mine.path); !strings.Contains(why, "project of stable") {
		t.Errorf("stable's project: %q", why)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	must(t, os.Symlink(mine.path, linked))
	if why := add(n, linked); !strings.Contains(why, "project of stable") {
		t.Errorf("stable's project through a link: %q", why)
	}
	if why := add(n, yours.path); why != "" {
		t.Fatalf("a project stable has not: %q", why)
	}
	// Stable asks next the same way.
	if why := add(s, yours.path); !strings.Contains(why, "Reel Next") {
		t.Errorf("next's project in stable: %q", why)
	}
	next.stop()
	if why := add(s, yours.path); why != "" {
		t.Errorf("stable waits for next: %q", why)
	}
	stable.stop()
	p.startNext()
	n = visit(t, p.next)
	if why := add(n, third.path); !strings.Contains(why, "Stable does not answer") || !strings.Contains(why, "reel serve") {
		t.Errorf("with no stable: %q", why)
	}
}

func TestAPeerThatDoesNotKnowTheQuestion(t *testing.T) {
	t.Parallel()
	for name, silent := range map[string]bool{"of an earlier build": false, "silent": true} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t)
			otherDaemon(t, p.stable, silent)
			s := p.startNext()
			if why := add(visit(t, p.next), newRepository(t).path); !strings.Contains(why, "Stable does not answer") {
				t.Errorf("next: %q", why)
			}
			s.stop()
			// And for stable it is no next.
			q := pair{t: t, stable: filepath.Join(shortDir(t), "data"), next: filepath.Join(shortDir(t), "data")}
			otherDaemon(t, q.next, silent)
			q.startStable()
			if why := add(visit(t, q.stable), newRepository(t).path); why != "" {
				t.Errorf("stable: %q", why)
			}
		})
	}
}

// watched are the requests the agent of a machine was given.
type watched struct {
	*fakeAgent
	mu       sync.Mutex
	requests []executors.Request
}

func (w *watched) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	w.mu.Lock()
	w.requests = append(w.requests, req)
	w.mu.Unlock()
	return w.fakeAgent.Start(ctx, req)
}

func (w *watched) all() []executors.Request {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.requests)
}

// working gives the daemon of data a machine that carries runs out with fakes.
func working(t *testing.T, data string, agent executors.Runtime, repo repository) {
	t.Helper()
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
			forge: &fakeForge{address: repo.bare}, poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
}

func runsOf(t *testing.T, v *visitor, at string) (runs []struct{ Task, Status string }, suspended string) {
	t.Helper()
	page := v.get(at)
	must(t, json.Unmarshal(page.Props["runs"], &runs))
	var autopilot struct{ Suspended string }
	must(t, json.Unmarshal(page.Props["autopilot"], &autopilot))
	return runs, autopilot.Suspended
}

func TestNextsAutopilotAsksStable(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	repo := newRepository(t)
	working(t, p.next, &watched{fakeAgent: newAgent(t, repo)}, repo)
	stable := p.startStable()
	p.startNext()
	n := visit(t, p.next)
	at := addProject(t, n, repo, "later")
	stable.stop()
	// Switching on asks stable.
	_, refused := n.submit(at, at+"/autopilot", map[string]string{"to": "free"})
	if !strings.Contains(refused["autopilot"], "Stable does not answer") {
		t.Fatalf("switched on with no stable: %q", refused["autopilot"])
	}
	stable = p.startStable()
	n.post(at, at+"/autopilot", map[string]string{"to": "free"})
	// And so does each run of the autopilot.
	stable.stop()
	tasks := jig.Tasks{Now: time.Now}
	must(t, tasks.Create(repo.path, nodes.NewTask{ID: "urgent", Title: "Change the word now", Goal: "The word is another.", Class: process.T1}))
	must(t, tasks.Enqueue(repo.path, "urgent", 1))
	// Many looks at the queue.
	time.Sleep(500 * time.Millisecond)
	if runs, suspended := runsOf(t, n, at); len(runs) != 0 || suspended != "" {
		t.Fatalf("with no stable: %v, suspended %q", runs, suspended)
	}
	// Stable is back and has nothing of it: the task was not set aside and is taken.
	p.startStable()
	eventually(t, "taken once stable answers", func() bool { runs, _ := runsOf(t, n, at); return len(runs) > 0 })
}

func TestNextsAutopilotLeavesAProjectStableTookSince(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	repo := newRepository(t)
	working(t, p.next, &watched{fakeAgent: newAgent(t, repo)}, repo)
	stable := p.startStable()
	next := p.startNext()
	at := addProject(t, visit(t, p.next), repo, "later")
	// While next is down, stable takes it too.
	next.stop()
	if why := add(visit(t, p.stable), repo.path); why != "" {
		t.Fatal(why)
	}
	p.startNext()
	n := visit(t, p.next)
	_, refused := n.submit(at, at+"/autopilot", map[string]string{"to": "free"})
	if !strings.Contains(refused["autopilot"], "project of stable") {
		t.Errorf("%q", refused["autopilot"])
	}
	stable.stop()
}

// recorded is every message and every use of the bot's token that was asked for.
type recorded struct {
	mu   sync.Mutex
	what []string
}

func (r *recorded) note(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.what = append(r.what, what)
}

func (r *recorded) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.what)
}

func (r *recorded) Show(context.Context, notices.Alert) notices.Ended {
	r.note("macOS notification")
	return notices.Ended{Outcome: notices.Sent}
}

func (r *recorded) Send(context.Context, []byte, string, string) notices.Ended {
	r.note("Telegram message")
	return notices.Ended{Outcome: notices.Sent}
}

func (r *recorded) Chats(context.Context, []byte) ([]notices.Chat, error) {
	r.note("Telegram chats")
	return nil, nil
}

func (r *recorded) Save(context.Context, secrets.Name, []byte) error {
	r.note("token saved")
	return nil
}

func (r *recorded) Remove(context.Context, secrets.Name) error {
	r.note("token removed")
	return nil
}

func (r *recorded) SavedAt(_ context.Context, name secrets.Name) (time.Time, error) {
	if name != secrets.ClaudeCode {
		r.note("token asked for")
	}
	return time.Time{}, secrets.ErrMissing
}

func (r *recorded) Read(_ context.Context, name secrets.Name) ([]byte, error) {
	if name != secrets.ClaudeCode {
		r.note("token read")
	}
	return []byte("1:x"), nil
}

// recordedTeam is Slack as recorded sees it.
type recordedTeam struct{ *recorded }

func (r recordedTeam) Who(context.Context, []byte) (external.ChannelPerson, error) {
	r.note("Slack asked who")
	return external.ChannelPerson{}, nil
}

func (r recordedTeam) Place(context.Context, []byte, string) (external.ChannelPlace, time.Time, error) {
	r.note("Slack asked for a channel")
	return external.ChannelPlace{}, time.Time{}, nil
}

func (r recordedTeam) Send(context.Context, []byte, external.ChannelPlace, string, string) external.MessageEnd {
	r.note("message to a team")
	return external.MessageEnd{State: external.MessageSent}
}

func (r recordedTeam) Read(context.Context, []byte, external.ChannelPlace, string, time.Time, time.Time) ([]external.ChannelMessage, bool, error) {
	r.note("Slack read")
	return nil, false, nil
}

// recordedTracker is a tracker over HTTP as recorded sees it.
type recordedTracker struct {
	*recorded
	external.Tracker
}

func (r recordedTracker) Sweep(context.Context) error { return nil }

func (r recordedTracker) Open(context.Context, external.Setup, []string) (external.Cards, error) {
	r.note("board opened over HTTP")
	return nil, errors.New("no board")
}

func (r recordedTracker) Who(context.Context, external.Setup, []byte) (string, error) {
	r.note("tracker asked who")
	return "olena", nil
}

func TestNextSendsNoMessageAndLeavesTheBotsToken(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	repo := newRepository(t)
	repo.describe(t, trackerByName)
	seen := &recorded{}
	var carried *machine
	machines(t, p.next, func(string) *machine {
		carried = &machine{sandbox: openSandbox{}, trees: plainTrees{t}, runtimes: map[string]executors.Runtime{}, forge: &fakeForge{address: repo.bare},
			desktop: seen, telegram: seen, channel: recordedTeam{seen}, tracker: recordedTracker{recorded: seen},
			boardSetup: []external.Connector{&youtrack.Connector{HTTP: &httpapi.Board{Keys: seen}}}, keeper: seen, secrets: seen, poll: 20 * time.Millisecond}
		return carried
	})
	stable := p.startStable()
	p.startNext()
	n := visit(t, p.next)
	at := addProject(t, n, repo, "later")
	stable.stop()
	for path, body := range map[string]map[string]string{
		"/machine/telegram/token":  {"password": "123456:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		"/machine/telegram/remove": {},
		"/machine/slack/token":     {"password": "xoxp-0000000000"},
		"/machine/slack/remove":    {},
	} {
		if _, refused := n.submit(at+"/machine", path, body); !strings.Contains(refused["telegram_token"]+refused["slack_token"], "sends no messages") {
			t.Errorf("%s: %v", path, refused)
		}
	}
	for _, path := range []string{"/machine/telegram/chats", "/machine/telegram/test", "/machine/mac/test"} {
		if said := jsonOf(t, n, path); !strings.Contains(said, "sends no messages") {
			t.Errorf("%s: %s", path, said)
		}
	}
	// AC-08: a board over HTTP is shown, and neither allowed nor given a token.
	shown := boardOf(t, n, at)
	if _, refused := n.submit(at+"/settings", at+"/settings/board/allow", map[string]string{"digest": shown.Digest}); !strings.Contains(refused["action"], "stay with the stable Reel") {
		t.Errorf("a yes to a board over HTTP: %v", refused)
	}
	for path, body := range map[string]map[string]string{
		at + "/settings/board/token":       {"digest": shown.Digest, "password": "aB3xyz-0123456789"},
		"/machine/trackers/remove":         {"address": "https://example.com"},
		at + "/settings/board/setup/token": {"address": "https://example.com", "password": "aB3xyz-0123456789"},
	} {
		if _, refused := n.submit(at+"/settings", path, body); !strings.Contains(refused["tracker_token"], "stay with the stable Reel") {
			t.Errorf("%s: %v", path, refused)
		}
	}
	for _, path := range []string{"/create", "/settle", "/try", "/preview"} {
		if said := jsonOf(t, n, at+"/settings/board/setup"+path); !strings.Contains(said, "stay with the stable Reel") {
			t.Errorf("a setup of a board, %s: %s", path, said)
		}
	}
	if _, refused := n.submit(at+"/settings", at+"/settings/board/setup", map[string]string{"address": "https://example.com"}); !strings.Contains(refused["board"], "stay with the stable Reel") {
		t.Errorf("a section that is sent: %v", refused)
	}
	page := n.get(at + "/machine")
	var notes struct{ Reason string }
	must(t, json.Unmarshal(page.Props["notices"], &notes))
	if !strings.Contains(notes.Reason, "Next") {
		t.Errorf("why messages are off: %q", notes.Reason)
	}
	// What the leader and whoever else sends was given.
	if carried.desktop != nil || carried.telegram != nil || carried.keeper != nil || carried.channel != nil || carried.tracker != nil || carried.boardSetup != nil {
		t.Error("next keeps a way to send or to write the token")
	}
	for _, name := range []secrets.Name{secrets.TelegramBot, secrets.Slack, secrets.Tracker("https://example.com")} {
		if _, err := carried.secrets.Read(context.Background(), name); err == nil {
			t.Errorf("next can read the token of %s", name)
		}
	}
	if got := seen.all(); len(got) != 0 {
		t.Errorf("next asked for %q", got)
	}
}

// jsonOf posts to a path that answers in JSON and returns the answer.
func jsonOf(t *testing.T, v *visitor, path string) string {
	t.Helper()
	token := v.get("/").token
	req, err := http.NewRequest(http.MethodPost, v.origin+path, nil)
	must(t, err)
	for name, value := range map[string]string{"Origin": v.origin, "Accept": "application/json", "X-CSRF-TOKEN": token} {
		req.Header.Set(name, value)
	}
	res, err := v.client.Do(req)
	must(t, err)
	defer res.Body.Close()
	said, err := io.ReadAll(res.Body)
	must(t, err)
	return string(said)
}

func portOf(t *testing.T, origin string) int {
	t.Helper()
	u, err := url.Parse(origin)
	must(t, err)
	port, err := strconv.Atoi(u.Port())
	must(t, err)
	return port
}

func TestStablesChecksDoNotReachNext(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	var mine, its *ownPorts
	ported := func(into **ownPorts) func(string) *machine {
		return func(string) *machine {
			*into = &ownPorts{}
			return &machine{sandbox: openSandbox{}, trees: plainTrees{t}, runtimes: map[string]executors.Runtime{}, ports: *into,
				poll: 20 * time.Millisecond}
		}
	}
	machines(t, p.stable, ported(&mine))
	machines(t, p.next, ported(&its))
	p.startStable()
	alone := mine.list()
	if len(alone) != 2 {
		t.Fatal(alone)
	}
	next := p.startNext()
	own := its.list()
	if len(own) != 2 || own[0] != portOf(t, visit(t, p.next).origin) {
		t.Fatal(own)
	}
	// Asked at the time a check starts, so a next started since is closed too.
	if got := mine.list(); !slices.Equal(got, append(slices.Clone(alone), own...)) {
		t.Errorf("closed %v, next listens on %v", got, own)
	}
	next.stop()
	if got := mine.list(); !slices.Equal(got, alone) {
		t.Errorf("closed %v with no next", got)
	}
	// One that runs and does not say its ports leaves them unknown, and then no check is opened.
	otherDaemon(t, p.next, false)
	if got := mine.list(); got != nil {
		t.Errorf("%v are taken for all the ports beside a next that does not say its own", got)
	}
}

func TestNextKeepsChecksClosed(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	repo := newRepository(t)
	// A profile, so that a verification has checks to run.
	put(t, filepath.Join(repo.path, ".ai", "config.yaml"), "profiles: [go]\n")
	who := []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.invalid", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.invalid"}
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, who, "commit", "-qm", "profiles")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	agent := &watched{fakeAgent: newAgent(t, repo)}
	working(t, p.next, agent, repo)
	p.startStable()
	p.startNext()
	n := visit(t, p.next)
	at := addProject(t, n, repo, "later")
	n.post(at+"/settings", at+"/settings/check_access", map[string]string{"value": "open"})
	var own struct{ Access, AccessClosedBy string }
	must(t, json.Unmarshal(n.get(at + "/settings").Props["own"], &own))
	if own.Access != "open" || !strings.Contains(own.AccessClosedBy, "Next") {
		t.Errorf("the page says %+v", own)
	}
	if !strings.Contains(own.AccessClosedBy, "container") {
		t.Errorf("nothing is said of containers: %q", own.AccessClosedBy)
	}
	n.post(at, at+"/autopilot", map[string]string{"to": "free"})
	tasks := jig.Tasks{Now: time.Now}
	must(t, tasks.Enqueue(repo.path, "later", 1))
	eventually(t, "the checks asked for", func() bool {
		return slices.ContainsFunc(agent.all(), func(r executors.Request) bool { return r.Checks != nil && r.Checks.Access != "" })
	})
	for _, r := range agent.all() {
		if r.Checks != nil && r.Checks.Access != "" && r.Checks.Access != "closed" {
			t.Errorf("%s: the checks have access %q", r.Stage, r.Checks.Access)
		}
	}
}

func TestThePageSaysWhichLineItIs(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	repo := newRepository(t)
	stable := p.startStable()
	p.startNext()
	s, n := visit(t, p.stable), visit(t, p.next)
	at := addProject(t, n, repo, "later")
	html := func(v *visitor, path string) string {
		res, err := v.client.Get(v.origin + path)
		must(t, err)
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		must(t, err)
		return string(body)
	}
	for _, path := range []string{"/", at, at + "/machine", "/projects/none"} {
		if !strings.Contains(html(n, path), `<meta name="reel-line" content="next"`) {
			t.Errorf("next does not say what it is at %s", path)
		}
	}
	if strings.Contains(html(s, "/"), "reel-line") {
		t.Error("stable says it is a line of its own")
	}
	type beside struct {
		Runs    bool
		Address string
	}
	reelOf := func() (out *beside) {
		var reel struct{ Stable *beside }
		must(t, json.Unmarshal(n.get(at + "/machine").Props["reel"], &reel))
		return reel.Stable
	}
	if got := reelOf(); got == nil || !got.Runs || got.Address != s.origin {
		t.Errorf("stable runs at %s: %+v", s.origin, got)
	}
	stable.stop()
	if got := reelOf(); got == nil || got.Runs || got.Address != "" {
		t.Errorf("stable is stopped: %+v", got)
	}
}

// One browser has both pages: cookies do not tell the ports of one host name apart.
func TestOneBrowserIsSignedInToBothLines(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	p.startStable()
	p.startNext()
	jar, err := cookiejar.New(nil)
	must(t, err)
	enter := func(data string) *visitor {
		client := &http.Client{Jar: jar}
		link, err := daemon.Connect(data).Open(context.Background())
		must(t, err)
		u, err := url.Parse(link)
		must(t, err)
		v := &visitor{t: t, client: client, origin: "http://" + u.Host}
		v.read(client.Get(link))
		return v
	}
	s := enter(p.stable)
	enter(p.next)
	// Signed in to stable still, and a change there is taken as its page makes it.
	token := s.get("/").token
	req, err := http.NewRequest(http.MethodPost, s.origin+"/machine/mac/test", nil)
	must(t, err)
	for name, value := range map[string]string{"Origin": s.origin, "Accept": "application/json", "X-CSRF-TOKEN": token} {
		req.Header.Set(name, value)
	}
	res, err := s.client.Do(req)
	must(t, err)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Error("the change is refused:", res.Status)
	}
}

// The newest build of stable's folder is what "serve --next" runs, with real processes.
func TestNextRunsTheNewestBuild(t *testing.T) {
	t.Parallel()
	p := newPair(t)
	folder := local.Folder{Data: p.stable}
	// The newest build writes down how it was started and becomes the test binary again, as a
	// parent: started once more by exec it would write a second line.
	self, err := os.Executable()
	must(t, err)
	note := filepath.Join(t.TempDir(), "started")
	install := func(commit string, at time.Time, script string) {
		dir := folder.Dir(commit)
		must(t, os.MkdirAll(dir, 0o700))
		stub(t, filepath.Join(dir, "reel"), "#!/bin/sh\n"+script)
		must(t, local.Describe(dir, builds.Build{Commit: commit, At: at, GitHub: builds.Passed, Mac: builds.Passed}))
	}
	newest := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	install("aaaaaaa", newest.Add(-time.Hour), "exit 9\n")
	install("bbbbbbb", newest, fmt.Sprintf("echo \"$@\" >> '%s'\nexport %s=parent\nexec '%s' \"$@\"\n", note, playVar, self))

	// serve runs "serve --next" as a program of its own until it serves, and returns what it printed.
	serve := func(env ...string) string {
		t.Helper()
		out := &output{}
		cmd := exec.Command(self, "serve", "--next", "--data", p.next, "--beside", p.stable, "--port", "0", "--assets", page(t), "--no-open")
		cmd.Env = append(append(os.Environ(), playVar+"=parent"), env...)
		cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, out, time.Second
		must(t, cmd.Start())
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		defer func() {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(patience):
				_ = cmd.Process.Kill()
				<-done
				t.Error("it does not stop:", out.String())
			}
		}()
		eventually(t, "serving", func() bool {
			select {
			case <-done:
				t.Fatal("it ended:", out.String())
			default:
			}
			return strings.Contains(out.String(), "Reel serves http://")
		})
		return out.String()
	}
	serve()
	started, err := os.ReadFile(note)
	must(t, err)
	if got := strings.Count(string(started), "\n"); got != 1 || !strings.HasPrefix(string(started), "serve --next --data "+p.next) || !strings.Contains(string(started), "--no-open") {
		t.Errorf("started %d times: %q", got, started)
	}
	// A program as new as the newest build runs itself.
	must(t, os.Remove(note))
	serve(ownVar + "=" + newest.Format(time.RFC3339))
	if _, err := os.Stat(note); !errors.Is(err, fs.ErrNotExist) {
		t.Error("started the build it is already:", err)
	}
	// So does the program kept as the last that worked, named after a migration that failed: the newest
	// build would fail again.
	must(t, os.MkdirAll(filepath.Dir(lastGood(p.next)), 0o700))
	must(t, os.RemoveAll(lastGood(p.next)))
	must(t, os.WriteFile(lastGood(p.next), []byte("kept"), 0o700))
	serve(keptVar + "=" + lastGood(p.next))
	if _, err := os.Stat(note); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the program kept was replaced by the newest build:", err)
	}
	// So does any where there is no build.
	must(t, os.RemoveAll(folder.Builds()))
	serve()
}

func TestAFailedMigrationOfNextNamesACommandThatWorks(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	must(t, os.MkdirAll(filepath.Dir(lastGood(data)), 0o700))
	must(t, os.WriteFile(lastGood(data), []byte("kept"), 0o700))
	failed := &sqlite.MigrationError{Cause: errors.New("it broke"), Copy: "copy"}
	if got := withLastGood(options{data: data, line: daemon.Next}, failed).Error(); !strings.Contains(got, "serve --next --data") {
		t.Error(got)
	}
	if got := withLastGood(options{data: data, line: daemon.Stable}, failed).Error(); strings.Contains(got, "--next") {
		t.Error(got)
	}
}
