package claudecode

import (
	"path/filepath"
	"strings"
	"testing"
)

// A cover holds by what git has of the tree and the base: one the change adds does not, and the
// check is told nothing.
func TestACoverInTheRealSandbox(t *testing.T) {
	t.Parallel()
	const covers = "name: upper\ncovers: [lower:tests]\n"
	for name, c := range map[string]struct{ base, tree, want, note string }{
		"held":                {base: covers, want: "lower: got: pass (tests=upper)"},
		"added by the change": {base: "name: upper\n", tree: covers, want: "lower: got: pass (none)", note: "profile 'upper' is changed here, so 'lower:tests' runs beside what it covers"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacking(t, map[string]string{
				".ai/profiles/upper/profile.yaml": c.base, ".ai/profiles/upper/verify.sh": `echo "upper: tests: pass"`,
				".ai/profiles/lower/profile.yaml": "name: lower\nchecks: [tests]\nrequires: [ghost]\n",
				".ai/profiles/lower/verify.sh":    `echo "lower: got: pass (${JIG_VERIFY_COVERED-none})"`,
			}, "upper", "lower")
			if c.tree != "" {
				write(t, filepath.Join(f.request.Tree, ".ai", "profiles", "upper", "profile.yaml"), c.tree)
			}
			f.request.Checks.Covers = true
			res := verdict(t, f, c.want, "passed")
			for _, note := range []string{c.note, "profile 'lower' requires 'ghost', which is not active"} {
				if !strings.Contains(string(res.Artifact), note) {
					t.Errorf("no %q in\n%s", note, res.Artifact)
				}
			}
		})
	}
}

// The texts of the scripts, those no name tells among them, and of the base are there to be read.
func TestALibraryNarrowsInTheRealSandbox(t *testing.T) {
	t.Parallel()
	const lib = "#!/usr/bin/env bash\nfa() {\n  echo a\n}\n"
	f := stacking(t, map[string]string{
		".ai/profiles/shell/profile.yaml": shellProfile, "lib/shared.sh": lib,
		"lib/one.sh": "#!/usr/bin/env bash\nuse_a() {\n  fa\n}\n", "bin/other": "#!/usr/bin/env bash\necho other\n",
		"tests/run.sh": "#!/usr/bin/env bash\necho \"$1\"\n", "tests/one.t.sh": "#!/usr/bin/env bash\ntest_x() { :; }\n",
	}, "shell")
	runnable(t, f, "tests/run.sh")
	write(t, filepath.Join(f.request.Tree, "lib", "shared.sh"), strings.Replace(lib, "echo a", "echo b", 1))
	f.request.Checks.FullRun, f.request.Checks.Covers = "ci", true
	verdict(t, f, "shell: tests (tests/run.sh): pass (scope: 1 filters)", "passed")
}
