package seatbelt

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// The names of the stand-in, and what a person is told. No name of these exists.
const (
	ownHost  = "api.stand.invalid"
	freeHost = "other.stand.invalid"

	toldCommand   = "a command asked for " + ownHost + ", and only the agent itself reaches it"
	toldUnsure    = "Reel could not tell that the agent itself asked for " + ownHost
	toldUnguarded = "the agent's program is not protected from a debugger, so it does not reach " + ownHost + ": install the official build of Claude Code"
	canary        = "canary-9d41"
	agentsOwnKey  = "the-agents-own-key"
)

// agentSource is the command of these tests: it asks the proxy from its own process, and starts
// others that ask.
const agentSource = `#include <arpa/inet.h>
#include <netinet/in.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>

static int dial(void) {
	const char *proxy = getenv("HTTPS_PROXY");
	if (!proxy) return -1;
	struct sockaddr_in a = {0};
	a.sin_family = AF_INET;
	a.sin_port = htons(atoi(strrchr(proxy, ':') + 1));
	a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
	int s = socket(AF_INET, SOCK_STREAM, 0);
	if (connect(s, (struct sockaddr *)&a, sizeof a)) return -1;
	return s;
}

static void ask(int s, const char *label, const char *host, const char *word) {
	char head[1024], body[1024];
	size_t n = 0;
	dprintf(s, "CONNECT %s:443 HTTP/1.1\r\n\r\n", host);
	while (n < sizeof head - 1 && read(s, head + n, 1) == 1) {
		head[++n] = 0;
		if (strstr(head, "\r\n\r\n")) break;
	}
	head[n] = 0;
	int status = n > 12 ? atoi(head + 9) : 0;
	if (status == 200) {
		dprintf(s, "POST / HTTP/1.1\r\nHost: %s\r\nx-api-key: the-agents-own-key\r\nConnection: close\r\nContent-Length: %zu\r\n\r\n%s",
			host, strlen(word), word);
		while (read(s, body, sizeof body) > 0) {}
	}
	printf("%s %s %d\n", label, host, status);
	fflush(stdout);
}

int main(int argc, char **argv) {
	for (int i = 1; i < argc; i++) {
		if (!strcmp(argv[i], "ask")) {
			int s = dial();
			ask(s, argv[i + 1], argv[i + 2], argv[i + 3]);
			close(s);
			i += 3;
		} else if (!strcmp(argv[i], "share")) {
			// A child holds the socket while it is asked on.
			int s = dial();
			pid_t child = fork();
			if (child == 0) { sleep(30); _exit(0); }
			ask(s, argv[i + 1], argv[i + 2], argv[i + 3]);
			kill(child, SIGKILL);
			waitpid(child, 0, 0);
			close(s);
			i += 3;
		} else if (!strcmp(argv[i], "sh")) {
			pid_t child = fork();
			if (child == 0) { execl("/bin/sh", "sh", "-c", argv[i + 1], (char *)0); _exit(127); }
			waitpid(child, 0, 0);
			i += 1;
		} else if (!strcmp(argv[i], "leave")) {
			// What follows is done by a descendant, once the command has ended.
			pid_t command = getpid();
			if (fork()) return 0;
			for (int n = 0; getppid() == command; n++) {
				if (n > 1000) _exit(1);
				usleep(10000);
			}
			usleep(100000);
		} else if (!strcmp(argv[i], "wait")) {
			for (int n = 0; access(argv[i + 1], F_OK); n++) {
				if (n > 2000) return 1;
				usleep(10000);
			}
			i += 1;
		}
	}
	return 0;
}
`

// The three ways the command is signed: as the official build of an agent is, and two ways a
// debugger gets in.
var signatures = map[string][]string{
	"guarded":    {"-o", "runtime"},
	"plain":      nil,
	"debuggable": {"-o", "runtime", "--entitlements", "allowed.plist"},
}

// buildAgents compiles the command once for a test and signs it each way.
func buildAgents(t *testing.T) string {
	t.Helper()
	if _, err := exec.Command("/usr/bin/xcrun", "--find", "clang").Output(); err != nil {
		t.Skip("no clang")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "agent.c")
	write(t, source, agentSource)
	write(t, filepath.Join(dir, "allowed.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>com.apple.security.get-task-allow</key><true/></dict></plist>`)
	for name, flags := range signatures {
		path := filepath.Join(dir, name)
		if out, err := exec.Command("/usr/bin/xcrun", "clang", "-o", path, source).CombinedOutput(); err != nil {
			t.Fatalf("clang: %v %s", err, out)
		}
		sign := exec.Command("/usr/bin/codesign", slices.Concat([]string{"-f", "-s", "-"}, flags, []string{path})...)
		sign.Dir = dir
		if out, err := sign.CombinedOutput(); err != nil {
			t.Fatalf("codesign: %v %s", err, out)
		}
	}
	return dir
}

// stand is what stands for the hosts: it notes the key and the body of each request.
type stand struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

func newStand(t *testing.T) *stand {
	t.Helper()
	s := &stand{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.seen = append(s.seen, r.Host+" "+r.Header.Get("x-api-key")+" "+string(body))
	}))
	t.Cleanup(s.Close)
	return s
}

