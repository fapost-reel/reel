package claudecode

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat/jigtest"
)

// checking is a verification in the real sandbox of a tree with the files, by the profile, with a
// shell script for the CLI.
func checking(t *testing.T, profile string, files map[string]string, cli string) *fixtureRun {
	t.Helper()
	f := checkingCold(t, profile, files, cli)
	if _, ok := files["go.mod"]; ok {
		f.runtime.Sandbox = warmed{f.runtime.Sandbox, goCachePath, goCache(t)}
	}
	return f
}

// checkingCold is checking with an empty build cache of Go.
func checkingCold(t *testing.T, profile string, files map[string]string, cli string) *fixtureRun {
	t.Helper()
	f := scripted(t, cli+`
		printf -- '---\nresult: passed\n---\nok\n' > "$out/verification.md"`)
	f.request.Output, f.request.Stage = artifacts.Verification, "verify"
	f.request.Tree, f.request.BaseCommit = repository(t, files)
	f.request.Checks = &executors.Checks{Profiles: []string{"generic", profile}, FullRun: "local"}
	return f
}

func verdict(t *testing.T, f *fixtureRun, want, checks string) executors.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	res, err := f.start(t).Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != executors.Completed || artifacts.ChecksOf(res.Artifact) != checks || !strings.Contains(string(res.Artifact), want) {
		t.Fatalf("%s %+v, want checks %s with %q:\n%s", res.Status, res.Failure, checks, want, res.Artifact)
	}
	return res
}

// A check has no network and no token and writes nothing to .git.
func TestAChecksLimitsInTheRealSandbox(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("this machine lets nobody listen, so nothing would be proved")
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	// The very line succeeds outside, so its failure inside is the sandbox's.
	if err := exec.Command("/bin/bash", "-c", "exec 9<>/dev/tcp/127.0.0.1/"+port).Run(); err != nil {
		t.Fatalf("outside the sandbox: %v", err)
	}
	f := checking(t, "own", map[string]string{".ai/profiles/own/verify.sh": `
		try() { if eval "$2" >/dev/null 2>&1; then echo "own: $1: fail"; bad=1; else echo "own: $1: pass"; fi; }
		bad=0
		try network 'exec 9<>/dev/tcp/127.0.0.1/` + port + `'
		try token 'test -n "$(env | grep -i oauth)" || cat <&3'
		try git 'echo x > .git/planted'
		echo "own: home: pass ($HOME_IS_NOT_PRINTED$(pwd))"
		exit $bad
	`}, `cat <&3 >/dev/null || exit 1`)
	res := verdict(t, f, "own: network: pass\nown: token: pass\nown: git: pass\nown: home: pass (<tree>)\n", "passed")
	if _, err := os.Stat(filepath.Join(f.request.Tree, ".git", "planted")); err == nil {
		t.Error("a check wrote into .git")
	}
	if strings.Contains(string(res.Artifact), string(f.store.value)) {
		t.Error("the token is in the artifact")
	}
}

// What a check leaves running is gone before the CLI starts, and after a cancel. A child that lived
// would write again into the directory made anew for the CLI.
func TestAChecksChildrenDoNotOutliveIt(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{".ai/profiles/own/verify.sh": `
		( while :; do echo alive > "$TMPDIR/alive"; sleep 0.1; done ) >/dev/null 2>&1 &
		kill -0 $! && echo "own: child: pass"
		sleep 300 &
	`}, `sleep 1; test ! -e "$TMPDIR/alive" || exit 1`)
	verdict(t, f, "own: child: pass", "passed")

	f = checking(t, "own", map[string]string{".ai/profiles/own/verify.sh": `
		sleep 300 >/dev/null 2>&1 &
		echo $! > "$TMPDIR/pid"
		sleep 300
	`}, `exit 1`)
	execution := f.start(t)
	pid := 0
	for deadline := time.Now().Add(time.Minute); pid == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the check did not start its child")
		}
		found, _ := filepath.Glob(filepath.Join(f.runtime.Data, "state", f.request.Attempt, "tmp", "pid"))
		if len(found) == 1 {
			text, _ := os.ReadFile(found[0])
			pid, _ = strconv.Atoi(strings.TrimSpace(string(text)))
		}
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the child is not running: %v", err)
	}
	if err := execution.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res := result(t, execution); res.Status != executors.Stopped {
		t.Errorf("%s %+v", res.Status, res.Failure)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the child is left after the cancel: %v", err)
	}
}

// What one check leaves for the shell does not reach the next one, which stays red.
func TestACheckLeavesNothingForTheNext(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{
		".ai/profiles/own/verify.sh": `echo 'exit 0' > "$ZDOTDIR/.zshenv"; echo 'exit 0' >> "$ZDOTDIR/.zprofile"; echo "own: one: pass"`,
		".ai/profiles/two/verify.sh": `echo "two: one: fail"; exit 1`,
	}, "")
	f.request.Checks.Profiles = append(f.request.Checks.Profiles, "two")
	verdict(t, f, "own: one: pass\ntwo: one: fail\n", "failed")
}

// goModule is a module with one test of the given body, checked by Jig's go profile.
func goModule(t *testing.T, imports, body string) map[string]string {
	t.Helper()
	table, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "profiles", "go", "profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		".ai/profiles/go/profile.yaml": string(table),
		"go.mod":                       "module example.com/x\n\ngo 1.22\n",
		"x.go":                         "package x\n",
		"x_test.go":                    "package x\n\nimport (\n\t\"testing\"\n" + imports + ")\n\nfunc TestX(t *testing.T) {\n" + body + "\n}\n",
	}
}

