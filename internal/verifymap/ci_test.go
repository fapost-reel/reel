package verifymap

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/domain/jigformat/jigtest"
	"github.com/fapost-reel/reel/internal/prepared"
)

// inCI are the checks of the profiles as the job "checks" runs them, by the label of each check, in the
// order of the steps. CI calls no profile, so this table holds the two together.
var inCI = []struct{ label, run, dir string }{
	{"go: static (go vet)", "go vet ./...", ""},
	{"go: tests (go test)", "go test ./...", ""},
	{"interface: types (vue-tsc)", "npm run types", laravel},
	{"interface: tests (vitest)", "npm run test", laravel},
	{"interface: build (vite)", "npm run build", laravel},
}

// A narrowed run on a Mac leaves the packages that depend on the change to CI. That holds only while CI
// runs everything, and `go vet` here still reads the whole code.
func TestCIRunsWhatANarrowedCheckLeaves(t *testing.T) {
	// Jig and bash open some of these themselves, and Go keeps a passed test until a file it read has
	// changed.
	read := map[string]string{}
	for _, file := range []string{".github/workflows/checks.yml", ".ai/config.yaml", mapFile,
		".ai/profiles/go/profile.yaml", ".ai/profiles/reel-go/profile.yaml",
		".ai/profiles/interface/profile.yaml", ".ai/profiles/interface/verify.sh", ".ai/profiles/interface/lib.sh"} {
		content, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		read[file] = string(content)
	}

	// The steps are compared whole and the keys of the job are listed, so what narrows a check or hides its
	// failure is refused, whatever its name. Only the versions of the actions are free.
	t.Run("the workflow runs every check and narrows nothing", func(t *testing.T) {
		var w map[string]any
		if err := yaml.Unmarshal([]byte(read[".github/workflows/checks.yml"]), &w); err != nil {
			t.Fatal(err)
		}
		triggers := map[string]any{"pull_request": nil, "push": map[string]any{"branches": []any{"main"}}}
		if !reflect.DeepEqual(w["on"], triggers) {
			t.Errorf("checks.yml runs on %v, and is to run on %v", w["on"], triggers)
		}
		jobs, _ := w["jobs"].(map[string]any)
		job, _ := jobs["checks"].(map[string]any)
		if job == nil {
			t.Fatal("checks.yml has no job checks")
		}
		// Any other key can change what reports as "checks", which main asks for, where and with what a step
		// runs, or whether its failure counts.
		if keys, known := slices.Sorted(maps.Keys(job)), []string{"runs-on", "steps", "timeout-minutes"}; !slices.Equal(keys, known) {
			t.Errorf("the job checks has the keys %q, and is to have %q", keys, known)
		}
		for _, key := range []string{"env", "defaults"} {
			if v, ok := w[key]; ok {
				t.Errorf("checks.yml has %s: %v", key, v)
			}
		}

		want := []any{
			// The check of the documentation compares a pull request's merge with its first parent.
			map[string]any{"uses": "actions/checkout", "with": map[string]any{"fetch-depth": 2}},
			map[string]any{"uses": "actions/setup-node", "with": map[string]any{"node-version": 24}},
			map[string]any{"uses": "actions/setup-go", "with": map[string]any{"go-version-file": "go.mod"}},
			map[string]any{"run": "npm ci", "working-directory": laravel},
		}
		for i, check := range inCI {
			step := map[string]any{"run": check.run}
			if check.dir != "" {
				step["working-directory"] = check.dir
			}
			// A failed check does not keep the ones after it from running.
			if i > 0 {
				step["if"] = "${{ !cancelled() }}"
			}
			want = append(want, step)
		}
		got, _ := job["steps"].([]any)
		for _, step := range got {
			if s, _ := step.(map[string]any); s["uses"] != nil {
				name, _ := s["uses"].(string)
				s["uses"], _, _ = strings.Cut(name, "@")
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("the steps of the job checks are\n%v\nand are to be\n%v", got, want)
		}
	})

	t.Run("the Go checks are of every package", func(t *testing.T) {
		lines := strings.Split(read[".ai/profiles/go/profile.yaml"], "\n")
		for _, want := range []string{"checks.static.full: vet ./...", "checks.tests.full: test ./..."} {
			if !slices.Contains(lines, want) {
				t.Errorf(".ai/profiles/go/profile.yaml has no line %q", want)
			}
		}
	})

	t.Run("vet reads the whole code", func(t *testing.T) {
		const want = "checks.static.narrowed: vet {selection} ./..."
		if !slices.Contains(strings.Split(read[".ai/profiles/reel-go/profile.yaml"], "\n"), want) {
			t.Errorf(".ai/profiles/reel-go/profile.yaml has no line %q", want)
		}
	})

	// The plan is asked of Jig itself, of this repository's profiles: no check is started. Jig refuses
	// where it is not installed, so it is asked in a copy of the repository it is installed in.
	project := withJig(t)
	plan := func(t *testing.T, ci bool, args ...string) []string {
		t.Helper()
		jig := jigtest.Launcher(t)
		if _, err := exec.LookPath("node"); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatal(err)
			}
			t.Skip("Jig needs node")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, jig, append([]string{"verify", "--explain"}, args...)...)
		cmd.Dir, cmd.WaitDelay = project, 10*time.Second
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
			return strings.HasPrefix(v, "JIG_") || strings.HasPrefix(v, "CI=")
		})
		if ci {
			cmd.Env = append(cmd.Env, "CI=true")
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	}

	t.Run("every check of the profiles has a command in CI", func(t *testing.T) {
		line := regexp.MustCompile(`^PLAN (.+?): (full|filtered|skip|conditional) \(`)
		got := plan(t, true)
		var full, want []string
		for _, l := range got {
			switch m := line.FindStringSubmatch(l); {
			case m == nil:
				if strings.HasPrefix(l, "PLAN ") {
					t.Errorf("%q: not a line of a plan this test knows", l)
				}
			case m[2] == "full":
				full = append(full, m[1])
			// The fallback profile has nothing to run.
			case m[1] != "generic: repository":
				t.Errorf("%q: a full run is to run it", l)
			}
		}
		for _, check := range inCI {
			want = append(want, check.label)
		}
		slices.Sort(full)
		slices.Sort(want)
		if !slices.Equal(full, want) {
			t.Errorf("the plan is\n%s\nits full checks are %q, and CI runs %q", strings.Join(got, "\n"), full, want)
		}
	})

	t.Run("a Mac runs what changed", func(t *testing.T) {
		if got := plan(t, false); !strings.HasPrefix(got[0], "verify: scope changed") {
			t.Errorf("without CI the plan is\n%s\nand is to be of the change alone", strings.Join(got, "\n"))
		}
	})

	t.Run("a package runs its own tests", func(t *testing.T) {
		got := plan(t, false, "--files", "domain/notices/ports.go")
		var packages []string
		for _, line := range got {
			if strings.HasPrefix(line, "PLAN go: tests (go test): ") {
				_, list, _ := strings.Cut(line, "changed packages: ")
				list, _, _ = strings.Cut(list, ";")
				packages = slices.Sorted(slices.Values(strings.Split(list, ",")))
			}
		}
		if want := []string{"./domain/notices/", "./" + self + "/"}; !slices.Equal(packages, want) {
			t.Errorf("the plan is\n%s\nand its tests are to be of %q alone", strings.Join(got, "\n"), want)
		}
	})
}

