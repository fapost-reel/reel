package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/sandbox/seatbelt"
	"github.com/fapost-reel/reel/adapters/trees/apfs"
	"github.com/fapost-reel/reel/domain/executors"
)

type shownScript struct {
	Path, State, Held, Output, Note string
	Seq                             int64
}

func scriptsOf(t *testing.T, v *visitor, runAt string) []shownScript {
	t.Helper()
	var run struct{ Scripts *struct{ List []shownScript } }
	if err := json.Unmarshal(v.look(runAt, "run").Props["run"], &run); err != nil {
		t.Fatal(err)
	}
	if run.Scripts == nil {
		return nil
	}
	return run.Scripts.List
}

// The real path: a person allows the text on the settings page, Reel merges the run's pull request and
// the script runs from the default branch outside the sandbox; one that asks runs on the press.
func TestAScriptOfTheProjectRunsAfterTheMerge(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	out := filepath.Join(t.TempDir(), "said")
	put(t, filepath.Join(repo.path, ".reel", "hooks.yaml"),
		"schema: 1\nafter:\n  merged:\n    - run: .reel/hooks/announce.sh\n    - run: .reel/hooks/deploy.sh\n      ask: true\n")
	put(t, filepath.Join(repo.path, ".reel", "hooks", "announce.sh"),
		"echo \"$REEL_MOMENT $REEL_TASK $REEL_PULL_NUMBER $REEL_REPOSITORY $REEL_TRY $REEL_TITLE\" >> '"+out+"'\necho announced\n")
	put(t, filepath.Join(repo.path, ".reel", "hooks", "deploy.sh"), "echo deployed\n")
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, nil, "commit", "-qm", "scripts")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")

	forge := &fakeForge{address: repo.bare}
	agent := newAgent(t, repo)
	machines(t, data, func(data string) *machine {
		box := seatbelt.New()
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: box, scripts: seatbelt.NewScripts(box),
			trees: apfs.New(filepath.Join(data, "trees"), box), forge: forge, poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")

	res, err := v.client.Get(v.origin + at + "/settings/scripts")
	if err != nil {
		t.Fatal(err)
	}
	var declared struct {
		Error   string
		Scripts struct {
			Digest string
			Files  []struct{ Path, Text string }
		}
	}
	err = json.NewDecoder(res.Body).Decode(&declared)
	res.Body.Close()
	if err != nil || declared.Error != "" || declared.Scripts.Digest == "" || len(declared.Scripts.Files) != 2 {
		t.Fatalf("%+v %v", declared, err)
	}
	v.post(at+"/settings", at+"/settings/scripts/allow", map[string]any{"digest": declared.Scripts.Digest})
	v.post(at, at+"/reach", map[string]any{"level": "merge"})

	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	v.seeAndSend(runAt)
	_, run := v.until(runAt, "asked to merge", func(r shownRun) bool { return r.Asked != nil })
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a script ran before the merge")
	}
	v.post(runAt, at+"/runs/"+run.ID+"/merge", map[string]any{"commit": run.Asked.Commit, "merge": true})

	settled := func(what string, ok func([]shownScript) bool) []shownScript {
		t.Helper()
		var list []shownScript
		v.until(runAt, what, func(shownRun) bool {
			list = scriptsOf(t, v, runAt)
			return ok(list)
		})
		return list
	}
	list := settled("announced", func(l []shownScript) bool { return len(l) == 2 && l[0].State != "due" && l[0].State != "running" })
	if list[0].State != "done" || strings.TrimSpace(list[0].Output) != "announced" || list[1].State != "held" || list[1].Held != "asks" {
		t.Fatalf("%+v", list)
	}
	said, err := os.ReadFile(out)
	if err != nil || !strings.HasPrefix(string(said), "merged change-word 1 owner/name 1 ") {
		t.Fatalf("%q %v", said, err)
	}
	if pulls := forge.pulls(); len(pulls) != 1 || !strings.HasSuffix(strings.TrimSpace(string(said)), " "+pulls[0].Title) {
		t.Errorf("the script was told %q, the pull request is %+v", said, pulls)
	}
	v.post(runAt, at+"/runs/"+run.ID+"/scripts/run", map[string]any{"script": list[1].Path, "seq": list[1].Seq})
	list = settled("deployed", func(l []shownScript) bool { return l[1].State == "done" || l[1].State == "failed" })
	if list[1].State != "done" || strings.TrimSpace(list[1].Output) != "deployed" {
		t.Fatalf("%+v", list[1])
	}
}

// The real path of a merge Reel did not make: the run sends its pull request and ends, a person merges
// it on the forge, and the watch records it and runs the script.
func TestAScriptRunsAfterAMergeMadeByAPerson(t *testing.T) {
	t.Parallel()
	data := sandbox(t)
	repo := newRepository(t)
	out := filepath.Join(t.TempDir(), "said")
	put(t, filepath.Join(repo.path, ".reel", "hooks.yaml"), "schema: 1\nafter:\n  merged:\n    - run: .reel/hooks/announce.sh\n")
	put(t, filepath.Join(repo.path, ".reel", "hooks", "announce.sh"), "echo \"$REEL_MOMENT $REEL_TASK $REEL_PULL_NUMBER\" >> '"+out+"'\n")
	gitOut(t, repo.path, nil, "add", "-A")
	gitOut(t, repo.path, nil, "commit", "-qm", "scripts")
	gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")

	forge := &fakeForge{address: repo.bare, byHand: true}
	agent := newAgent(t, repo)
	machines(t, data, func(data string) *machine {
		box := seatbelt.New()
		return &machine{
			runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: box, scripts: seatbelt.NewScripts(box),
			trees: apfs.New(filepath.Join(data, "trees"), box), forge: forge, poll: 20 * time.Millisecond,
			watchPoll: 20 * time.Millisecond,
		}
	})
	start(t, data, "--no-open")
	v := visit(t, data)
	at := addProject(t, v, repo, "change-word")
	res, err := v.client.Get(v.origin + at + "/settings/scripts")
	if err != nil {
		t.Fatal(err)
	}
	var declared struct{ Scripts struct{ Digest string } }
	err = json.NewDecoder(res.Body).Decode(&declared)
	res.Body.Close()
	if err != nil || declared.Scripts.Digest == "" {
		t.Fatalf("%+v %v", declared, err)
	}
	v.post(at+"/settings", at+"/settings/scripts/allow", map[string]any{"digest": declared.Scripts.Digest})
	v.post(at, at+"/reach", map[string]any{"level": "pull_request"})

	runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
	v.seeAndSend(runAt)
	v.until(runAt, "completed", func(r shownRun) bool { return r.Status == "completed" })
	var list []shownScript
	v.until(runAt, "announced", func(shownRun) bool {
		list = scriptsOf(t, v, runAt)
		return len(list) == 1 && list[0].State == "done"
	})
	if said, err := os.ReadFile(out); err != nil || string(said) != "merged change-word 1\n" {
		t.Fatalf("%q %v", said, err)
	}
	if merged, _ := forge.merges(); len(merged) != 1 {
		t.Errorf("Reel merged it too: %v", merged)
	}
}