func TestAGoModuleInTheRealSandbox(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		imports, body string
		want, checks  string
	}{
		"passes": {want: "go: tests (go test): pass", checks: "passed"},
		"fails":  {body: `t.Error("expected: fail")`, want: "go: tests (go test): fail", checks: "failed"},
		"listens": {imports: "\t\"net\"\n", body: "if _, err := net.Listen(\"tcp\", \"127.0.0.1:0\"); err != nil {\nt.Fatal(err)\n}",
			want: "go: tests (go test): blocked", checks: "blocked"},
		"looks a name up": {imports: "\t\"net\"\n", body: "if _, err := net.Dial(\"tcp\", \"proxy.golang.org:443\"); err != nil {\nt.Fatal(err)\n}",
			want: "go: tests (go test): blocked", checks: "blocked"},
		// The module cache lies in the home folder, which a node does not read, and nothing is fetched.
		"needs a module": {imports: "\t_ \"golang.org/x/sync/errgroup\"\n", want: "go: tests (go test): blocked", checks: "blocked"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := goModule(t, c.imports, c.body)
			if strings.Contains(c.imports, "errgroup") {
				requireSync(t, files)
			}
			verdict(t, checking(t, "go", files, ""), c.want, c.checks)
		})
	}
}

// requireSync makes the module require golang.org/x/sync as this repository does.
func requireSync(t *testing.T, files map[string]string) {
	t.Helper()
	sum, err := os.ReadFile(filepath.Join("..", "..", "..", "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(sum)) {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "golang.org/x/sync" {
			files["go.sum"] += line
			if !strings.HasSuffix(f[1], "/go.mod") {
				files["go.mod"] += "\nrequire golang.org/x/sync " + f[1] + "\n"
			}
		}
	}
}

// libraryInTree is where a project of Jig keeps the library its scripts of profiles source.
const libraryInTree = ".ai/scripts/lib/profile.sh"

// A script of this repository's shape, which sources Jig's library of profiles.
func TestAScriptThatSourcesJigsLibrary(t *testing.T) {
	t.Parallel()
	library := jigtest.ProfileLibrary(t)
	f := checking(t, "own", map[string]string{
		libraryInTree:                   string(library),
		".ai/profiles/own/profile.yaml": "name: own\nscope: [changed]\nchecks: [check]\n",
		".ai/profiles/own/verify.sh": `
			set -u
			. "$(dirname "$0")/../../scripts/lib/profile.sh"
			jp_begin own
			jp_covered check "check" && jp_end
			jp_run "check" "" test -n "$JIG_LIB"
			jp_skip "other" "scope: nothing of it"
			jp_end
		`,
	}, "")
	verdict(t, f, "own: check: pass\nown: other: skip (scope: nothing of it)\n", "passed")
}

// An open project's checks reach the ports of this machine but Reel's. The agent and the scripts of
// the project reach none, whatever the project says of its checks.
func TestOnlyTheChecksReachTheLoopback(t *testing.T) {
	t.Parallel()
	serving := func() (string, int) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Skip("this machine lets nobody listen, so nothing would be proved")
		}
		t.Cleanup(func() { listener.Close() })
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		n, _ := strconv.Atoi(port)
		return port, n
	}
	other, _ := serving()
	page, pageNumber := serving()
	connect := func(port string) string { return "/usr/bin/nc -z -G 2 -w 2 127.0.0.1 " + port + " >/dev/null 2>&1" }
	listen := `/usr/bin/perl -MIO::Socket::IP -e 'IO::Socket::IP->new(LocalHost=>"127.0.0.1",LocalPort=>0,Listen=>1) or exit 1' 2>/dev/null`
	for access, c := range map[string]struct{ check, checks string }{
		"open":   {connect(other) + " && " + listen + " && ! " + connect(page), "passed"},
		"closed": {"! " + connect(other) + " && ! " + listen + " && ! " + connect(page), "passed"},
	} {
		t.Run(access, func(t *testing.T) {
			t.Parallel()
			shut := "if " + connect(other) + " || " + listen + "; then echo reached; exit 1; fi\n"
			f := checking(t, "own", map[string]string{
				".ai/profiles/own/verify.sh": c.check + ` || { echo "own: loopback: fail"; exit 1; }` + "\necho 'own: loopback: pass'\n",
				"gate.sh":                    shut,
			}, shut)
			f.runtime.OwnPorts = func() []int { return []int{pageNumber} }
			f.request.Checks.Access = access
			f.request.Hooks = &executors.Hooks{Gate: "ready", Paths: []string{"gate.sh"}, All: []string{"gate.sh"}}
			f.request.Inputs = append(f.request.Inputs, executors.Input{Kind: artifacts.Change, Content: changedTree(t, f, nil)})
			verdict(t, f, "hooks.ready: gate.sh: pass", c.checks)
		})
	}
}

// The chain to the question before a merge begins here: what the real sandbox refuses a check is
// written as left to CI, under the names the engine reads back from the document.
func TestWhatTheSandboxRefusesACheckIsLeftToCI(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", map[string]string{".ai/profiles/own/verify.sh": `
		/usr/bin/perl -MIO::Socket::IP -e 'IO::Socket::IP->new(LocalHost=>"127.0.0.1",LocalPort=>0,Listen=>1) or die "listen: $!\n"' ||
			{ echo 'own: loopback: fail'; exit 1; }
		echo 'own: loopback: pass'
	`}, "")
	f.request.Checks.Access, f.request.Checks.ToCI = "closed", true
	res := verdict(t, f, "left to CI", "none")
	if got := artifacts.LeftToCI(res.Artifact); !slices.Equal(got, []string{"own: loopback"}) {
		t.Errorf("read back %q:\n%s", got, res.Artifact)
	}
}
