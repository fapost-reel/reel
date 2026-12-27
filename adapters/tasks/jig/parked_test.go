package jig

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Where Jig parks a task whose work was sent to the staging branch, told from the task's state and what
// housekeeping last heard of its pull requests.
func TestWhereATaskWaitsOnTheStagingFlow(t *testing.T) {
	const sent = "https://example.invalid/1"
	const promoted = "https://example.invalid/2"
	line := func(into, state, url string) string {
		return "task/a\t" + into + "\t" + state + "\t-\t1\t-\t" + url + "\n"
	}
	ready := "status: ready\nbranch: task/a\n"
	for name, c := range map[string]struct{ flow, state, cache, want string }{
		"sent, nothing heard":       {"staging", ready + "pr_url: " + sent + "\n", "", "review"},
		"its request is open":       {"staging", ready, line("dev", "open", sent), "review"},
		"its request is merged":     {"staging", ready + "pr_url: " + sent + "\n", line("dev", "merged", sent), "staging"},
		"its request was closed":    {"staging", ready + "pr_url: " + sent + "\n", line("dev", "closed", sent), ""},
		"on its way to main":        {"staging", ready, line("dev", "merged", sent) + line("main", "open", promoted), ""},
		"promoted, nothing heard":   {"staging", ready + "promote_url: " + promoted + "\n", line("dev", "merged", sent), ""},
		"the promotion was closed":  {"staging", ready + "promote_url: " + promoted + "\n", line("dev", "merged", sent) + line("main", "closed", promoted), "staging"},
		"taken back for a fix":      {"staging", ready + "park_resumed_at: 2026-12-27\n", line("dev", "merged", sent), ""},
		"of an epic":                {"staging", ready + "base_branch: epic/x\n", line("dev", "merged", sent), ""},
		"still worked on":           {"staging", "status: active\nbranch: task/a\n", line("dev", "open", sent), ""},
		"a project without staging": {"direct", ready, line("dev", "open", sent), ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			put := func(file, text string) {
				path := filepath.Join(root, ".ai", file)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// The team's file is asked of the default branch; the folder is on another one, which says another flow.
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s", args, out)
				}
			}
			put("config.yaml", "git.flow: "+c.flow+"\ngit.staging_branch: dev\n")
			git("init", "-q")
			git("add", "-A")
			git("commit", "-qm", "the team's file")
			git("update-ref", "refs/remotes/origin/main", "HEAD")
			other := map[string]string{"staging": "direct", "direct": "staging"}[c.flow]
			put("config.yaml", "git.flow: "+other+"\ngit.staging_branch: dev\n")
			put("runtime/forge-cache", c.cache)
			put("runtime/queue", "item\ttask:a\t-\t100\t1\n")
			put("workspace/tasks/a/state", "task_id: a\nbase_commit: c\n"+c.state)
			put("workspace/tasks/a/task.md", "# A\n\n## Goal\n\nIt is.\n")
			q, err := Tasks{}.Queue(root)
			if err != nil || len(q.Items) != 1 {
				t.Fatal(err, q.Items)
			}
			if got := q.Items[0].Parked; got != c.want || q.Staging != (c.flow == "staging") {
				t.Errorf("%q, staging %v", got, q.Staging)
			}
		})
	}
}
