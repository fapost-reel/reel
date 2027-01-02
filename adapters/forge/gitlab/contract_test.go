package gitlab

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/forge/forgetest"
	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/forge"
)

const host = "gitlab.example"

var repo = forge.Repository{Host: host, Owner: "g/s", Name: "p", Kind: Kind}

// client is the adapter over a stand-in GitLab and a glab signed in to it as ada.
func client(t *testing.T) (*Forge, *gitlabtest.Server, *gitlabtest.Glab) {
	t.Helper()
	server := gitlabtest.New(t, host, "g/s/p")
	glab := gitlabtest.NewGlab(t, host, "ada")
	return &Forge{BaseURL: server.URL, Glab: glab.Program, SSH: "/nonexistent/ssh"}, server, glab
}

func TestContract(t *testing.T) {
	t.Parallel()
	forgetest.Run(t, func(t *testing.T) forgetest.Stand {
		f, s, _ := client(t)
		do := func(change func()) {
			s.Lock()
			defer s.Unlock()
			change()
		}
		head := strings.Repeat("ab", 20)
		// The merge cases start from a merge request with a passed pipeline, the others from none.
		if strings.Contains(t.Name(), "merge") {
			do(func() {
				s.Add("work", "main", "opened", head, gitlabtest.ProjectID)
				s.AddPipeline(gitlabtest.Pipeline{SHA: head, Ref: "work", Status: "success", Source: "push",
					Jobs: []gitlabtest.Job{{Name: "test", Status: "success"}}})
			})
		}
		return forgetest.Stand{
			Forge: f, Repository: repo, Account: "ada",
			Put: func(branch string, fork, open bool) {
				from, state := gitlabtest.ProjectID, "closed"
				if fork {
					from++
				}
				if open {
					state = "opened"
				}
				do(func() { s.Add(branch, "main", state, head, from) })
			},
			Into: func(branch, base string, fork bool) {
				from := gitlabtest.ProjectID
				if fork {
					from++
				}
				do(func() { s.Add(branch, base, "opened", head, from) })
			},
			Opened:   func() (n int) { do(func() { n = s.Opened }); return },
			Merges:   func() (n int) { do(func() { n = s.MergeCalls }); return },
			Lose:     func() { do(func() { s.Lose = true }) },
			Redirect: func(to string) { do(func() { s.Away = to }) },
			Sign:     func(string) { do(func() { s.Signed = true }) },
			Merging: &forgetest.Merging{Head: head,
				ByHand: func(commits []string, base string) {
					do(func() {
						m := &s.Merges[0]
						m.State, m.Target, m.MergedAt, m.Commits, m.SHA = "merged", base, s.Now(), commits, commits[len(commits)-1]
					})
				},
				ChecksOf:    func(branch string) { do(func() { s.Pipelines[0].Ref = branch }) },
				Close:       func() { do(func() { s.Merges[0].State = "closed" }) },
				Move:        func(sha string) { do(func() { s.Push(1, sha) }) },
				MoveOnMerge: func(sha string) { do(func() { s.OnMerge = sha }) },
				Unheeded:    func() { do(func() { s.Unheeded = true }) },
				Underway:    func() { do(func() { s.Underway = true }) },
				Conflict:    func() { do(func() { s.Merges[0].Set = map[string]any{"has_conflicts": true} }) },
			},
		}
	})
}
