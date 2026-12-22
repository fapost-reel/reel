package claudecode

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// scripted is a run in the real sandbox of a shell script that stands for the CLI. The script finds
// its output directory in $out.
func scripted(t *testing.T, script string) *fixtureRun {
	f := newRun(t, nil, artifacts.Change)
	f.runtime.Sandbox = seatbelt.New()
	// Stopping an attempt stops whatever carries its id, a test running beside this one included.
	f.request.Attempt = rand.Text()
	ending := `{"type":"result","subtype":"success","is_error":false,"permission_denials":[],"usage":{}}`
	write(t, f.runtime.Program, "#!/bin/sh\nfor out; do :; done\n"+script+"\necho '"+ending+"'\n")
	return f
}

func TestScriptedNodeInTheRealSandbox(t *testing.T) {
	t.Parallel()
	f := scripted(t, `
		grep -q 'Write your result to' || exit 1
		echo hello > hello.txt
		git add hello.txt 2>/dev/null && echo x > staged
		echo "Adds a greeting." > "$out/change.md"`)
	res := result(t, f.start(t))
	if res.Status != executors.Completed {
		t.Fatalf("%+v", res.Failure)
	}
	change, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(change.Patch, "+hello") || strings.Contains(change.Patch, "staged") {
		t.Errorf("the patch is\n%s", change.Patch)
	}
	if got := git(t, f.request.Tree, "diff", "--cached", "--name-only"); got != "" {
		t.Errorf("the index of the tree changed: %s", got)
	}
}

// A repository inside the tree is the node's to write, and its settings name a program that git runs
// for whoever takes the tree.
func TestSnapshotRunsGitInside(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(realDir(t), "escaped")
	f := scripted(t, `
		tree=$PWD
		cat > planted.sh <<END
#!/bin/sh
echo ran > "$tree/ran"
echo ran > "`+outside+`"
END
		chmod +x planted.sh
		git -C sub config core.fsmonitor "$tree/planted.sh"
		echo b > sub/a
		echo "Changes a repository." > "$out/change.md"`)
	sub := filepath.Join(f.request.Tree, "sub")
	write(t, filepath.Join(sub, "a"), "a\n")
	git(t, sub, "init", "-q")
	for _, dir := range []string{sub, f.request.Tree} {
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "a")
	}
	f.request.BaseCommit = git(t, f.request.Tree, "rev-parse", "HEAD")
	result(t, f.start(t))
	if _, err := os.Stat(filepath.Join(f.request.Tree, "ran")); err != nil {
		t.Error("the planted program did not run, so its refusal proves nothing")
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("the planted program wrote outside the sandbox")
	}
}
