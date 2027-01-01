package turn

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// An outer make, as `make stable` runs `make mac ALL=1`, passes the variables of its command line down to
// the tests in the environment. None that the Makefile reads from there reaches the make of a test.
func TestWorldKeepsNothingAnOuterMakePassesDown(t *testing.T) {
	makefile, err := os.ReadFile(filepath.Join(root(t), "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	own := []string{"MAKE"}
	for _, m := range regexp.MustCompile(`(?m)^(?:override )?([A-Z_]+) *:=`).FindAllStringSubmatch(string(makefile), -1) {
		own = append(own, m[1])
	}
	var names []string
	for _, m := range regexp.MustCompile(`\$\(([A-Z_]+)\)`).FindAllStringSubmatch(string(makefile), -1) {
		if !slices.Contains(own, m[1]) {
			names = append(names, m[1])
		}
	}
	if !slices.Contains(names, "ALL") {
		t.Fatal("ALL is not among what the Makefile takes from the environment:", names)
	}
	names = append(names, "MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "MAKELEVEL")
	for _, name := range names {
		t.Setenv(name, "1")
	}
	env := world(t.TempDir())
	for _, v := range env {
		if name, _, _ := strings.Cut(v, "="); slices.Contains(names, name) {
			t.Error("passed down to a test:", v)
		}
	}
	r := do(t, command(t, root(t), env, "make", "-n", "mac"))
	if r.code != 0 || !strings.Contains(r.out, "scripts/mac-passed run") || strings.Contains(r.out, "go test") {
		t.Errorf("make mac under an outer make: %+v", r)
	}
}