// dial leads to the stand-in for its two names and nowhere else.
func (s *stand) dial(_, address string) (net.Conn, error) {
	if address != ownHost+":443" && address != freeHost+":443" {
		return nil, errors.New("no network in a test")
	}
	return net.Dial("tcp", s.Listener.Addr().String())
}

func (s *stand) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

// ran is one command of these tests under way.
type ran struct {
	t       *testing.T
	process workspace.Process
	out     string

	mu      sync.Mutex
	refused []string
}

// startAgent starts the command signed as named, through the real Start.
func startAgent(t *testing.T, box *Sandbox, l workspace.Limits, built, signed string, args ...string) *ran {
	t.Helper()
	program := filepath.Join(l.Tree, "agent-"+signed)
	data, err := os.ReadFile(filepath.Join(built, signed))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(program); err != nil {
		if err := os.WriteFile(program, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	r := &ran{t: t, out: out.Name()}
	r.process, err = box.Start(context.Background(), l, workspace.Command{
		Path: program, Args: args, Env: env(l.State), Stdout: out, Stderr: out,
		Refused: func(host, why string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.refused = append(r.refused, host+": "+why)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// said waits for the command's end and for every line a descendant of it is still to print.
func (r *ran) said(lines ...string) string {
	r.t.Helper()
	if err := r.process.Wait(); err != nil {
		r.t.Fatal(err)
	}
	var said string
	all := func() bool {
		data, _ := os.ReadFile(r.out)
		said = string(data)
		return !slices.ContainsFunc(lines, func(line string) bool { return !strings.Contains(said, line) })
	}
	if !within(20*time.Second, all) {
		r.t.Errorf("want %q in:\n%s", lines, said)
	}
	return said
}

func (r *ran) told(why ...string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var want []string
	for _, w := range why {
		want = append(want, ownHost+": "+w)
	}
	if got := slices.Compact(slices.Sorted(slices.Values(r.refused))); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		r.t.Errorf("told %q, want %q", r.refused, want)
	}
}

// curl asks for a host through the proxy with a key of its own, and without one.
func curl(label, host string) string {
	one := `/usr/bin/curl -s -o /dev/null -m 5 --proxytunnel -x "$HTTPS_PROXY" --data ` + canary + ` `
	return one + `-H 'x-api-key: a-strangers' -w '` + label + ` %{http_connect}\n' http://` + host + `:443/; ` +
		one + `-w '` + label + `-bare %{http_connect}\n' http://` + host + `:443/; true`
}

// own is a box that leads to the stand-in and the limits of one attempt in it.
func own(t *testing.T) (*stand, *Sandbox, workspace.Limits) {
	t.Helper()
	s := newStand(t)
	f := newFixture(t)
	box := newFor(s.dial)
	l := f.limits()
	l.Own = []string{ownHost}
	t.Cleanup(func() {
		if err := box.Stop(context.Background(), l.Attempt); err != nil {
			t.Error(err)
		}
	})
	return s, box, l
}

var fromAgent = ownHost + " " + agentsOwnKey + " hello"

func TestOnlyTheStartedCommandReachesItsOwnHost(t *testing.T) {
	t.Parallel()
	built := buildAgents(t)

	// Its child is refused with a key of its own and without one; the command itself is the control.
	t.Run("a child", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		r := startAgent(t, box, l, built, "guarded", "ask", "agent", ownHost, "hello", "sh", curl("child", ownHost))
		r.said("agent "+ownHost+" 200", "child 403", "child-bare 403")
		if got := s.requests(); !slices.Equal(got, []string{fromAgent}) {
			t.Errorf("the host got %q", got)
		}
		r.told(toldCommand)
	})

	t.Run("a second instance of the program", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		again := `"$PWD/agent-guarded" ask second ` + ownHost + ` ` + canary
		r := startAgent(t, box, l, built, "guarded", "sh", again, "ask", "agent", ownHost, "hello")
		r.said("second "+ownHost+" 403", "agent "+ownHost+" 200")
		if got := s.requests(); !slices.Equal(got, []string{fromAgent}) {
			t.Errorf("the host got %q", got)
		}
		r.told(toldCommand)
	})

	t.Run("a socket a child holds too", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		r := startAgent(t, box, l, built, "guarded", "share", "shared", ownHost, canary, "ask", "agent", ownHost, "hello")
		r.said("shared "+ownHost+" 403", "agent "+ownHost+" 200")
		if got := s.requests(); !slices.Equal(got, []string{fromAgent}) {
			t.Errorf("the host got %q", got)
		}
		r.told(toldUnsure)
	})

	t.Run("a descendant after the command", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		r := startAgent(t, box, l, built, "guarded", "leave", "sh", curl("late", ownHost))
		r.said("late 403", "late-bare 403")
		if got := s.requests(); len(got) != 0 {
			t.Errorf("the host got %q", got)
		}
		r.told(toldCommand)
	})

	for _, signed := range []string{"plain", "debuggable"} {
		t.Run("a program signed "+signed, func(t *testing.T) {
			t.Parallel()
			s, box, l := own(t)
			r := startAgent(t, box, l, built, signed, "ask", "agent", ownHost, "hello", "sh", curl("child", ownHost))
			r.said("agent "+ownHost+" 403", "child 403")
			if got := s.requests(); len(got) != 0 {
				t.Errorf("the host got %q", got)
			}
			// The child is not told of the program, for it does not hold the socket.
			r.told(toldUnguarded, toldCommand)
		})
	}

	t.Run("a host of every process, and one that is both", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		l.Hosts = []string{freeHost, ownHost}
		r := startAgent(t, box, l, built, "guarded", "sh", curl("free", freeHost), "sh", curl("both", ownHost))
		r.said("free 200", "free-bare 200", "both 403", "both-bare 403")
		want := []string{freeHost + ":443  " + canary, freeHost + ":443 a-strangers " + canary}
		if got := slices.Sorted(slices.Values(s.requests())); !slices.Equal(got, want) {
			t.Errorf("the host got %q", got)
		}
		r.told(toldCommand)
	})

	t.Run("two attempts at once", func(t *testing.T) {
		t.Parallel()
		s, box, l := own(t)
		other := l
		g := newFixture(t)
		other.Attempt, other.Tree, other.State = g.limits().Attempt, g.tree, g.state
		t.Cleanup(func() { _ = box.Stop(context.Background(), other.Attempt) })
		// Each waits for the other to be started, so that both proxies are there.
		args := []string{"wait", "go", "ask", "agent", ownHost, "hello", "sh", curl("child", ownHost)}
		one, two := startAgent(t, box, l, built, "guarded", args...), startAgent(t, box, other, built, "guarded", args...)
		write(t, filepath.Join(l.Tree, "go"), "")
		write(t, filepath.Join(other.Tree, "go"), "")
		for _, r := range []*ran{one, two} {
			r.said("agent "+ownHost+" 200", "child 403", "child-bare 403")
			r.told(toldCommand)
		}
		if got := s.requests(); !slices.Equal(got, []string{fromAgent, fromAgent}) {
			t.Errorf("the host got %q", got)
		}
	})

	t.Run("no loopback beside an own host", func(t *testing.T) {
		t.Parallel()
		_, box, l := own(t)
		l.Loopback, l.Closed = true, []int{4747}
		if _, err := box.Run(context.Background(), l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", "true"}}); err == nil {
			t.Error("a command with a proxy reached the loopback")
		}
		if _, err := box.Start(context.Background(), l, workspace.Command{Path: "/bin/sh", Args: []string{"-c", "true"}}); err == nil {
			t.Error("a command with a proxy reached the loopback")
		}
	})
}

