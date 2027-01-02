package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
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
	if want := (settings.Team{Flow: "staging", Carry: []string{"node_modules"}, Profiles: []string{"generic"}}); !reflect.DeepEqual(got, want) {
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

// The project's scripts and their limit are the team's: a person's own file names none.
func TestAPersonsOwnScriptsAreNotRead(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".ai/config.yaml": "hooks.ready: [team.sh]\nhooks.timeout: 2m\n"})
	r.write(".ai/config.local.yaml", "hooks.ready: []\nhooks.ship: [mine.sh]\nhooks.timeout: 0\n")
	got, err := Source{}.Team(context.Background(), r.root, commit)
	if err != nil || !slices.Equal(got.HooksReady, []string{"team.sh"}) || got.HooksShip != nil || got.HooksTimeout != "2m" {
		t.Errorf("%+v, %v", got, err)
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

// A base the autopilot fetched is in Reel's copy alone, and the team's file is read there, by the run
// and by the page, as the process is. Branch names stay the person's.
func TestTheTeamsFileIsReadFromReelsCopy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mine, _ := newRepo(t, map[string]string{"a": "a\n"})
	theirs, commit := newRepo(t, map[string]string{".ai/config.yaml": "git.flow: staging\n"})
	theirs.git("branch", "task/theirs")
	s := Source{Copies: Copies{Dir: t.TempDir()}}
	if err := os.Rename(theirs.root, s.Copies.Of(mine.root)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Team(ctx, mine.root, commit); err != nil || got.Flow != "staging" {
		t.Errorf("%+v, %v", got, err)
	}
	if has, err := s.HasTeamFile(ctx, mine.root, commit); err != nil || !has {
		t.Errorf("for the page: %v, %v", has, err)
	}
	if taken, err := s.BranchTaken(ctx, mine.root, "task/theirs"); err != nil || taken {
		t.Errorf("a branch of the copy's: %v, %v", taken, err)
	}
}

func TestTheTipsOfABranchAndWhatTheDefaultBranchHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, base := newRepo(t, map[string]string{"a": "a\n"})
	r.write("b", "b\n")
	merged := r.commit()
	r.write("c", "c\n")
	main := r.commit()
	r.git("checkout", "-q", "--detach", base)
	r.write("d", "d\n")
	apart := r.commit()
	r.git("branch", "spec/reel", merged)
	r.git("update-ref", "refs/remotes/origin/spec/reel", apart)
	r.git("branch", "spec/reel-two", apart)
	r.git("branch", "spec/under/one", apart)
	r.git("checkout", "-q", "spec/reel")
	linked := filepath.Join(t.TempDir(), "a b")
	r.git("worktree", "add", "-q", linked, "spec/under/one")
	if tips, err := (Source{}).BranchTips(ctx, linked, "spec/reel"); err != nil || len(tips) == 0 || !tips[0].CheckedOut {
		t.Errorf("of the main checkout, asked from a linked one: %+v, %v", tips, err)
	}
	tips, err := (Source{}).BranchTips(ctx, r.root, "spec/reel")
	want := []nodes.Tip{{Name: "spec/reel", Commit: merged, CheckedOut: true}, {Name: "spec/reel", Commit: apart, Fetched: true}}
	if err != nil || !slices.Equal(tips, want) {
		t.Errorf("%+v, %v", tips, err)
	}
	if tips, err := (Source{}).BranchTips(ctx, r.root, "spec/under"); err != nil || len(tips) != 1 || tips[0].Name != "spec/under/one" || !tips[0].CheckedOut {
		t.Errorf("below the name: %+v, %v", tips, err)
	}
	for tip, want := range map[string]bool{merged: true, main: true, apart: false, strings.Repeat("1", 40): false} {
		if in, err := (Source{}).Contains(ctx, r.root, main, tip); err != nil || in != want {
			t.Errorf("%s: %v, %v", tip, in, err)
		}
	}
	mine, _ := newRepo(t, map[string]string{"a": "mine\n"})
	s := Source{Copies: Copies{Dir: t.TempDir()}}
	if err := os.Rename(r.root, s.Copies.Of(mine.root)); err != nil {
		t.Fatal(err)
	}
	for tip, want := range map[string]bool{merged: true, apart: false} {
		if in, err := s.Contains(ctx, mine.root, main, tip); err != nil || in != want {
			t.Errorf("in the copy %s: %v, %v", tip, in, err)
		}
	}
	if _, err := s.Contains(ctx, mine.root, strings.Repeat("2", 40), merged); err == nil {
		t.Error("a default branch that is nowhere holds nothing and says nothing")
	}
}