// withJig is a copy of the files of this repository as they stand, with the Jig of jigtest installed
// and committed. The profiles of checks are this repository's where it has its own. The test takes over 5 s,
// most of it here: every file of the repository is copied and committed once.
func withJig(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	project := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		// Nothing of a caller's GIT_DIR or GIT_INDEX_FILE, which would have git act on another repository.
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(out)
	}
	var names []string
	for name := range strings.SplitSeq(git(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"), "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	copyFile := func(name string) {
		t.Helper()
		from, to := filepath.Join(root, name), filepath.Join(project, name)
		info, err := os.Stat(from)
		// A file that is taken out and not yet committed is not there.
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err == nil {
			var content []byte
			if content, err = os.ReadFile(from); err == nil {
				err = errors.Join(os.MkdirAll(filepath.Dir(to), 0o755), os.WriteFile(to, content, info.Mode().Perm()))
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		copyFile(name)
	}
	jigtest.Install(t, project)
	for _, name := range names {
		if strings.HasPrefix(name, ".ai/profiles/") {
			copyFile(name)
		}
	}
	git(project, "init", "-q", "-b", "main")
	// Else git packs so many new files in the background, while the test removes the folder.
	if err := prepared.Quiet(filepath.Join(project, ".git")); err != nil {
		t.Fatal(err)
	}
	git(project, "add", "-A")
	git(project, "commit", "-q", "--no-verify", "-m", "the repository with Jig")
	return project
}
