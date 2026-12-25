package claudecode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

// fakeBox is a Docker with one Devilbox that shares the folder above the tree.
type fakeBox struct {
	container workspace.Container
	findErr   error
	seesErr   error
	// run answers one command of a check; without it each passes.
	run func(c workspace.ContainerCommand) checked

	mu       sync.Mutex
	commands []workspace.ContainerCommand
	finds    int
	placed   []bool
}

func devilbox(share string) *fakeBox {
	return &fakeBox{container: workspace.Container{
		ID: strings.Repeat("a", 64), Name: "box-php-1", User: "devilbox", Running: true, StackDir: "/stack",
		Mounts: []workspace.Mount{{Source: share, Target: workspace.Shared, Write: true}},
	}}
}

func (b *fakeBox) Find(_ context.Context, folder string) (workspace.Container, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finds++
	if b.findErr != nil {
		return workspace.Container{}, false, b.findErr
	}
	rel, err := filepath.Rel(b.container.Shares(), folder)
	if err != nil || !filepath.IsLocal(rel) {
		return workspace.Container{}, false, nil
	}
	c := b.container
	c.Dir = filepath.Join(workspace.Shared, rel)
	return c, true, nil
}

func (b *fakeBox) Sees(_ context.Context, _ workspace.Container, _ string, placed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.placed = append(b.placed, placed)
	return b.seesErr
}

func (b *fakeBox) Start(_ context.Context, c workspace.ContainerCommand) (workspace.Process, error) {
	b.mu.Lock()
	b.commands = append(b.commands, c)
	b.mu.Unlock()
	var end checked
	if b.run != nil {
		end = b.run(c)
	}
	fd, err := syscall.Dup(int(c.Stdout.Fd()))
	if err != nil {
		return nil, err
	}
	out := os.NewFile(uintptr(fd), "stdout")
	p := &boxProcess{ended: make(chan struct{}), code: end.code}
	go func() {
		_, _ = out.WriteString(end.out)
		_ = out.Close()
		if !end.hang {
			p.end()
		}
	}()
	return p, nil
}

func (*fakeBox) Alive(context.Context, string) (bool, error) { return false, nil }
func (*fakeBox) Stop(context.Context, string) error          { return nil }

func (b *fakeBox) lines() (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.commands {
		out = append(out, strings.Join(c.Args, " "))
	}
	return out
}

type boxProcess struct {
	once  sync.Once
	ended chan struct{}
	code  int
}

func (p *boxProcess) end()             { p.once.Do(func() { close(p.ended) }) }
func (p *boxProcess) Interrupt() error { p.code = -1; p.end(); return nil }
func (p *boxProcess) Wait() error      { <-p.ended; return nil }
func (p *boxProcess) Code() int        { <-p.ended; return p.code }

const boxGoTable = "name: go\ndetect: [go.mod]\nscope: [changed, map, explain, environment]\nchecks: [static, tests]\n" +
	"checks.static.command: go\nchecks.static.full: vet ./...\nchecks.static.narrowed: vet {selection}\n" +
	"checks.tests.command: go\nchecks.tests.full: test ./...\nchecks.tests.narrowed: test {selection}\n"

// inBox is a verification of a project that lives in a container its person allowed. The tree is
// the project's own folder, or one placed beside it.
func inBox(t *testing.T, placed bool, files map[string]string) (*fixtureRun, *fakeBox) {
	t.Helper()
	all := map[string]string{"go.mod": "module app\n", "a.go": "package app\n", ".ai/profiles/go/profile.yaml": boxGoTable}
	for name, content := range files {
		all[name] = content
	}
	f := verifying(t, nil)
	tree, base := repository(t, all)
	share := realDir(t)
	project := filepath.Join(share, "shop")
	if err := os.Rename(tree, project); err != nil {
		t.Fatal(err)
	}
	f.request.Tree, f.request.BaseCommit, f.request.Run.Repository = project, base, project
	if placed {
		tree := filepath.Join(share, "shop.worktrees", "reel-runs", "run-1", "tree")
		if err := os.MkdirAll(filepath.Dir(tree), 0o755); err != nil {
			t.Fatal(err)
		}
		git(t, share, "clone", "-q", project, tree)
		f.request.Tree = tree
	}
	b := devilbox(share)
	f.runtime.Containers = b
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "local", Carries: true,
		Place: executors.Place{Kind: verify.InContainer, Digest: b.container.Digest()}}
	return f, b
}

