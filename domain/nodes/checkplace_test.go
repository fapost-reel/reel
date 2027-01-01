package nodes_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// box is a container as it is found, with invented names.
func box() workspace.Container {
	return workspace.Container{
		Name: "box-php-1", User: "devilbox", Running: true,
		Mounts: []workspace.Mount{{Source: "/work", Target: workspace.Shared, Write: true}},
	}
}

// What is allowed is the container that was shown: its name, user and folders. Choosing this Mac, or
// nothing, takes the yes back.
func TestAContainerIsAllowedAsItWasShown(t *testing.T) {
	h := newHarness(t, nodes.Off)
	if p := h.projectNow(); p.CheckPlace != nodes.PlaceUnchosen {
		t.Fatalf("a new project has chosen %q", p.CheckPlace)
	}
	shown := box()
	h.must(h.engine.AllowContainer(h.ctx, h.project, shown))
	p := h.projectNow()
	consent, ok := p.Consent()
	if p.CheckPlace != nodes.PlaceContainer || p.PlaceDigest != shown.Digest() || !ok || consent.Name != "box-php-1" ||
		!slices.Equal(consent.Mounts, shown.Mounts) || consent.At.IsZero() {
		t.Fatalf("%+v %+v", p, consent)
	}
	wider := box()
	wider.Mounts = append(wider.Mounts, workspace.Mount{Source: "/private/docs", Target: "/docs", Write: true})
	if wider.Digest() == p.PlaceDigest {
		t.Error("a new folder is allowed with the old yes")
	}
	for _, place := range []nodes.CheckPlace{nodes.PlaceMac, nodes.PlaceUnchosen} {
		h.must(h.engine.AllowContainer(h.ctx, h.project, shown))
		h.must(h.engine.SetCheckPlace(h.ctx, h.project, place))
		if p = h.projectNow(); p.CheckPlace != place || p.PlaceDigest != "" || p.PlaceConsent != "" {
			t.Errorf("after choosing %q: %+v", place, p)
		}
	}
	if err := h.engine.SetCheckPlace(h.ctx, h.project, nodes.PlaceContainer); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("a container is allowed without being shown: %v", err)
	}
}

// Files a check changed hold git off the project, suspend the autopilot and stay until a person looks,
// after a restart too.
func TestChangedFilesHoldGitUntilAPersonLooks(t *testing.T) {
	h := newHarness(t, nodes.Free)
	root := t.TempDir()
	p, err := h.engine.AddProject(h.ctx, root)
	h.must(err)
	h.must(h.engine.SetTrust(h.ctx, p.ID, "", true))
	h.must(h.engine.SetAutopilot(h.ctx, p.ID, nodes.Free))
	h.project = p.ID
	t.Cleanup(func() { workspace.ReleaseGit(root) })

	h.must(h.engine.HoldGit(h.ctx, root, []string{".git/config"}))
	h.must(h.engine.HoldGit(h.ctx, root, []string{".git/config", "<tree>/.reel"}))
	got := h.projectNow()
	if !slices.Equal(got.TamperedFiles(), []string{".git/config", "<tree>/.reel"}) {
		t.Errorf("kept %q", got.TamperedFiles())
	}
	if !strings.Contains(got.Suspended, ".git/config") || !strings.Contains(got.Suspended, "I have looked") || strings.Contains(got.Suspended, root) {
		t.Errorf("suspended: %q", got.Suspended)
	}
	if !errors.Is(workspace.GitHeld(root), workspace.ErrGitHeld) || !errors.Is(workspace.GitHeld(root+".worktrees/reel-runs/r/tree"), workspace.ErrGitHeld) {
		t.Error("git is not held off the project and the trees beside it")
	}
	// Another daemon reads it from the store.
	workspace.ReleaseGit(root)
	h.must(h.engine.HoldStored(h.ctx))
	if workspace.GitHeld(root) == nil {
		t.Error("a restart lets git in")
	}
	h.must(h.engine.Looked(h.ctx, h.project))
	if got = h.projectNow(); got.Tampered != "" || got.Suspended == "" || workspace.GitHeld(root) != nil {
		t.Errorf("after a look: %+v, %v", got, workspace.GitHeld(root))
	}
}
