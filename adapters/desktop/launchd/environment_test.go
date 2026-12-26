package launchd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestThePathHoldsTheFoldersThatStay(t *testing.T) {
	root := t.TempDir()
	dir := func(name string) string {
		d := filepath.Join(root, name)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	home, tools, node, temp := dir("home"), dir("tools"), dir("node/bin"), dir("temp")
	under := dir("temp/go-build/bin")
	link := filepath.Join(root, "by-link")
	if err := os.Symlink(under, link); err != nil {
		t.Fatal(err)
	}
	path := tools + ":relative/bin::" + under + ":" + link + ":" + filepath.Join(root, "gone") + ":" + node + ":" + tools + ":/usr/bin"
	env, _ := Environment(vars{"PATH": path}.get, home, []string{temp})
	want := []string{tools, node, "/usr/bin", filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin", "/bin", "/usr/sbin", "/sbin"}
	if got := filepath.SplitList(env["PATH"]); !slices.Equal(got, want) {
		t.Fatalf("the PATH is %q, want %q", got, want)
	}
}

type vars map[string]string

func (v vars) get(name string) string { return v[name] }

func TestOnlyWhatIsNamedGoesAlong(t *testing.T) {
	given := vars{
		"PATH": "/usr/bin", "LANG": "en_US.UTF-8",
		"GH_CONFIG_DIR": "/Users/ada/gh", "GLAB_CONFIG_DIR": "relative", "XDG_CONFIG_HOME": "/Users/ada/.config",
		"HTTPS_PROXY": "http://proxy:3128", "HTTP_PROXY": "http://ada:hunter2@proxy:3128", "https_proxy": "http://ada@proxy", "NO_PROXY": "localhost",
		"GH_TOKEN": "secret", "ANTHROPIC_API_KEY": "secret", "HOME": "/Users/ada", "SSH_AUTH_SOCK": "/tmp/agent",
	}
	env, left := Environment(given.get, "/Users/ada", nil)
	delete(env, "PATH")
	want := map[string]string{"LANG": "en_US.UTF-8", "GH_CONFIG_DIR": "/Users/ada/gh", "XDG_CONFIG_HOME": "/Users/ada/.config",
		"HTTPS_PROXY": "http://proxy:3128", "NO_PROXY": "localhost"}
	if len(env) != len(want) {
		t.Fatalf("the environment is %q", env)
	}
	for name, value := range want {
		if env[name] != value {
			t.Fatalf("%s is %q", name, env[name])
		}
	}
	if !slices.Equal(left, []string{"HTTP_PROXY", "https_proxy"}) {
		t.Fatalf("left out is %q", left)
	}
}

func TestMissingNamesTheToolsThatAreNotThere(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for path, mode := range map[string]os.FileMode{filepath.Join(a, "claude"): 0o700, filepath.Join(b, "gh"): 0o700, filepath.Join(a, "git"): 0o600} {
		if err := os.WriteFile(path, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(a, "glab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := Missing(a + ":" + b); !slices.Equal(got, []string{"git", "glab"}) {
		t.Fatalf("missing are %q", got)
	}
}
