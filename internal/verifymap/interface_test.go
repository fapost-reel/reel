package verifymap

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The plan of the interface's checks, asked of the profile itself: neither npm nor vitest is started.
func TestTheInterfaceRunsTheTestsTheChangeReaches(t *testing.T) {
	const script = ".ai/profiles/interface/verify.sh"
	// bash opens these itself, and Go keeps a passed test until a file it read has changed.
	for _, file := range []string{script, ".ai/profiles/interface/lib.sh"} {
		if _, err := os.ReadFile(filepath.Join(root, file)); err != nil {
			t.Fatal(err)
		}
	}
	const (
		types = "PLAN interface: types (vue-tsc): "
		tests = "PLAN interface: tests (vitest): "
		build = "PLAN interface: build (vite): "

		whole    = "full (the whole project)"
		unread   = "skip (no changed file of the interface)"
		leftToCI = "skip (scope: changed paths require the full set, full set left to CI)"
	)
	cases := []struct {
		name        string
		changed     []string // nil is a run that is not narrowed
		check, plan string   // the line of the tests, and the one of types and of build
	}{
		{"a module", []string{laravel + "/resources/js/route.ts"}, "filtered (vitest related: resources/js/route.ts)", whole},
		{"a stylesheet", []string{laravel + "/resources/css/base.css"}, "filtered (vitest related: resources/css/base.css)", whole},
		{"the manifest", []string{laravel + "/package.json"}, leftToCI, whole},
		{"the manifest and a module", []string{laravel + "/package.json", laravel + "/resources/js/route.ts"},
			"filtered (vitest related: resources/js/route.ts, full set left to CI)", whole},
		{"a deleted module", []string{laravel + "/resources/js/gone.ts"}, leftToCI, whole},
		{"a kind of file nothing knows", []string{laravel + "/postcss.config.js"}, leftToCI, whole},
		{"a Go file and a view", []string{laravel + "/forge.go", laravel + "/resources/views/app.html"},
			"skip (no changed file maps to this check)", unread},
		{"a file outside", []string{"domain/nodes/model.go"}, "skip (no changed file maps to this check)", unread},
		{"a run that is not narrowed", nil, "full (full scope)", whole},
	}
	plan := func(t *testing.T, changed []string) []string {
		t.Helper()
		env := slices.DeleteFunc(os.Environ(), func(v string) bool {
			return strings.HasPrefix(v, "JIG_VERIFY_") || strings.HasPrefix(v, "JIG_RUN_EXEC=")
		})
		env = append(env, "JIG_VERIFY_EXPLAIN=1")
		if changed != nil {
			list := filepath.Join(t.TempDir(), "changed")
			if err := os.WriteFile(list, []byte(strings.Join(changed, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			env = append(env, "JIG_VERIFY_SCOPE=changed", "JIG_VERIFY_FILES="+list, "JIG_VERIFY_FULL_RUN=ci")
		}
		cmd := exec.Command("bash", script)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := plan(t, c.changed)
			want := []string{types + c.plan, tests + c.check, build + c.plan}
			if !slices.Equal(got, want) {
				t.Errorf("the plan is\n%s\nand is to be\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
	// vitest does not follow an import with ?raw: the tests that read a fixture are found by its name.
	t.Run("a fixture read as text", func(t *testing.T) {
		got := plan(t, []string{laravel + "/resources/js/release.fixture.json"})
		if len(got) != 3 || !strings.HasPrefix(got[1], tests+"filtered (") ||
			!strings.Contains(got[1], "resources/js/release.fixture.json") || !strings.Contains(got[1], "resources/js/release.test.ts") {
			t.Errorf("the plan is\n%s\nand is to name the fixture and release.test.ts", strings.Join(got, "\n"))
		}
	})
}

// The profile stays when .ai/scripts goes, so it is run, not asked for its plan, in a tree that holds only
// what it may use: its own folder, scripts/in-turn and an npm that says what it was asked. The mode of a
// plan would not do: there the script ends with 0 even when its library is missing.
func TestTheInterfaceRunsWithoutJig(t *testing.T) {
	const (
		prefix = "--prefix " + laravel + " "

		types = prefix + "run types"
		tests = prefix + "run test"
		build = prefix + "run build"
		// What vitest is asked for one changed module.
		related = prefix + "exec -- vitest related --run --passWithNoTests=false --root " + laravel + " resources/js/route.ts"

		unread = "skip (scope: no changed file of the interface)"
	)
	tree := t.TempDir()
	put := func(file, content string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(tree, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(filepath.Join(tree, ".ai/profiles/interface"),
		os.DirFS(filepath.Join(root, ".ai/profiles/interface"))); err != nil {
		t.Fatal(err)
	}
	inTurn, err := os.ReadFile(filepath.Join(root, "scripts/in-turn"))
	if err != nil {
		t.Fatal(err)
	}
	// Written and then run: no test of this one is parallel, so no child holds them open.
	put("scripts/in-turn", string(inTurn), 0o700)
	put("bin/npm", `#!/bin/sh
echo "$*" >>"$NPM_LOG"
case " $* " in *" $NPM_FAILS "*) exit "$NPM_EXIT" ;; esac
`, 0o700)
	put(laravel+"/node_modules/.keep", "", 0o600)
	put(laravel+"/package.json", "{}\n", 0o600)
	put(laravel+"/resources/js/route.ts", "", 0o600)

	cases := []struct {
		name          string
		changed       []string // nil is a run that is not narrowed
		fails         string   // a word of the npm command that ends with exit
		exit, code    int      // what npm ends with then, and the profile
		types, vitest string   // what the lines of the checks say
		build         string
		npm           []string
	}{
		{name: "a full run", types: "pass", vitest: "pass", build: "pass", npm: []string{types, tests, build}},
		{name: "a check fails", fails: "types", exit: 1, code: 1,
			types: "fail", vitest: "pass", build: "pass", npm: []string{types, tests, build}},
		{name: "a check is killed", fails: "build", exit: 137, code: 3,
			types: "pass", vitest: "pass", build: "incomplete (killed by signal 9)", npm: []string{types, tests, build}},
		{name: "a changed module", changed: []string{laravel + "/resources/js/route.ts"},
			types: "pass", vitest: "pass (changed files: 1)", build: "pass", npm: []string{types, related, build}},
		{name: "a test of a changed module fails", changed: []string{laravel + "/resources/js/route.ts"},
			fails: "related", exit: 1, code: 1,
			types: "pass", vitest: "fail (changed files: 1)", build: "pass", npm: []string{types, related, build}},
		{name: "a changed manifest", changed: []string{laravel + "/package.json"},
			types: "pass", vitest: "skip (scope: changed paths require the full set, full set left to CI)",
			build: "pass", npm: []string{types, build}},
		{name: "nothing of the interface", changed: []string{"domain/nodes/model.go"}, code: 2,
			types: unread, vitest: unread, build: unread},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "npm.log")
			env := slices.DeleteFunc(os.Environ(), func(v string) bool {
				return strings.HasPrefix(v, "JIG_VERIFY_") || strings.HasPrefix(v, "JIG_RUN_EXEC=")
			})
			// With CI set scripts/in-turn takes no turn.
			env = append(env, "CI=true", "PATH="+filepath.Join(tree, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
				"NPM_LOG="+log, "NPM_FAILS="+c.fails, "NPM_EXIT="+strconv.Itoa(c.exit))
			if c.changed != nil {
				list := filepath.Join(dir, "changed")
				if err := os.WriteFile(list, []byte(strings.Join(c.changed, "\n")+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				env = append(env, "JIG_VERIFY_SCOPE=changed", "JIG_VERIFY_FILES="+list, "JIG_VERIFY_FULL_RUN=ci")
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bash", ".ai/profiles/interface/verify.sh")
			cmd.Dir, cmd.Env, cmd.WaitDelay = tree, env, 10*time.Second
			var stdout, stderr strings.Builder
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if _, ended := errors.AsType[*exec.ExitError](err); err != nil && !ended {
				t.Fatal(err)
			}
			if code := cmd.ProcessState.ExitCode(); code != c.code {
				t.Errorf("the profile ends with %d, and is to end with %d", code, c.code)
			}
			want := "interface: types (vue-tsc): " + c.types + "\n" +
				"interface: tests (vitest): " + c.vitest + "\n" +
				"interface: build (vite): " + c.build + "\n"
			if stdout.String() != want {
				t.Errorf("the profile says\n%sand is to say\n%s", stdout.String(), want)
			}
			// A function the library lacks is said here alone, and the script goes on.
			if stderr.Len() > 0 {
				t.Errorf("the profile complains:\n%s", stderr.String())
			}
			asked, err := os.ReadFile(log)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			var npm []string
			for line := range strings.Lines(string(asked)) {
				npm = append(npm, strings.TrimSuffix(line, "\n"))
			}
			if !slices.Equal(npm, c.npm) {
				t.Errorf("npm was asked %q, and is to be asked %q", npm, c.npm)
			}
		})
	}
}
