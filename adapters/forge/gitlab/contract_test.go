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
				do(func() { s.Add(branch, "main", state, strings.Repeat("ab", 20), from) })
			},
			Opened:   func() (n int) { do(func() { n = s.Opened }); return },
			Merges:   func() (n int) { do(func() { n = s.MergeCalls }); return },
			Lose:     func() { do(func() { s.Lose = true }) },
			Redirect: func(to string) { do(func() { s.Away = to }) },
		}
	})
}