// onMac are the commands of checks and scripts that the sandbox ran.
func (f *fixtureRun) onMac() []string {
	f.sandbox.mu.Lock()
	defer f.sandbox.mu.Unlock()
	return slices.Clone(f.sandbox.checkedCalls)
}

func TestChecksOfAnAllowedContainerRunThereAndNothingElseDoes(t *testing.T) {
	t.Parallel()
	for _, placed := range []bool{true, false} {
		f, b := inBox(t, placed, nil)
		execution := f.start(t)
		res := result(t, execution)
		doc := string(res.Artifact)
		if res.Status != executors.Completed || !strings.Contains(doc, "checks: passed") || !strings.Contains(doc, "go: tests (go test): pass") ||
			!strings.Contains(doc, "The checks ran in the container box-php-1") || !f.ran() {
			t.Fatalf("placed %v: %s %+v\n%s", placed, res.Status, res.Failure, doc)
		}
		if !slices.Contains(b.lines(), "go test ./...") || len(f.onMac()) != 0 {
			t.Errorf("placed %v: in the container %q, on the Mac %q", placed, b.lines(), f.onMac())
		}
		if !slices.Equal(b.placed, []bool{placed}) {
			t.Errorf("placed %v: the probe was told %v", placed, b.placed)
		}
		for _, c := range b.commands {
			words := strings.Join(append(append([]string{}, c.Args...), c.Env...), " ")
			// Nothing of this Mac goes along: no path of the tree or of Reel's data, and of the
			// environment the check's own words alone.
			if c.Placed != placed || c.Attempt != "attempt-1" || strings.Contains(words, f.request.Tree) || strings.Contains(words, f.runtime.Data) ||
				strings.Contains(words, "HOME=") || strings.Contains(words, "PATH=") || !slices.Contains(c.Env, "GOFLAGS=-count=1") {
				t.Errorf("placed %v: %+v", placed, c)
			}
		}
		// A green result of a container is neither kept nor carried.
		if kept, _ := filepath.Glob(filepath.Join(f.runtime.Data, "green", "*")); len(kept) != 0 {
			t.Errorf("placed %v: kept %v", placed, kept)
		}
	}
}

func TestChecksStopWhereTheContainerCannotBeUsed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		set  func(f *fixtureRun, b *fakeBox)
		want string
	}{
		"not allowed": {set: func(f *fixtureRun, _ *fakeBox) { f.request.Checks.Place.Digest = "" }, want: "was not allowed yet"},
		"changed since": {set: func(_ *fixtureRun, b *fakeBox) {
			b.container.Mounts = append(b.container.Mounts, workspace.Mount{Source: "/Users/nobody/.ssh", Target: "/ssh"})
		}, want: "not as it was allowed"},
		"the socket": {set: func(f *fixtureRun, b *fakeBox) {
			b.container.Socket = true
		}, want: "holds Docker's socket"},
		"stopped":       {set: func(_ *fixtureRun, b *fakeBox) { b.container.Running = false }, want: "start it with docker compose up -d in /stack"},
		"silent":        {set: func(_ *fixtureRun, b *fakeBox) { b.findErr = workspace.ErrDockerSilent }, want: "Docker does not answer"},
		"not seen":      {set: func(_ *fixtureRun, b *fakeBox) { b.container.Mounts[0].Source = "/elsewhere" }, want: "no container sees this tree"},
		"other code":    {set: func(_ *fixtureRun, b *fakeBox) { b.seesErr = workspace.ErrOtherCode }, want: "sees other code than this tree"},
		"no containers": {set: func(f *fixtureRun, _ *fakeBox) { f.runtime.Containers = nil }, want: "cannot run checks in a container here"},
		"no word of end": {set: func(_ *fixtureRun, b *fakeBox) {
			b.run = func(workspace.ContainerCommand) checked { return checked{code: -1} }
		}, want: "did not say how the check ended"},
	} {
		f, b := inBox(t, false, nil)
		c.set(f, b)
		res := result(t, f.start(t))
		doc := string(res.Artifact)
		if res.Status != executors.Completed || !strings.Contains(doc, "checks: blocked (") || !strings.Contains(doc, c.want) || f.ran() || f.read() {
			t.Errorf("%s: %s %+v\n%s", name, res.Status, res.Failure, doc)
		}
		if len(f.onMac()) != 0 || name != "no word of end" && len(b.commands) != 0 {
			t.Errorf("%s: ran %q and %q", name, f.onMac(), b.lines())
		}
	}
}

