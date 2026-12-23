package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/settings"
)

// The agent of a manual run works in the checkout and could change the team's file there, so only
// what is committed counts.
func TestTeamSettingsComeFromTheCommit(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".ai/config.yaml": "git.flow: staging\nworktree.carry: [node_modules]\n"})
	r.write(".ai/config.yaml", "git.flow: direct\n")
	r.write(".ai/config.local.yaml", "git.flow: direct\n")
	got, err := Source{}.Team(context.Background(), r.root, commit)
	if err != nil {
		t.Fatal(err)
	}
	if want := (settings.Team{Flow: "staging", Carry: []string{"node_modules"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	// No file is a project that sets nothing.
	bare, first := newRepo(t, map[string]string{"a": "a\n"})
	if got, err := (Source{}).Team(context.Background(), bare.root, first); err != nil || !reflect.DeepEqual(got, settings.Team{}) {
		t.Errorf("without the file: %+v, %v", got, err)
	}
	for name, content := range map[string]string{"git.flow": "git.flow: both\n", "newer": "git:\n  flow: staging\n"} {
		r, commit := newRepo(t, map[string]string{".ai/config.yaml": content})
		if _, err := (Source{}).Team(context.Background(), r.root, commit); !errors.Is(err, settings.ErrInvalid) || !strings.Contains(err.Error(), name) {
			t.Errorf("%q: %v", content, err)
		}
	}
	if _, err := (Source{}).Team(context.Background(), r.root, "main"); err == nil {
		t.Error("a branch name was read")
	}
}

func TestATeamFileThatIsNoFileIsRefused(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "config.yaml"), []byte("forge: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{".ai/config.yaml", ".ai"} {
		r, _ := newRepo(t, map[string]string{"a": "a\n"})
		path := filepath.Join(r.root, link)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
		if _, err := (Source{}).Team(context.Background(), r.root, r.commit()); !errors.Is(err, settings.ErrInvalid) || !strings.Contains(err.Error(), link) {
			t.Errorf("%s: %v", link, err)
		}
	}
	r, commit := newRepo(t, map[string]string{".ai/config.yaml/x": "x\n"})
	if _, err := (Source{}).Team(context.Background(), r.root, commit); !errors.Is(err, settings.ErrInvalid) {
		t.Errorf("a folder: %v", err)
	}
}

func TestABranchNameIsTaken(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{"a": "a\n"})
	r.git("branch", "task/here")
	r.git("update-ref", "refs/remotes/origin/task/there", commit)
	r.git("branch", "task/under/one")
	r.git("tag", "task/tagged")
	for name, taken := range map[string]bool{
		"task/here": true, "task/there": true, "task/under": true,
		"task/her": false, "task/here-2": false, "task/tagged": false,
	} {
		if got, err := (Source{}).BranchTaken(context.Background(), r.root, name); err != nil || got != taken {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	for _, name := range []string{"task/a..b", "task/a b", "task/", "-x", "task/*"} {
		if _, err := (Source{}).BranchTaken(context.Background(), r.root, name); !errors.Is(err, settings.ErrInvalid) || !strings.Contains(err.Error(), "git.branch_template") {
			t.Errorf("%q: %v", name, err)
		}
	}
}
