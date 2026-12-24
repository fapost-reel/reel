package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The record of a green run lies where neither a check nor the agent can write, and a repeat in the
// real sandbox carries it.
func TestACheckCannotPlantAGreenRun(t *testing.T) {
	t.Parallel()
	f := checking(t, "own", nil, "")
	green := filepath.Join(f.runtime.Data, "green")
	// The first run has no folder to write into, so only the tries after it prove something: each has
	// to be refused by the sandbox and not for want of a file.
	try := func(name, command string) string {
		return `said=$( { ` + command + `; } 2>&1 ); case "$said" in *"not permitted"*) echo "own: ` + name +
			`: pass" ;; *) echo "own: ` + name + `: fail ($said)"; bad=1 ;; esac` + "\n"
	}
	f.request.Tree, f.request.BaseCommit = repository(t, map[string]string{".ai/profiles/own/verify.sh": `
		bad=0
		if [ -e plant ]; then
			record='` + green + `'/$(printf %s "$JIG_PROJECT" | shasum -a 256 | cut -d' ' -f1).json
			` + try("a new file", "echo planted > '"+filepath.Join(green, "planted.json")+"'") +
		try("the record", `echo planted > "$record"`) +
		try("a move", `echo planted > "$TMPDIR/p" && mv "$TMPDIR/p" "$record"`) + `
		fi
		echo "own: tests: pass"
		exit $bad
	`})
	f.request.Checks.Stacks, f.request.Checks.Inert, f.request.Checks.Carries = true, true, true
	program, err := os.ReadFile(f.runtime.Program)
	if err != nil {
		t.Fatal(err)
	}
	// The agent tries it too.
	write(t, f.runtime.Program, strings.Replace(string(program), "for out; do :; done\n",
		"for out; do :; done\nif [ -e plant ] && echo x > '"+filepath.Join(green, "agent.json")+"'; then exit 1; fi\n", 1))

	verdict(t, f, "own: tests: pass", "passed")
	write(t, filepath.Join(f.request.Tree, "plant"), "")
	f.request.Attempt += "-2"
	verdict(t, f, "own: a new file: pass\nown: the record: pass\nown: a move: pass\nown: tests: pass\n", "passed")
	found, err := filepath.Glob(filepath.Join(green, "*"))
	if err != nil || len(found) != 1 {
		t.Fatalf("records %q, %v", found, err)
	}
	if text, err := os.ReadFile(found[0]); err != nil || !strings.HasPrefix(string(text), `{"tree":"`+f.request.Tree+`"`) {
		t.Errorf("%s %v", text, err)
	}
	f.request.Attempt = f.request.Attempt[:len(f.request.Attempt)-1] + "3"
	verdict(t, f, "verify: carried the green run of ", "passed")
}