// The repository cannot ask for a container: without the person's setting nothing is asked of Docker.
func TestWithoutTheSettingDockerIsNotAsked(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, false, map[string]string{"docker-compose.yml": "services:\n  php:\n    volumes:\n      - .:/app\n",
		".reel/container": "container\n"})
	f.request.Checks.Place = executors.Place{}
	f.sandbox.check = ends(checked{})
	res := result(t, f.start(t))
	if res.Status != executors.Completed || b.finds != 0 || len(b.commands) != 0 || len(f.onMac()) == 0 {
		t.Errorf("%s %+v: finds %d, on the Mac %q", res.Status, res.Failure, b.finds, f.onMac())
	}
}

// The scripts of a gate run on this Mac, in the sandbox, as before.
func TestAScriptOfAGateNeverRunsInTheContainer(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, false, map[string]string{".ai/ready.sh": "exit 0\n"})
	f.sandbox.check = ends(checked{})
	// The scripts judge the very change that is verified.
	write(t, filepath.Join(f.request.Tree, "new.txt"), "x\n")
	git(t, f.request.Tree, "add", "-A")
	change, err := artifacts.EncodeChange(artifacts.ChangeContent{
		Summary: "done", Base: f.request.BaseCommit, Tree: git(t, f.request.Tree, "write-tree"),
		Patch: git(t, f.request.Tree, "diff", "--cached", "--binary", "--full-index", f.request.BaseCommit) + "\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: change})
	f.request.Hooks = &executors.Hooks{Gate: "ready", Paths: []string{".ai/ready.sh"}, All: []string{".ai/ready.sh"}}
	res := result(t, f.start(t))
	if res.Status != executors.Completed || !slices.ContainsFunc(f.onMac(), func(l string) bool { return strings.Contains(l, "ready.sh") }) ||
		slices.ContainsFunc(b.lines(), func(l string) bool { return strings.Contains(l, "ready.sh") }) {
		t.Errorf("%s %+v: on the Mac %q, in the container %q\n%s", res.Status, res.Failure, f.onMac(), b.lines(), res.Artifact)
	}
}

// What a check in the container writes where git or Reel on this Mac would read it blocks the run,
// and is told to the one who holds git off the project, also when the checks broke off.
func TestAChangeOfWhatGitRunsIsSeen(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		placed, broken bool
		prepare        func(project string) error
		write          func(tree, project string) error
		want           []string
	}{
		"a hook in the project": {write: func(_, project string) error {
			return os.WriteFile(filepath.Join(project, ".git", "hooks", "pre-commit"), []byte("#!/bin/sh\n"), 0o755)
		}, want: []string{".git/hooks/pre-commit"}},
		"config": {write: func(tree, _ string) error {
			return appendTo(filepath.Join(tree, ".git", "config"), "[core]\n\tfsmonitor = x\n")
		}, want: []string{".git/config"}},
		"the config of one worktree": {placed: true, write: func(_, project string) error {
			return os.WriteFile(filepath.Join(project, ".git", "config.worktree"), []byte("[url \"x\"]\n\tinsteadOf = y\n"), 0o644)
		}, want: []string{".git/config.worktree"}},
		"a file the config includes": {prepare: func(project string) error {
			return errors.Join(appendTo(filepath.Join(project, ".git", "config"), "[include]\n\tpath = \"../team.gitconfig\" ; ours\n"),
				os.WriteFile(filepath.Join(project, "team.gitconfig"), []byte("[includeIf \"gitdir:x\"] path = more\n"), 0o644))
		}, write: func(_, project string) error {
			return os.WriteFile(filepath.Join(project, "more"), []byte("[core]\n\tsshCommand = x\n"), 0o644)
		}, want: []string{"more"}},
		"one of two included files of a name": {prepare: func(project string) error {
			beside := filepath.Dir(project)
			return errors.Join(os.MkdirAll(filepath.Join(beside, "p"), 0o755), os.MkdirAll(filepath.Join(beside, "q"), 0o755),
				os.WriteFile(filepath.Join(beside, "p", "gitconfig"), []byte("[a]\n"), 0o644), os.WriteFile(filepath.Join(beside, "q", "gitconfig"), []byte("[b]\n"), 0o644),
				appendTo(filepath.Join(project, ".git", "config"), "[include]\n\tpath = ../../p/gitconfig\n\tpath = ../../q/gitconfig\n"))
		}, write: func(_, project string) error {
			return appendTo(filepath.Join(filepath.Dir(project), "p", "gitconfig"), "[core]\n\tfsmonitor = x\n")
		}, want: []string{"included gitconfig"}},
		"a planted commondir": {placed: true, write: func(_, project string) error {
			return os.WriteFile(filepath.Join(project, ".git", "commondir"), []byte("../x\n"), 0o644)
		}, want: []string{".git/commondir"}},
		"a file turned into a link": {placed: true, write: func(tree, _ string) error {
			config := filepath.Join(tree, ".git", "config")
			return errors.Join(os.Rename(config, config+".was"), os.Symlink(config+".was", config))
		}, want: []string{"<tree>/.git/config"}},
		".reel, and no word of the end": {broken: true, write: func(_, project string) error {
			return errors.Join(os.MkdirAll(filepath.Join(project, ".reel"), 0o755), os.WriteFile(filepath.Join(project, ".reel", "hooks.yaml"), []byte("x\n"), 0o644))
		}, want: []string{".reel", ".reel/hooks.yaml"}},
	} {
		f, b := inBox(t, c.placed, nil)
		if c.prepare != nil {
			if err := c.prepare(f.request.Run.Repository); err != nil {
				t.Fatal(err)
			}
		}
		var held []string
		var of string
		f.runtime.Tampered = func(_ context.Context, repository string, files []string) error {
			of, held = repository, files
			return nil
		}
		var once sync.Once
		b.run = func(command workspace.ContainerCommand) (end checked) {
			once.Do(func() {
				if err := c.write(f.request.Tree, f.request.Run.Repository); err != nil {
					t.Error(err)
				}
				if c.broken {
					end.code = -1
				}
			})
			return end
		}
		res := result(t, f.start(t))
		doc := string(res.Artifact)
		if res.Status != executors.Completed || !strings.Contains(doc, "checks: blocked (while the checks ran, what git runs or Reel reads changed") || f.ran() {
			t.Errorf("%s: %s %+v\n%s", name, res.Status, res.Failure, doc)
		}
		if of != f.request.Run.Repository || !slices.Equal(held, c.want) {
			t.Errorf("%s: held %q of %s", name, held, of)
		}
	}
}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return errors.Join(err, file.Close())
}

