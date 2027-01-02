package tools_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	jig "github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

type machine struct{ engine *nodes.Engine }

// StartManual asks Jig's files first, as the leader does.
func (m machine) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	var p nodes.Project
	if err := m.engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(project); return err }); err != nil {
		return nodes.Run{}, err
	}
	if err := m.engine.Tasks.MayStart(p.Path, task); err != nil {
		return nodes.Run{}, err
	}
	return m.engine.StartManual(ctx, project, task, "abc")
}

// StartFix does as the leader does, but for the network and the tree.
func (m machine) StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() func()) (nodes.Run, error) {
	defer hold()()
	var p nodes.Project
	if err := m.engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(project); return err }); err != nil {
		return nodes.Run{}, err
	}
	if err := m.engine.Tasks.MayFix(p.Path, task); err != nil {
		return nodes.Run{}, err
	}
	if !existing {
		if err := m.engine.CreateFix(ctx, project, task); err != nil {
			return nodes.Run{}, err
		}
	}
	chosen, err := m.engine.PrepareFix(ctx, project, task.ID, "abc")
	if err != nil {
		return nodes.Run{}, err
	}
	return m.engine.StartFix(ctx, project, task.ID, chosen, filepath.Join(os.TempDir(), "reel-fix", task.ID), nodes.Begun{Level: p.Reach})
}

func (m machine) StartNew(context.Context, string, nodes.NewTask) (nodes.Run, error) {
	return nodes.Run{}, nodes.ErrRefused
}

func (m machine) StartAside(context.Context, string, lead.Aside) (nodes.Run, error) {
	return nodes.Run{}, nodes.ErrRefused
}

func (m machine) ContinueOnFresh(context.Context, string, func() func()) (nodes.Run, error) {
	return nodes.Run{}, nodes.ErrRefused
}

func (m machine) Stands(context.Context, string) error { return nil }

type fixture struct {
	*testing.T
	ctx     context.Context
	engine  *nodes.Engine
	store   *sqlite.Store
	handler http.Handler
	tools   *tools.Handler
	// root and other are two projects, each a git repository.
	root, other string
	project     string
	said        []string
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// commonDir does for the fixture what cmd/reel wires in from the project's adapter.
func commonDir(ctx context.Context, dir string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(string(out)))
}

func repository(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".ai/workspace\n.ai/runtime\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", ".gitignore")
	git(t, dir, "commit", "-q", "-m", "start")
	return dir
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	source := processtest.New()
	source.Proc.Routes[process.T0] = processtest.Route(process.T0)
	engine := &nodes.Engine{Version: "reel-test", Store: store, Content: files.New(data),
		Tasks: jig.Tasks{Now: time.Now}, Source: source, Now: time.Now}
	f := &fixture{T: t, ctx: ctx, engine: engine, store: store, root: repository(t), other: repository(t)}
	p, err := engine.AddProject(ctx, f.root)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := engine.AddProject(ctx, f.other)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.SetTrust(ctx, theirs.ID, "", true); err != nil {
		t.Fatal(err)
	}
	f.project = p.ID
	if err := engine.SetTrust(ctx, p.ID, "", true); err != nil {
		t.Fatal(err)
	}
	h := &tools.Handler{Acts: acts.New(engine, machine{engine}, ""), Origin: "http://reel.localhost:4747", CommonDir: commonDir}
	f.handler, f.tools = h.HTTP(), h
	return f
}

// call calls a tool as a session in dir does.
func (f *fixture) call(dir, name, args string) (text string, failed bool) {
	f.Helper()
	req := httptest.NewRequest(http.MethodPost, "/tool/"+name, strings.NewReader(args))
	req.Header.Set(tools.HeaderConversation, "c-1")
	req.Header.Set(tools.HeaderClient, "claude-code")
	req.Header.Set(tools.HeaderDir, url.PathEscape(dir))
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	var reply tools.Reply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		f.Fatalf("%s: %d %q", name, w.Code, w.Body.String())
	}
	f.said = append(f.said, w.Body.String())
	if len(w.Result().Cookies()) != 0 {
		f.Errorf("%s set a cookie", name)
	}
	return reply.Text, reply.Error
}

func (f *fixture) must(dir, name, args string) string {
	f.Helper()
	text, failed := f.call(dir, name, args)
	if failed {
		f.Fatalf("%s %s: %s", name, args, text)
	}
	return text
}
