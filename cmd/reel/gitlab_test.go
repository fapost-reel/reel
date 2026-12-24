package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	forges "github.com/fapost-reel/reel/adapters/forge"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The chain from the button to a project of a nested group on a GitLab, on the real adapter: the
// stand-in GitLab takes the account's token alone, over its API and over git, and glab gives it.
func TestTheChainOnGitLab(t *testing.T) {
	t.Parallel()
	for _, level := range []string{"branch", "pull_request", "merge"} {
		t.Run(level, func(t *testing.T) {
			data := sandbox(t)
			repo := newRepository(t)
			server := gitlabtest.New(t, "gitlab.example", "g/s/p")
			server.Repositories = t.TempDir()
			there := filepath.Join(server.Repositories, "g", "s", "p.git")
			gitOut(t, server.Repositories, nil, "clone", "-q", "--bare", repo.bare, there)
			gitOut(t, repo.path, nil, "remote", "set-url", "origin", "https://gitlab.example/g/s/p.git")
			glab := gitlabtest.NewGlab(t, "gitlab.example", "ada")
			agent := newAgent(t, repo)
			machines(t, data, func(string) *machine {
				return &machine{
					runtimes: map[string]executors.Runtime{"claude-code": agent}, sandbox: openSandbox{}, trees: plainTrees{t},
					forge: forges.Forges{
						GitHub: &github.Forge{GH: "/nonexistent/gh", SSH: "/nonexistent/ssh"},
						GitLab: &gitlab.Forge{BaseURL: server.URL, Glab: glab.Program, SSH: "/nonexistent/ssh"},
					},
					poll: 20 * time.Millisecond, mergePoll: 20 * time.Millisecond,
				}
			})
			daemon := start(t, data, "--no-open")
			v := visit(t, data)
			at := addProject(t, v, repo, "change-word")
			v.post(at, at+"/reach", map[string]any{"level": level})
			runAt := v.post(at, at+"/runs", map[string]string{"task": "change-word"}).url
			v.seeAndSend(runAt)
			_, run := v.until(runAt, "completed", func(r shownRun) bool {
				if r.Status == "failed" || r.Status == "cancelled" || r.Status == "waiting" && r.Need != "send" {
					t.Fatalf("the run is %s %s: %s", r.Status, r.Need, v.get(runAt).Props["journal"])
				}
				return r.Status == "completed"
			})

			pushed := strings.Fields(gitOut(t, there, nil, "for-each-ref", "--format=%(refname)", "refs/heads/task"))
			if len(pushed) != 1 || gitOut(t, there, nil, "show", pushed[0]+":code.txt") != "after\n" {
				t.Fatalf("pushed %v", pushed)
			}
			server.Lock()
			opened, asked := server.Opened, server.MergeCalls
			server.Unlock()
			if want := 1; level == "branch" && opened != 0 || level != "branch" && opened != want {
				t.Errorf("%d merge requests", opened)
			}

			store, err := sqlite.Open(context.Background(), data)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			if level == "merge" {
				// The merge request stays open, with the reason.
				var left []journal.Event
				for deadline := time.Now().Add(30 * time.Second); len(left) == 0; time.Sleep(50 * time.Millisecond) {
					if err := store.Read(context.Background(), func(tx nodes.Tx) (err error) {
						left, err = tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{lead.PullLeft}})
						return err
					}); err != nil || time.Now().After(deadline) {
						t.Fatal("the wait did not end", err)
					}
				}
				server.Lock()
				asked, state := server.MergeCalls, server.Merges[0].State
				server.Unlock()
				if left[0].Reason != "Reel does not merge on GitLab yet" || asked != 0 || state != "opened" {
					t.Errorf("%q, asked %d, %s", left[0].Reason, asked, state)
				}
			}
			if asked != 0 {
				t.Errorf("asked to merge %d times", asked)
			}

			// The token is in no file of the data directory, the journal and the artifacts among them, and
			// in no line the daemon printed.
			if err := filepath.WalkDir(data, func(path string, d fs.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return nil
				}
				content, err := os.ReadFile(path)
				if strings.Contains(string(content), gitlabtest.Token) {
					t.Errorf("%s holds the token", path)
				}
				return err
			}); err != nil {
				t.Error(err)
			}
			if said := daemon.out.String() + daemon.errs.String() + glab.Seen(); strings.Contains(said, gitlabtest.Token) {
				t.Error("the token was printed")
			}
		})
	}
}
