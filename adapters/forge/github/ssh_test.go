package github

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeSSH answers `ssh -G` for the person's aliases, and writes down what it was asked and with
// what around it.
func fakeSSH(t *testing.T) (program string, seen func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	program = filepath.Join(dir, "ssh")
	script := "#!/bin/sh\n" +
		"{ echo \"args: $*\"; /usr/bin/env; } >> '" + log + "'\n" +
		"case \"$2\" in\n" +
		"work) printf 'user git\\nhostname github.com\\n' ;;\n" +
		"over443) printf 'hostname SSH.github.com\\nport 443\\n' ;;\n" +
		"elsewhere) printf 'hostname gitlab.com\\n' ;;\n" +
		"lookalike) printf 'hostname github.com.evil.example\\n' ;;\n" +
		"broken) echo 'hostname github.com'; exit 255 ;;\n" +
		"slow) exec sleep 30 ;;\n" +
		"*) echo \"hostname $2\" ;;\n" +
		"esac\n"
	// As fakeGH: no other test may fork while the file is open for writing.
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

func TestParseTakesTheSSHAddressesOfGitHub(t *testing.T) {
	t.Parallel()
	program, _ := fakeSSH(t)
	f := &Forge{SSH: program}
	for _, address := range []string{
		"ssh://git@ssh.github.com/owner/name.git", "ssh://git@ssh.github.com:443/owner/name", "git@ssh.github.com:owner/name.git",
		"work:owner/name.git", "git@work:owner/name", "ada@work:owner/name", "ssh://work/owner/name.git",
		"ssh://git@over443/owner/name", "ssh://ada@work:2222/owner/name",
	} {
		if got, ok, _ := f.Parse(t.Context(), address); !ok || got != repo {
			t.Errorf("%q: %+v %v", address, got, ok)
		}
	}
}

func TestParseAsksSSHOnlyAboutAHostThatCouldBeAnAlias(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		addresses []string
		asked     bool
	}{
		"another host": {[]string{"elsewhere:owner/name", "lookalike:owner/name", "unknown:owner/name", "broken:owner/name", "ssh://elsewhere/owner/name"}, true},
		"not ssh": {[]string{"https://work/owner/name", "https://git@work/owner/name", "http://work/owner/name", "git://work/owner/name",
			"file://work/owner/name", "/srv/work:owner/name", "./work:owner/name", "https://ssh.github.com/owner/name"}, false},
		"no name of a host": {[]string{"-oProxyCommand=x:owner/name", "git@-v:owner/name", "ssh://-v/owner/name", "wo rk:owner/name",
			":owner/name", "git@:owner/name", "ssh:///owner/name", "a;id:owner/name", "$(id):owner/name"}, false},
		"no repository": {[]string{"work:owner", "work:owner/name/extra", "work:owner/..", "ssh://work/owner/name?x=1"}, false},
		"GitHub's own, under its own rules": {[]string{"github.com:owner/name", "other@github.com:owner/name", "ssh://other@github.com/owner/name",
			"other@ssh.github.com:owner/name", "ssh://git@ssh.github.com:22/owner/name", "ssh://git@github.com:443/owner/name"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			program, seen := fakeSSH(t)
			f := &Forge{SSH: program}
			for _, address := range c.addresses {
				if got, ok, _ := f.Parse(t.Context(), address); ok {
					t.Errorf("%q was taken for %+v", address, got)
				}
			}
			if (seen() != "") != c.asked {
				t.Errorf("ssh was asked:\n%s", seen())
			}
		})
	}
}

// ssh reads the person's config, which may run programs: it gets no token.
func TestSSHIsAskedForTheHostAloneWithNoToken(t *testing.T) {
	// Not parallel: it sets variables of the process.
	t.Setenv("GH_TOKEN", "persons-own-token")
	program, seen := fakeSSH(t)
	if _, ok, _ := (&Forge{SSH: program}).Parse(t.Context(), "git@work:owner/name"); !ok {
		t.Fatal("not taken")
	}
	if log := seen(); !strings.Contains(log, "args: -G work\n") || strings.Contains(log, "persons-own-token") {
		t.Errorf("ssh saw:\n%s", log)
	}
}

func TestAnSSHThatDoesNotAnswerGivesNoRepository(t *testing.T) {
	t.Parallel()
	program, _ := fakeSSH(t)
	began := time.Now()
	if got, ok, _ := (&Forge{SSH: program, limit: 200 * time.Millisecond}).Parse(t.Context(), "slow:owner/name"); ok {
		t.Errorf("%+v", got)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Errorf("took %s", took)
	}
}
