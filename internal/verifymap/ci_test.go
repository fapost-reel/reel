package verifymap

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A narrowed run on a Mac leaves the packages that depend on the change to CI. That holds only while CI
// runs everything, and `go vet` here still reads the whole code.
func TestCIRunsWhatANarrowedCheckLeaves(t *testing.T) {
	// Jig opens these itself, and Go keeps a passed test until a file it read has changed.
	read := map[string]string{}
	for _, file := range []string{".github/workflows/checks.yml", ".ai/config.yaml", mapFile,
		".ai/profiles/reel-go/profile.yaml", ".ai/profiles/interface/verify.sh", ".ai/scripts/jig.mjs"} {
		content, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		read[file] = string(content)
	}

	t.Run("the workflow narrows nothing", func(t *testing.T) {
		var runs []string
		for line := range strings.Lines(read[".github/workflows/checks.yml"]) {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			if strings.Contains(line, "jig verify") {
				runs = append(runs, line)
			}
			if regexp.MustCompile(`\bCI\s*:`).MatchString(line) || strings.Contains(line, "continue-on-error") {
				t.Errorf("checks.yml has %q: CI is to run every check, and fail on each", line)
			}
		}
		if want := []string{"- run: .ai/scripts/jig verify"}; !slices.Equal(runs, want) {
			t.Errorf("checks.yml runs %q, and is to run %q", runs, want)
		}
	})

	t.Run("vet reads the whole code", func(t *testing.T) {
		const want = "checks.static.narrowed: vet {selection} ./..."
		if !slices.Contains(strings.Split(read[".ai/profiles/reel-go/profile.yaml"], "\n"), want) {
			t.Errorf(".ai/profiles/reel-go/profile.yaml has no line %q", want)
		}
	})

	// The plan is asked of Jig itself: no check is started.
	plan := func(t *testing.T, ci bool, args ...string) []string {
		t.Helper()
		if _, err := exec.LookPath("node"); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatal(err)
			}
			t.Skip("Jig needs node")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, ".ai/scripts/jig", append([]string{"verify", "--explain"}, args...)...)
		cmd.Dir, cmd.WaitDelay = root, 10*time.Second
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

	t.Run("CI runs everything", func(t *testing.T) {
		got := plan(t, true)
		for _, check := range []string{"go: static (go vet)", "go: tests (go test)",
			"interface: types (vue-tsc)", "interface: tests (vitest)", "interface: build (vite)"} {
			want := "PLAN " + check + ": full "
			if !slices.ContainsFunc(got, func(line string) bool { return strings.HasPrefix(line, want) }) {
				t.Errorf("the plan in CI is\n%s\nand is to hold %q", strings.Join(got, "\n"), want)
			}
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
