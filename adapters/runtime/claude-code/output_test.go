package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A node chooses what lies in its output directory; Reel reads it outside the sandbox.
func TestOutputIsARegularSmallFile(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(realDir(t), "private")
	write(t, outside, "somebody else's words")
	must := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	for name, plant := range map[string]func(state, file string){
		"a link outside": func(_, file string) { must(os.Symlink(outside, file)) },
		"a link inside": func(state, file string) {
			write(t, filepath.Join(state, "other"), "x")
			must(os.Symlink("../other", file))
		},
		"a hard link": func(_, file string) { must(os.Link(outside, file)) },
		"a pipe":      func(_, file string) { must(syscall.Mkfifo(file, 0o600)) },
		"a directory": func(_, file string) { must(os.Mkdir(file, 0o700)) },
		"a huge file": func(_, file string) { write(t, file, strings.Repeat("x", resultLimit+1)) },
		"out replaced by it": func(state, file string) {
			other := filepath.Dir(outside)
			write(t, filepath.Join(other, filepath.Base(file)), "somebody else's words")
			must(os.RemoveAll(filepath.Dir(file)))
			must(os.Symlink(other, filepath.Dir(file)))
		},
	} {
		for _, file := range []string{"specification.md", "questions.json"} {
			f := newRun(t, recording(t, "success"), artifacts.Specification)
			f.sandbox.act = func(_, state string) {
				if file == "questions.json" {
					write(t, filepath.Join(state, "out", "specification.md"), "# Spec\n")
				}
				plant(state, filepath.Join(state, "out", file))
			}
			res := result(t, f.start(t))
			if res.Status != executors.Failed || res.Failure.Kind != executors.Validation || res.Artifact != nil {
				t.Errorf("%s as %s: %s %q %q", name, file, res.Status, res.Failure.Kind, res.Artifact)
			}
		}
	}

	// What is written until the processes are stopped is what counts: nothing is read before.
	late := newRun(t, recording(t, "success"), artifacts.Specification)
	late.sandbox.act = outputs(t, map[string]string{"specification.md": "# Early\n"})
	late.sandbox.last = func(state string) { write(t, filepath.Join(state, "out", "specification.md"), "# Last\n") }
	if res := result(t, late.start(t)); string(res.Artifact) != "# Last\n" {
		t.Errorf("read before the stop: %q", res.Artifact)
	}

	// Questions win over the output.
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n", "questions.json": `{"questions":[]}`})
	if res := result(t, f.start(t)); res.Kind != artifacts.Questions || string(res.Artifact) != `{"questions":[]}` {
		t.Errorf("%s %q", res.Kind, res.Artifact)
	}
}
