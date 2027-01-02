package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
)

// standing is the person's checkout: what is changed in it, its HEAD, branch and index.
func standing(t *testing.T, repo repository) string {
	t.Helper()
	return gitOut(t, repo.path, nil, "status", "--porcelain", "--untracked-files=all") + "\n" +
		gitOut(t, repo.path, nil, "rev-parse", "HEAD") + "\n" + gitOut(t, repo.path, nil, "branch", "--show-current") + "\n" +
		gitOut(t, repo.path, nil, "ls-files", "--stage")
}

// The daemon as it is wired, with git and a tree for real: a session asks for a small fix while the
// person's checkout has changes, and nothing of the checkout is touched, its HEAD and index
// neither. The fix works in a tree of its own.
func TestASmallFixLeavesTheCheckoutAsItWas(t *testing.T) {
	data := sandbox(t)
	repo := newRepository(t)
	repo.checked(t)
	agent := &recording{fakeAgent: newAgent(t, repo)}
	forge := &fakeForge{address: repo.bare}
	machines(t, data, func(string) *machine {
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t}, forge: forge,
			poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond, queuePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at, _ := strings.CutSuffix(v.add(repo.path).url, "/settings")
	if err := os.WriteFile(filepath.Join(repo.path, "mine.txt"), []byte("not committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, repo.path, nil, "add", "mine.txt")
	if err := os.WriteFile(filepath.Join(repo.path, "other.txt"), []byte("not tracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := standing(t, repo)
	t.Chdir(repo.path)

	said := ask(t, data, [2]string{"small_fix", `{"id":"word","title":"Change the word","goal":"The word is another."}`})
	var started struct{ Task, Run, Page string }
	if err := json.Unmarshal([]byte(said[0]), &started); err != nil || started.Run == "" {
		t.Fatalf("%v %s", err, said[0])
	}
	runAt := at + "/runs/" + started.Run
	v.until(runAt, "waits to be sent", func(r shownRun) bool { return r.Status == "waiting" })
	worked, trees := agent.worked()
	if len(worked) != 1 || len(trees) != 1 || trees[0] == repo.path || strings.HasPrefix(trees[0], repo.path+string(os.PathSeparator)) {
		t.Fatalf("worked on %q in %q", worked, trees)
	}
	if got := standing(t, repo); got != before {
		t.Errorf("the checkout changed:\n%s\nwas\n%s", got, before)
	}

	// One yes to what is shown: it is sent and, once its checks pass, merged with no second question.
	var shown struct {
		Error, Digest string
		Merges        bool
	}
	res, err := v.client.Get(v.origin + runAt + "/preview")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(&shown); err != nil || shown.Error != "" || !shown.Merges {
		t.Fatalf("%v %+v", err, shown)
	}
	var waiting struct {
		Node string
		Stop int64
	}
	if err := json.Unmarshal(v.get(runAt).Props["waiting"], &waiting); err != nil {
		t.Fatal(err)
	}
	v.post(runAt, runAt+"/send", map[string]any{"node": waiting.Node, "stop": waiting.Stop, "digest": shown.Digest, "merge": true})
	_, merged := v.until(runAt, "merged", func(r shownRun) bool {
		if r.Asked != nil {
			t.Fatalf("asked again: %+v", r.Asked)
		}
		return r.Merge != nil
	})
	if !merged.Merge.Merged {
		t.Errorf("%+v", merged.Merge)
	}
	if got := standing(t, repo); got != before {
		t.Errorf("the checkout changed:\n%s\nwas\n%s", got, before)
	}
}