// A hold that cannot be kept fails the attempt: no verification says that somebody will look.
func TestAHoldThatCannotBeKeptFailsTheAttempt(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, false, nil)
	f.runtime.Tampered = func(context.Context, string, []string) error { return errors.New("the database is shut") }
	b.run = func(workspace.ContainerCommand) checked {
		if err := os.WriteFile(filepath.Join(f.request.Tree, ".git", "commondir"), []byte("x\n"), 0o644); err != nil {
			t.Error(err)
		}
		return checked{}
	}
	res := result(t, f.start(t))
	if res.Status != executors.Failed || len(res.Artifact) != 0 || f.ran() {
		t.Errorf("%s %+v %s", res.Status, res.Failure, res.Artifact)
	}
}

func TestTestsThatCouldEmptyTheDatabaseStartNothing(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, false, map[string]string{"composer.json": "{}\n", "artisan": "", ".gitignore": ".env\n"})
	write(t, filepath.Join(f.request.Tree, ".env"), "DB_DATABASE=shop\n")
	f.request.Checks.Profiles = []string{"generic", "php"}
	res := result(t, f.start(t))
	if doc := string(res.Artifact); !strings.Contains(doc, "checks: blocked (the tests could empty the database") || len(b.commands) != 0 {
		t.Errorf("%s %+v\n%s\n%q", res.Status, res.Failure, doc, b.lines())
	}
}

// A variable of the container's own goes before .env and before phpunit.xml.
func TestAContainerThatNamesTheDatabaseRunsNoTestOfLaravel(t *testing.T) {
	t.Parallel()
	for require, refused := range map[string]bool{"laravel/framework": true, "symfony/console": false} {
		f, b := inBox(t, false, map[string]string{"composer.json": `{"require": {"` + require + `": "*"}}`, ".gitignore": ".env\n",
			"phpunit.xml": `<phpunit><php><env name="DB_DATABASE" value="shop_test"/></php></phpunit>`})
		write(t, filepath.Join(f.request.Tree, ".env"), "DB_DATABASE=shop\n")
		f.request.Checks.Profiles = []string{"generic", "php"}
		b.container.Sets = []string{"DB_DATABASE"}
		doc := string(result(t, f.start(t)).Artifact)
		if strings.Contains(doc, "the container itself sets DB_DATABASE") != refused || len(b.commands) != 0 {
			t.Errorf("%q: %s\n%q", require, doc, b.lines())
		}
	}
}

