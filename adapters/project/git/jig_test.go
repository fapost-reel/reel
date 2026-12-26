package git

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// jigSlots bounds the processes of Jig that the parallel tests run at once.
var jigSlots = make(chan struct{}, 4)

// runJig runs this project's own Jig in another repository. Without node the test is skipped,
// but never in CI.
func runJig(t *testing.T) func(root, stdin string, args ...string) (stdout, stderr string, failed bool) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("node is not found")
	}
	script, err := filepath.Abs("../../../.ai/scripts/jig.mjs")
	if err != nil {
		t.Fatal(err)
	}
	return func(root, stdin string, args ...string) (string, string, bool) {
		cmd := exec.Command(node, append([]string{script}, args...)...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"NODE_COMPILE_CACHE=" + nodeCache}
		var out, fault bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &fault
		jigSlots <- struct{}{}
		defer func() { <-jigSlots }()
		err := cmd.Run()
		return out.String(), fault.String(), err != nil
	}
}

// jigProject is a committed Jig project that holds the files, and what Reel reads of it.
func jigProject(t *testing.T, files map[string]string) (repo, knowledge.Base) {
	t.Helper()
	all := map[string]string{".ai/config.yaml": "profiles: [generic]\n", ".gitignore": ".ai/runtime/\n"}
	for path, content := range files {
		all[path] = content
	}
	r, commit := newRepo(t, all)
	return r, baseAt(t, r, commit)
}

func baseAt(t *testing.T, r repo, commit string) knowledge.Base {
	t.Helper()
	b, err := Source{}.Knowledge(context.Background(), r.root, commit)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// under is the files of a folder on this machine, by their path below prefix.
func under(t *testing.T, folder, prefix string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(folder, path)
		files[prefix+filepath.ToSlash(rel)] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("%s holds nothing", folder)
	}
	return files
}
