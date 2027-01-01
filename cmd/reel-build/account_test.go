package main

// Which account of gh a build asks GitHub as. Git and make's folder are real, gh is a script and
// GitHub a server of the test: nothing here reaches the machine's gh or another host.

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/domain/builds"
)

// githubs is the address of origin as the commands are told it; the clone is of the test's own.
const githubs = "https://github.com/o/r.git"

// Tokens of no kind that artifacts.Redact knows: only holding them back keeps them out. gh has
// activeLogin active.
const (
	activeLogin, activeToken = "active-one", "tok-HERON-of-the-active-account"
	namedLogin, namedToken   = "named-one", "tok-LANTERN-of-the-named-account"
)

const bothAccounts = `{"login":"` + activeLogin + `","active":true},{"login":"` + namedLogin + `","active":false}`

// fakeGH is a gh with these accounts. It answers without --user as the real one does, with the
// active account's token, and has none for a login it does not know. seen is all it was told.
func fakeGH(t *testing.T, accounts string) (program string, seen func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	program = filepath.Join(dir, "gh")
	script := "#!/bin/sh\n" +
		"{ echo \"args: $*\"; /usr/bin/env; } >> '" + log + "'\n" +
		"case \"$2\" in\n" +
		"token) case \"$6\" in\n" +
		"  " + namedLogin + ") echo " + namedToken + " ;;\n" +
		"  " + activeLogin + "|'') echo " + activeToken + " ;;\n" +
		"  *) echo 'no oauth token found' >&2; exit 1 ;;\n" +
		"  esac ;;\n" +
		`status) echo '{"hosts":{"github.com":[` + accounts + `]}}' ;;` + "\n" +
		"esac\n"
	// No other test may fork meanwhile: its child would hold the file open for writing, and Linux
	// refuses to run such a file.
	syscall.ForkLock.RLock()
	err := os.WriteFile(program, []byte(script), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	return program, func() string {
		b, _ := os.ReadFile(log)
		return string(b)
	}
}

// asking is an origin whose address is GitHub's, with a gh and an API of the test.
type asking struct {
	*origin
	address string
	forge   *github.Forge
	gh      func() string
	// refuses has the API refuse, quoting what it was sent.
	refuses bool

	mu sync.Mutex
	// authorization and paths are what the API was sent.
	authorization, paths []string
	// commands are the programs that were run, with their arguments, cloned those of the clone.
	commands, cloned []string
}

func newAsking(t *testing.T, accounts string) *asking {
	t.Helper()
	a := &asking{origin: newOrigin(t), address: githubs}
	// Each case names the account it means to, where it names one.
	a.git("config", "--unset", "reel.account")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.authorization = append(a.authorization, r.Header.Get("Authorization"))
		a.paths = append(a.paths, r.URL.Path)
		if a.refuses {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"message":"bad credentials `+r.Header.Get("Authorization")+`"}`)
			return
		}
		ref, _ := strings.CutPrefix(r.URL.Path, "/repos/o/r/commits/")
		ref, _ = strings.CutSuffix(ref, "/check-runs")
		io.WriteString(w, `{"check_runs":[`+checkRun(1, ref, "completed", "success")+`]}`)
	}))
	t.Cleanup(server.Close)
	program, seen := fakeGH(t, accounts)
	a.forge, a.gh = &github.Forge{BaseURL: server.URL, GH: program}, seen
	return a
}

func (a *asking) run(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	a.commands = append(a.commands, name+" "+strings.Join(args, " "))
	switch {
	case filepath.Base(name) == "jig" || filepath.Base(name) == "gh":
		return nil, errors.New("there is no " + name)
	case name == "git" && slices.Equal(args, []string{"remote", "get-url", "origin"}):
		return []byte(a.address + "\n"), nil
	case name == "git" && args[0] == "clone":
		a.cloned = slices.Clone(args)
		i := slices.Index(args, a.address)
		if i < 0 {
			return nil, errors.New("the test clones nothing else")
		}
		args = slices.Clone(args)
		args[i] = a.bare
		return command(ctx, dir, out, name, args...)
	}
	return a.origin.run(ctx, dir, out, name, args...)
}

func (a *asking) make(data, kind string) error {
	a.said.Reset()
	return run(context.Background(), []string{kind, "--data", data},
		maker{repo: a.repo, run: a.run, out: &a.said, forge: a.forge})
}

// built reports whether a clone or a build was begun.
func (a *asking) built() bool {
	return slices.ContainsFunc(a.commands, func(c string) bool {
		return strings.HasPrefix(c, "git clone ") || strings.HasPrefix(c, "make ")
	})
}

// keeps fails the test where a token got out: into what was said, an error, the arguments of a
// program, what gh was given or a file of the build or the repository.
func (a *asking) keeps(data string, err error) {
	a.t.Helper()
	places := map[string]string{"the output": a.said.String(), "the arguments": strings.Join(a.commands, "\n"), "gh": a.gh()}
	if err != nil {
		places["the error"] = err.Error()
	}
	for _, dir := range []string{data, a.repo} {
		if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			places[path] = string(b)
			return err
		}); err != nil {
			a.t.Fatal(err)
		}
	}
	for where, what := range places {
		if strings.Contains(what, namedToken) || strings.Contains(what, activeToken) {
			a.t.Errorf("a token is in %s", where)
		}
	}
	if strings.Contains(a.gh(), "switch") {
		a.t.Errorf("gh was told to switch:\n%s", a.gh())
	}
}

// filled is what git is given for GitHub with the settings of the clone.
func (a *asking) filled() string {
	a.t.Helper()
	var args []string
	for i, arg := range a.cloned {
		if arg == "-c" && i+1 < len(a.cloned) {
			args = append(args, "-c", a.cloned[i+1])
		}
	}
	home := a.t.TempDir()
	c := exec.Command("git", append(args, "credential", "fill")...)
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "GH_TOKEN=persons-own-token"}
	c.Dir = home
	c.Stdin = strings.NewReader("url=" + githubs + "\n\n")
	said, err := c.Output()
	if err != nil {
		a.t.Error("git credential fill:", err)
	}
	return string(said)
}

// A repository without .ai/scripts/jig, and an account that is named and not the active one: GitHub
// is asked and cloned from as that one.
func TestStableAsksAsTheNamedAccount(t *testing.T) {
	a := newAsking(t, bothAccounts)
	release := a.release("0.1.0")
	a.git("config", "reel.account", namedLogin)
	data := t.TempDir()
	err := a.make(data, "stable")
	if err != nil {
		t.Fatal(err, a.said.String())
	}
	a.keeps(data, err)
	if s, ok, err := (local.Folder{Data: data}).Load(); !ok || err != nil || s.Current != release {
		t.Fatal(s, ok, err)
	}
	if slices.ContainsFunc(a.commands, func(c string) bool { return strings.Contains(c, "jig") }) {
		t.Error("Jig was run:", a.commands)
	}
	if want := []string{"/repos/o/r/commits/main/check-runs", "/repos/o/r/commits/" + release + "/check-runs"}; !slices.Equal(a.paths, want) {
		t.Errorf("GitHub was asked %q", a.paths)
	}
	if want := []string{"Bearer " + namedToken, "Bearer " + namedToken}; !slices.Equal(a.authorization, want) {
		t.Error("GitHub was asked with another token than the named account's")
	}
	if !slices.Contains(a.cloned, githubs) || slices.Contains(a.cloned, "--depth") {
		t.Error("the clone of stable:", a.cloned)
	}
	if filled := a.filled(); !strings.Contains(filled, "username="+namedLogin+"\n") || !strings.Contains(filled, "password="+namedToken+"\n") {
		t.Error("git is not given the named account's token")
	}
	if strings.Contains(a.gh(), "--user "+activeLogin) {
		t.Errorf("the active account was asked for:\n%s", a.gh())
	}
}

func TestTheOnlyAccountIsTaken(t *testing.T) {
	a := newAsking(t, `{"login":"`+namedLogin+`","active":false}`)
	a.release("0.1.0")
	data := t.TempDir()
	err := a.make(data, "stable")
	if err != nil {
		t.Fatal(err, a.said.String())
	}
	a.keeps(data, err)
	if !strings.Contains(a.gh(), "args: auth token --hostname github.com --user "+namedLogin+"\n") || !slices.Contains(a.authorization, "Bearer "+namedToken) {
		t.Errorf("gh was told:\n%s", a.gh())
	}
}

// Where GitHub cannot be asked, stable says why at once: nothing is cloned, built or written.
func TestStableIsRefusedBeforeItBuilds(t *testing.T) {
	for name, c := range map[string]struct {
		accounts, named, address string
		refuses                  bool
		why                      []string
	}{
		"several accounts and none named": {accounts: bothAccounts, why: []string{activeLogin, namedLogin, "git config reel.account "}},
		"no account":                      {why: []string{"gh auth login"}},
		"the named account has no token":  {accounts: bothAccounts, named: "nobody", why: []string{"nobody", "gh auth login"}},
		"GitHub refuses the token":        {accounts: bothAccounts, named: namedLogin, refuses: true, why: []string{namedLogin, "[redacted]"}},
		"origin is not on GitHub":         {accounts: bothAccounts, named: namedLogin, address: "https://user:hunter2@example.invalid/o/r.git", why: []string{"GitHub"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAsking(t, c.accounts)
			a.release("0.1.0")
			if c.named != "" {
				a.git("config", "reel.account", c.named)
			}
			if c.address != "" {
				a.address = c.address
			}
			a.refuses = c.refuses
			data := t.TempDir()
			err := a.make(data, "stable")
			if err == nil {
				t.Fatal("it was not refused:", a.said.String())
			}
			a.keeps(data, err)
			for _, why := range c.why {
				if !strings.Contains(err.Error(), why) {
					t.Errorf("%q is not in: %v", why, err)
				}
			}
			if strings.Contains(err.Error(), "hunter2") || strings.Contains(a.said.String(), "hunter2") {
				t.Error("the password of origin is said")
			}
			if a.built() {
				t.Error("begun:", a.commands)
			}
			empty(t, data)
		})
	}
}

// Next only lacks the answer of the check: it is placed, and says why GitHub is not known.
func TestNextGoesOnWhereGitHubCannotBeAsked(t *testing.T) {
	for name, c := range map[string]struct {
		named, address string
		refuses        bool
		why            []string
	}{
		"several accounts and none named": {why: []string{activeLogin, namedLogin, "git config reel.account "}},
		"GitHub refuses the token":        {named: namedLogin, refuses: true, why: []string{"[redacted]"}},
		"origin is not on GitHub":         {named: namedLogin, address: "https://user:hunter2@example.invalid/o/r.git"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAsking(t, bothAccounts)
			tip := a.release("0.1.0")
			if c.named != "" {
				a.git("config", "reel.account", c.named)
			}
			if c.address != "" {
				a.address = c.address
			}
			a.refuses = c.refuses
			data := t.TempDir()
			err := a.make(data, "next")
			if err != nil {
				t.Fatal(err)
			}
			a.keeps(data, err)
			if b, err := (local.Folder{Data: data}).Read(tip); err != nil || b.GitHub != builds.Unknown {
				t.Fatalf("%+v %v", b, err)
			}
			for _, why := range append(c.why, "GitHub cannot be asked: ") {
				if !strings.Contains(a.said.String(), why) {
					t.Errorf("%q is not in: %s", why, a.said.String())
				}
			}
			if strings.Contains(a.said.String(), "hunter2") {
				t.Error("the password of origin is said")
			}
		})
	}
}