// A later process may get the command's pid: the start time tells them apart. The command here is the
// test itself, which holds the dialing end.
func TestTheOwnerIsOneInstance(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ours, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer ours.Close()
	client, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	o := newOwner(os.Getpid(), func() bool { return false })
	// The instance passes, and is told only that a test binary is not hardened.
	if why := o.why(client, ownHost); why != toldUnguarded {
		t.Errorf("the instance itself: %q", why)
	}
	later := *o
	later.sec++
	if why := later.why(client, ownHost); why != toldCommand {
		t.Errorf("another start time: %q", why)
	}
	silent := *o
	silent.known = false
	if why := silent.why(client, ownHost); why != toldUnsure {
		t.Errorf("a start the kernel did not tell: %q", why)
	}
}

func TestHomebrewsDataIsClosedAndItsToolsWork(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	text, _, err := profile(workspace.Limits{Attempt: "order", Tree: f.tree, State: f.state})
	if err != nil {
		t.Fatal(err)
	}
	denied := strings.Index(text, `(subpath "/opt/homebrew/var")`)
	tree := strings.Index(text, `(subpath (param "TREE")) (subpath (param "STATE")))`+"\n; Services")
	if denied < 0 || tree < 0 || denied > tree || !strings.Contains(text, `(subpath "/usr/local/var")`) {
		t.Errorf("the denial does not stand before the allowance of the tree:\n%s", text)
	}

	if _, err := os.Stat("/opt/homebrew/bin/brew"); err != nil {
		t.Skip("no Homebrew")
	}
	if out, err := f.plain(`/bin/ls /opt/homebrew/var`); err != nil {
		t.Fatalf("control: %v %s", err, out)
	}
	if _, err := f.inside(f.limits(), `/bin/ls /opt/homebrew/var`); err == nil {
		t.Error("the data of Homebrew's programs was listed")
	}
	brew := `HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 /opt/homebrew/bin/brew `
	if out, err := f.inside(f.limits(), brew+`--prefix`); err != nil || strings.TrimSpace(out) != "/opt/homebrew" {
		t.Errorf("brew --prefix: %v %q", err, out)
	}
	if out, err := f.inside(f.limits(), brew+`list --formula`); err != nil || strings.TrimSpace(out) == "" {
		t.Errorf("brew list --formula: %v %q", err, out)
	}
}