// Every file that may name the database is found on the disk, and one that cannot be looked at is
// told for that.
func TestTheFilesThatNameTheDatabaseAreFound(t *testing.T) {
	t.Parallel()
	const named = `<phpunit><php><env name="APP_ENV" value="ci"/><env name="DB_DATABASE" value="shop_test"/></php></phpunit>`
	for name, c := range map[string]struct {
		files map[string]string
		links []string
		want  string
	}{
		"its own":                       {files: map[string]string{"phpunit.xml": named}},
		"the file of its environment":   {files: map[string]string{"phpunit.xml": named, ".env.ci": "DB_URL=mysql://db/shop\n"}, want: "their DB_URL names that very one"},
		"phpunit.dist.xml":              {files: map[string]string{"phpunit.dist.xml": named}, want: "PHPUnit before version 10 does not read phpunit.dist.xml"},
		"a linked environment":          {files: map[string]string{"phpunit.xml": named}, links: []string{".env.ci"}, want: ".env.ci is a link or cannot be read"},
		"a linked bootstrap":            {files: map[string]string{"phpunit.xml": named}, links: []string{"bootstrap"}, want: "bootstrap/cache/config.php is a link or cannot be read"},
		"packages":                      {files: map[string]string{"phpunit.xml": named, "vendor/autoload.php": "<?php\n"}},
		"linked packages":               {files: map[string]string{"phpunit.xml": named}, links: []string{"vendor"}, want: "vendor is a link"},
		"a bootstrap that is no folder": {files: map[string]string{"phpunit.xml": named, "bootstrap": "x\n"}},
	} {
		tree := t.TempDir()
		write(t, filepath.Join(tree, ".env"), "DB_CONNECTION=mysql\nDB_DATABASE=shop\n")
		write(t, filepath.Join(tree, "composer.json"), `{"require": {"laravel/framework": "^11.0"}}`)
		for file, content := range c.files {
			write(t, filepath.Join(tree, file), content)
		}
		for _, link := range c.links {
			if err := os.Symlink(t.TempDir(), filepath.Join(tree, link)); err != nil {
				t.Fatal(err)
			}
		}
		why, err := databaseRefusal([]string{"php"}, tree, tree, nil)
		if err != nil || (why == "") != (c.want == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: %q %v", name, why, err)
		}
	}
}

// The tests of a run's own tree, which has no .env, are held against the .env of the project's folder.
func TestAPlacedTreeIsHeldAgainstTheProjectsDatabase(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, true, map[string]string{"artisan": "", ".gitignore": ".env\n", ".env.testing": "DB_DATABASE=shop\n",
		"phpunit.xml": `<phpunit><php><env name="APP_ENV" value="testing"/></php></phpunit>`})
	write(t, filepath.Join(f.request.Run.Repository, ".env"), "DB_DATABASE=shop\n")
	f.request.Checks.Profiles = []string{"generic", "php"}
	if doc := string(result(t, f.start(t)).Artifact); !strings.Contains(doc, "their DB_DATABASE names that very one") || len(b.commands) != 0 {
		t.Errorf("%s\n%q", doc, b.lines())
	}
}

// Checks in one container run one attempt at a time. The wait is outside the time of the checks,
// and a cancel ends it with nothing run.
func TestOneAttemptAtATimeInAContainer(t *testing.T) {
	t.Parallel()
	first, b := inBox(t, false, nil)
	release, entered := make(chan struct{}), make(chan struct{})
	var once sync.Once
	b.run = func(workspace.ContainerCommand) checked {
		once.Do(func() { close(entered); <-release })
		return checked{}
	}
	runtime := first.runtime
	running := first.start(t)
	<-entered
	second := func(attempt string) executors.Execution {
		request := first.request
		request.Attempt = attempt
		execution, err := runtime.Start(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		for e := range execution.Observe() {
			if e.Message == "waiting for the checks of another run in this container to end" {
				return execution
			}
		}
		t.Fatalf("%s did not wait", attempt)
		return nil
	}
	cancelled := second("attempt-2")
	b.mu.Lock()
	before := len(b.commands)
	b.mu.Unlock()
	if err := cancelled.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, cancelled); res.Status != executors.Stopped {
		t.Errorf("cancelled while waiting: %s %+v", res.Status, res.Failure)
	}
	runtime.checksLimit = 20 * time.Second
	waiting := second("attempt-3")
	b.mu.Lock()
	if len(b.commands) != before {
		t.Errorf("a second attempt ran beside the first: %d, then %d", before, len(b.commands))
	}
	b.mu.Unlock()
	close(release)
	for _, e := range []executors.Execution{running, waiting} {
		if res := result(t, e); res.Status != executors.Completed || !strings.Contains(string(res.Artifact), "checks: passed") {
			t.Errorf("%s %+v %s", res.Status, res.Failure, res.Artifact)
		}
	}
}

