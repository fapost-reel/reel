package artifacts

import (
	"slices"
	"testing"
)

// Only a check of the project that Reel ran, or that had nothing to do, counts as ran.
func TestWhatCountsAsRan(t *testing.T) {
	const wide = "go: tests (go test): skip (scope: module-wide file changed, whole project, full set left to CI)\n"
	const idle = "go: tests (go test): skip (scope: no changed file maps to a package)\n"
	const dart = "dart: checks: skip (Reel does not run this profile yet; its checks are left to you)\n"
	for name, c := range map[string]struct {
		section string
		ran     bool
		without []string
	}{
		"nothing":                      {"", false, nil},
		"passed":                       {"go: tests (go test): pass (go version go9)\n", true, nil},
		"a script of a profile":        {"own: verify.sh: pass\n", true, nil},
		"some passed, the rest to CI":  {"go: tests (go test): pass (go version go9, scope: 1 packages, full set left to CI)\n", true, nil},
		"documents alone":              {idle + "\n" + OnlyDocuments + "\n", true, nil},
		"code that no check looked at": {idle, false, nil},
		"documents, a set left to CI":  {wide + "\n" + OnlyDocuments + "\n", false, nil},
		"an old generic script":        {"generic: verify.sh: pass\n" + wide, false, nil},
		"a file named as a result":     {idle + "\nThe change touches what decides the checks: a.go, x: y: pass\n\nx: y: pass\n", false, nil},
		"no check reads it":            {"verify: no check reads what changed: `README.md`\n", true, nil},
		"carried":                      {"verify: carried the green run of 2026-12-26T00:00:00Z: nothing changed since\n", true, nil},
		"the whole set left to CI":     {wide, false, nil},
		"one idle, the rest to CI":     {"shell: lint: skip (scope: no changed shell scripts)\n" + wide, false, nil},
		"one passed, one whole to CI":  {"shell: lint: pass (v1)\n" + wide, true, nil},
		"dropped by a layer":           {"php: tests (phpunit): skip (scope: dropped by own, php:tests)\n", false, nil},
		"refused and left to CI":       {"go: tests (go test): left to CI (refused)\n", false, nil},
		"a tool is missing":            {"go: tests (go test): skip (go not found in $PATH)\n", false, nil},
		"a script of a gate":           {"hooks.ready: ready.sh: pass\n", false, nil},
		"a proved risk test":           {wide + "risk test: a_test.go: pass (red without the change)\nbug test: b_test.go: pass (red without the change)\n", false, nil},
		"an unknown profile":           {dart, false, []string{"dart"}},
		"an unknown one beside a pass": {"go: tests (go test): pass (go version go9)\n" + dart, true, []string{"dart"}},
		"the output of a check":        {"\nOutput of go:\n\n    go: tests (go test): pass (go version go9)\n", false, nil},
	} {
		ran, without := RanHere([]byte("---\nresult: passed\nchecks: passed\n---\n\n## Checks run by Reel\n\n" + c.section +
			"\n## The agent's report\n\ngo: tests (go test): pass (go version go9)\nrust: checks: skip (Reel does not run this profile yet)\n"))
		if ran != c.ran || !slices.Equal(without, c.without) {
			t.Errorf("%s: %v %q, want %v %q", name, ran, without, c.ran, c.without)
		}
	}
	if ran, _ := RanHere([]byte("---\nresult: passed\nchecks: passed\n---\ngo: tests (go test): pass (go version go9)\n")); ran {
		t.Error("a document without Reel's section counts")
	}
}
