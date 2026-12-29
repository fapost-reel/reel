package verifymap

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The plan of the interface's checks, asked of the profile itself: neither npm nor vitest is started.
func TestTheInterfaceRunsTheTestsTheChangeReaches(t *testing.T) {
	const script = ".ai/profiles/interface/verify.sh"
	// bash opens these itself, and Go keeps a passed test until a file it read has changed.
	for _, file := range []string{script, ".ai/scripts/lib/profile.sh"} {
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
