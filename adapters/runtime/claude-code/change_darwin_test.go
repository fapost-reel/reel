package claudecode

import (
	"crypto/rand"
	"os"
	"os/exec"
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
		grep -q 'Result file: ' || exit 1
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

// The refusal of a manual start sends a person to .git/info/exclude for a file that only their own git
// settings ignore (adapters/trees/apfs), so the change of a run may not take such a file.
func TestAFileOfInfoExcludeIsInNoChange(t *testing.T) {
	t.Parallel()
	f := scripted(t, `
		echo hello > hello.txt
		echo "Adds a greeting." > "$out/change.md"`)
	const own = ".claude/settings.local.json"
	write(t, filepath.Join(f.request.Tree, own), "of-the-person\n")
	write(t, filepath.Join(f.request.Tree, ".git", "info", "exclude"), own+"\n")
	res := result(t, f.start(t))
	if res.Status != executors.Completed {
		t.Fatalf("%+v", res.Failure)
	}
	change, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(change.Patch, "+hello") || strings.Contains(change.Patch, "settings.local") {
		t.Errorf("the patch is\n%s", change.Patch)
	}
	if b, err := os.ReadFile(filepath.Join(f.request.Tree, own)); err != nil || string(b) != "of-the-person\n" {
		t.Errorf("the person's file: %q %v", b, err)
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

// The CLI runs commands in a login shell, where macOS puts the directories of /etc/paths before
// what the shell was given. A tool installed there, such as an old Go, must not win over the one
// the node was given.
func TestALoginShellKeepsThePath(t *testing.T) {
	f := scripted(t, `#!/bin/sh
cat > /dev/null
{ echo "given $PATH"; /bin/zsh -lc 'echo "login $PATH"'; } > path.txt
`)
	result(t, f.start(t))
	b, err := os.ReadFile(filepath.Join(f.request.Tree, "path.txt"))
	if err != nil {
		t.Fatal(err)
	}
	given, login, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	given, login = strings.TrimPrefix(given, "given "), strings.TrimPrefix(login, "login ")
	// What macOS adds, such as Node or Docker from an installer, is still found after it.
	if given == "" || !strings.HasPrefix(login, given+":") || !strings.Contains(login, ":/usr/local/bin:") {
		t.Errorf("given %s\nlogin %s", given, login)
	}
}

// zsh writes a here-document to a file named from TMPPREFIX, by default under /tmp, which stays
// closed. The CLI here is /bin/sh, where here-documents always worked, so zsh is asked for one.
func TestAHereDocumentInZsh(t *testing.T) {
	t.Parallel()
	// A name nothing else has, so that finding it afterwards means the node wrote it.
	outside := "/tmp/reel-heredoc-" + rand.Text()
	t.Cleanup(func() { os.Remove(outside) })
	f := scripted(t, `
		cat > /dev/null
		/bin/zsh -lc 'cat > heredoc.txt <<END
from a here-document
END
if echo x > `+outside+`; then echo written > tmp.txt; else echo refused > tmp.txt; fi' 2> zsh.err`)
	result(t, f.start(t))
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(f.request.Tree, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	if got := read("heredoc.txt"); got != "from a here-document" {
		t.Errorf("the here-document gave %q: %s", got, read("zsh.err"))
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) || read("tmp.txt") != "refused" {
		t.Errorf("/tmp was not refused: %v, %s", err, read("tmp.txt"))
	}
}

// Apple's tools in /usr/bin search for the real one, and remember it only where a node may write.
func TestAppleToolsAreLookedForOnce(t *testing.T) {
	t.Parallel()
	if err := exec.Command("/usr/bin/xcrun", "--find", "git").Run(); err != nil {
		t.Skip("no tools of Apple's here")
	}
	f := scripted(t, `
		/usr/bin/git --version > first 2>&1 || exit 1
		test -s "$TMPDIR/xcrun_db" && echo kept >> first
		echo "Looks." > "$out/change.md"`)
	res := result(t, f.start(t))
	change, err := artifacts.ParseChange(res.Artifact)
	if err != nil {
		t.Fatalf("%v %+v", err, res.Failure)
	}
	if !strings.Contains(change.Patch, "+kept") || strings.Contains(change.Patch, "cache file") {
		t.Errorf("the search is not remembered:\n%s", change.Patch)
	}
}
