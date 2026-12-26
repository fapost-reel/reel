package turn

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// asked are the versions of Go and Node that Reel's own files ask for, read from them so that no test
// repeats a number.
func asked(t *testing.T) (goVersion, node string) {
	t.Helper()
	mod, err := os.ReadFile(filepath.Join(root(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^go (\d+\.\d+(?:\.\d+)?)$`).FindSubmatch(mod)
	if line == nil {
		t.Fatal("go.mod has no go line")
	}
	raw, err := os.ReadFile(filepath.Join(root(t), "adapters/delivery/laravel/package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	node, ok := strings.CutPrefix(manifest.Engines.Node, ">=")
	if !ok {
		t.Fatalf("engines.node is %q", manifest.Engines.Node)
	}
	return string(line[1]), node
}

// present are programs that stand for all a build needs, each a line of sh. Every test stubs
// Xcode's, which /usr/bin has on any Mac.
func present(goVersion, node string) map[string]string {
	return map[string]string{
		"go": "echo 'go version go" + goVersion + " darwin/arm64'", "node": "echo v" + node, "npm": "echo 11.0.0",
		"xcode-select": "echo /Library/Developer/CommandLineTools", "xcrun": "echo /usr/bin/$2",
	}
}

// buildTools runs the script of the tree with only the stubs and the system's own programs on PATH.
func buildTools(t *testing.T, tree string, programs map[string]string) outcome {
	t.Helper()
	bin := t.TempDir()
	for name, body := range programs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return do(t, command(t, tree, world(t.TempDir(), "PATH="+bin+":/usr/bin:/bin"), filepath.Join(tree, "scripts", "build-tools")))
}

// named fails unless the script stopped with one line for each gap that holds all the words given for it.
func named(t *testing.T, got outcome, gaps ...[]string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(got.err), "\n")
	if got.code != 1 || got.out != "" || len(lines) != len(gaps) {
		t.Fatalf("%d %q %q", got.code, got.out, got.err)
	}
	for i, words := range gaps {
		for _, w := range words {
			if !strings.Contains(lines[i], w) {
				t.Errorf("%q does not say %q", lines[i], w)
			}
		}
	}
}

func TestBuildToolsNamesWhatABuildLacks(t *testing.T) {
	goVersion, node := asked(t)
	with := func(change map[string]string) outcome {
		programs := present(goVersion, node)
		for name, body := range change {
			if programs[name] = body; body == "" {
				delete(programs, name)
			}
		}
		return buildTools(t, root(t), programs)
	}
	for name, change := range map[string]map[string]string{"all there": nil, "fetches its toolchain": {"go": "echo 'go: downloading go9.0.0 (darwin/arm64)' >&2; echo 'go version go9.0.0 darwin/arm64'"}, "newer": {"node": "echo v999.0.0", "go": "echo 'go version go9.0 darwin/arm64'"}} {
		if got := with(change); got.code != 0 || got.out != "" || got.err != "" {
			t.Errorf("%s: %d %q %q", name, got.code, got.out, got.err)
		}
	}
	nodeFile := "adapters/delivery/laravel/package.json"
	named(t, with(map[string]string{"node": "", "npm": ""}), []string{"Node " + node, "none is found", nodeFile, "brew install node"})
	named(t, with(map[string]string{"node": "echo v1.99.99"}), []string{"Node " + node, "1.99.99", nodeFile, "brew install node"})
	named(t, with(map[string]string{"node": "echo dyld: no >&2; exit 134"}), []string{"Node " + node, "dyld: no", "brew install node"})
	named(t, with(map[string]string{"npm": ""}), []string{"npm", "brew install node"})
	named(t, with(map[string]string{"go": "echo 'go version go1.20 darwin/arm64'"}), []string{"Go " + goVersion, "1.20", "go.mod", "brew install go"})
	named(t, with(map[string]string{"go": "echo 'go: downloading go9.0.0 (darwin/arm64)' >&2; echo 'go version go1.20.1 darwin/arm64'"}), []string{"Go " + goVersion, "1.20.1 is found"})
	named(t, with(map[string]string{"go": ""}), []string{"Go " + goVersion, "none is found", "brew install go"})
	named(t, with(map[string]string{"go": "echo 'go: no toolchain' >&2; exit 1"}), []string{"Go " + goVersion, "go: no toolchain"})
	named(t, with(map[string]string{"xcode-select": "exit 2"}), []string{"Xcode", "xcode-select --install"})
	named(t, with(map[string]string{"xcrun": "[ $2 != swiftc ] || { echo 'You have not agreed to the license.' >&2; echo more >&2; exit 69; }"}),
		[]string{"swiftc", "You have not agreed to the license.", "xcode-select --install"})
	named(t, with(map[string]string{"xcrun": "[ $2 != iconutil ] || { echo 'unable to find utility' >&2; exit 72; }"}),
		[]string{"iconutil", "unable to find utility"})
	// Everything that is missing is said at once.
	named(t, with(map[string]string{"go": "", "node": "", "npm": "", "xcode-select": "exit 2"}),
		[]string{"Go " + goVersion}, []string{"Node " + node}, []string{"Xcode"})
}

// The script reads the two files itself. What it cannot read it says, and never takes for met.
func TestBuildToolsReadsTheVersionsOrSaysThatItCannot(t *testing.T) {
	script, err := os.ReadFile(filepath.Join(root(t), "scripts", "build-tools"))
	if err != nil {
		t.Fatal(err)
	}
	const mod = "module m\n\ngo 1.27\n\ntoolchain go1.99.0\n"
	for name, c := range map[string]struct {
		mod, manifest, node string
		says                []string
	}{
		"numbers, not letters": {mod, `{"engines": {"node": ">=24.15.0"}}`, "24.9.0", []string{"24.15.0", "24.9.0"}},
		"the very version":     {mod, "{\n  \"engines\": {\n    \"node\": \">=24.15.0\"\n  }\n}", "24.15.0", nil},
		"another shape":        {mod, `{"engines": {"node": "^24.15.0"}}`, "24.15.0", []string{"engines.node", "^24.15.0", ">=X.Y.Z"}},
		"a second range":       {mod, `{"engines": {"node": ">=24.15.0 <26"}}`, "24.15.0", []string{"engines.node", ">=X.Y.Z"}},
		"no engines":           {mod, `{"name": "x", "devDependencies": {"node": ">=1.0.0"}}`, "24.15.0", []string{"engines.node"}},
		"engines with no node": {mod, `{"engines": {"npm": ">=1.0.0"}, "dependencies": {"node": ">=1.0.0"}}`, "24.15.0", []string{"engines.node"}},
		"go.mod with no go":    {"module m\n", `{"engines": {"node": ">=24.15.0"}}`, "24.15.0", []string{"go.mod"}},
		"a Go of two numbers":  {mod, `{"engines": {"node": ">=1.0.0"}}`, "1.0.0", nil},
	} {
		t.Run(name, func(t *testing.T) {
			tree := t.TempDir()
			for path, content := range map[string]string{"scripts/build-tools": string(script), "go.mod": c.mod, "adapters/delivery/laravel/package.json": c.manifest} {
				path = filepath.Join(tree, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			got := buildTools(t, tree, present("1.27.0", c.node))
			if c.says != nil {
				named(t, got, c.says)
			} else if got.code != 0 || got.err != "" {
				t.Errorf("%d %q", got.code, got.err)
			}
		})
	}
}

// A build asks for its tools before anything else of it begins.
func TestMakeAsksForTheBuildToolsFirst(t *testing.T) {
	for _, target := range []string{"build", "next", "stable"} {
		got := do(t, command(t, root(t), world(t.TempDir()), "make", "-n", target))
		first, _, _ := strings.Cut(got.out, "\n")
		if got.code != 0 || first != "scripts/build-tools" {
			t.Errorf("%s: %d, first %q, %q", target, got.code, first, got.err)
		}
	}
}