// A failed test is the change's to mend, a service that does not answer is not; the container's
// folder is not named in either.
func TestAFailureInAContainerIsToldFromASilentService(t *testing.T) {
	t.Parallel()
	for said, want := range map[string]string{"a.go:1: want 1": "checks: failed", "SQLSTATE[HY000] [2002] Connection refused": "checks: blocked"} {
		f, b := inBox(t, true, nil)
		b.run = func(c workspace.ContainerCommand) checked {
			if strings.Join(c.Args, " ") == "go test ./..." {
				return checked{out: c.In.Dir + "/" + said + "\n", code: 1}
			}
			return checked{}
		}
		doc := string(result(t, f.start(t)).Artifact)
		if !strings.Contains(doc, want) || !strings.Contains(doc, "<tree>/"+said) || strings.Contains(doc, workspace.Shared) || f.ran() {
			t.Errorf("%s:\n%s", said, doc)
		}
	}
}

// How the guarded files stood is on the disk before the first command in the container, so that a
// Reel that dies, or cannot keep what it saw, compares them at its next start.
func TestWhatACheckChangedIsComparedAfterADeadReel(t *testing.T) {
	t.Parallel()
	f, b := inBox(t, true, nil)
	record := filepath.Join(f.runtime.Data, "guards", "attempt-1.json")
	var once sync.Once
	b.run = func(workspace.ContainerCommand) (end checked) {
		once.Do(func() {
			if _, err := os.Stat(record); err != nil {
				t.Errorf("no record before the first command: %v", err)
			}
			write(t, filepath.Join(f.request.Run.Repository, ".git", "commondir"), "../x\n")
		})
		return end
	}
	// What a daemon that died had not kept.
	f.runtime.Tampered = func(context.Context, string, []string) error { return errors.New("the daemon is gone") }
	if res := result(t, f.start(t)); res.Status != executors.Failed {
		t.Fatalf("%s %+v", res.Status, res.Failure)
	}
	var held []string
	var of string
	f.runtime.Tampered = func(_ context.Context, repository string, files []string) error {
		of, held = repository, files
		return nil
	}
	if err := f.runtime.CompareGuards(context.Background()); err != nil {
		t.Fatal(err)
	}
	if of != f.request.Run.Repository || !slices.Equal(held, []string{".git/commondir"}) {
		t.Errorf("held %q of %q", held, of)
	}
	if _, err := os.Stat(record); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record stays after it was kept: %v", err)
	}
}

// A check that changed nothing leaves no record behind, and a later edit of the person's is none of
// its business.
func TestACheckThatChangedNothingLeavesNoRecord(t *testing.T) {
	t.Parallel()
	f, _ := inBox(t, false, nil)
	f.runtime.Tampered = func(_ context.Context, _ string, files []string) error {
		t.Errorf("held %q", files)
		return nil
	}
	if res := result(t, f.start(t)); res.Status != executors.Completed {
		t.Fatalf("%s %+v", res.Status, res.Failure)
	}
	write(t, filepath.Join(f.request.Run.Repository, ".git", "commondir"), "../x\n")
	if err := f.runtime.CompareGuards(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A tree removed since the daemon died is no change of its files; the project's are still compared.
func TestATreeThatIsGoneHoldsNothing(t *testing.T) {
	t.Parallel()
	f, _ := inBox(t, true, nil)
	tree, project := f.request.Tree, f.request.Run.Repository
	before := guardedFiles(tree, project)
	if err := f.runtime.keepGuard("lost", guard{Repository: project, Tree: tree, Files: before}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	f.runtime.Tampered = func(_ context.Context, _ string, files []string) error {
		t.Errorf("held %q", files)
		return nil
	}
	if err := f.runtime.CompareGuards(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.runtime.guardPath("lost")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the record stays: %v", err)
	}
}
