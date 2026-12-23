package ship

import (
	"context"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
)

// A person's task files, Jig's runtime files and their own settings, which may hold a token, never
// leave the machine, however git spells the name: on a Mac's disk another case is the same file.
func TestPrivateFilesAreNeverShipped(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{
		"a task file":                ".ai/workspace/tasks/add-thing/state",
		"a runtime file":             ".ai/runtime/queue",
		"the person's settings":      ".ai/config.local.yaml",
		"a task file in other case":  ".AI/Workspace/tasks/add-thing/task.md",
		"a runtime file, other case": ".ai/Runtime/queue",
		"settings in other case":     ".Ai/Config.Local.YAML",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			write(t, w.node, "code.go", "package a\n\n// done\n")
			git(t, w.node, "add", "-A")
			// Into the index alone: the disk may fold the case of a name.
			blob := git(t, w.node, "rev-parse", "HEAD:old.txt")
			git(t, w.node, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+path)
			change := w.fromIndex("Did the thing.")
			req := w.request(change, change)

			result, _ := run(t, w.ship, req)
			failedAs(t, name, result, executors.Validation, path)
			if got := w.onOrigin(); got != "" || len(w.forge.opened) != 0 {
				t.Errorf("sent: branch %q, pull requests %v", got, w.forge.opened)
			}
			if _, err := w.ship.Preview(context.Background(), req); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("Preview = %v", err)
			}
		})
	}
}

// What stands beside them is sent.
func TestFilesThatOnlyLookPrivateAreShipped(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, path := range []string{".ai/config.yaml", ".ai/workspace.md", ".ai/knowledge/runtime/notes.md", "docs/.ai/runtime/x"} {
		write(t, w.node, path, "x\n")
	}
	change := w.snapshot("Did the thing.")
	result, _ := run(t, w.ship, w.request(change, change))
	completed(t, result)
}
