package forges

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/forge/gitlab"
	"github.com/fapost-reel/reel/adapters/forge/gitlab/gitlabtest"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

func TestAnOriginGoesToItsForge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	glab := gitlabtest.NewGlab(t, "code.acme.test", "ada")
	f := Forges{GitHub: &github.Forge{SSH: "/nonexistent/ssh"}, GitLab: &gitlab.Forge{Glab: glab.Program, SSH: "/nonexistent/ssh"}}
	for address, want := range map[string]struct{ kind, service, request, signIn string }{
		"git@github.com:o/n.git":       {github.Kind, "GitHub", "pull request", "gh auth login"},
		"https://gitlab.com/g/s/p.git": {gitlab.Kind, "GitLab", "merge request", "glab auth login --hostname gitlab.com"},
		"git@code.acme.test:g/p.git":   {gitlab.Kind, "GitLab", "merge request", "glab auth login --hostname code.acme.test"},
	} {
		r, ok, err := f.Parse(ctx, address)
		words := f.Words(r)
		if !ok || err != nil || r.Kind != want.kind || words != (forge.Words{Service: want.service, Request: want.request, SignIn: want.signIn}) {
			t.Errorf("%q: %+v %v %v %+v", address, r, ok, err, words)
		}
	}
	// Nobody's server: the words still say how to sign in to it, if it is a GitLab.
	if _, ok, err := f.Parse(ctx, "https://git.other.test/g/p"); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
	words := f.Words(forge.Repository{Host: "git.other.test"})
	if words.SignIn != "glab auth login --hostname git.other.test" || !strings.Contains(words.Service, "GitLab") {
		t.Errorf("%+v", words)
	}
}

func TestASilentGlabIsNotAnotherForge(t *testing.T) {
	t.Parallel()
	slow := filepath.Join(t.TempDir(), "glab")
	syscall.ForkLock.RLock()
	err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	f := Forges{GitHub: &github.Forge{SSH: "/nonexistent/ssh"}, GitLab: &gitlab.Forge{Glab: slow, SSH: "/nonexistent/ssh"}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, ok, err := f.Parse(ctx, "https://code.acme.test/g/p")
	if ok || err == nil || executors.FailureOf(err).Kind != executors.Network {
		t.Errorf("%v %v", ok, err)
	}
}
