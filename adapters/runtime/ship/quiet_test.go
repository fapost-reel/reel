package ship

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/reach"
)

// What the person's repository names to be run does not run while a run's commit is put there.
func TestAShipStartsNoProgramOfThePersonsFolder(t *testing.T) {
	// git 2.54 also runs a hook the settings name, where this machine has it.
	if found, err := exec.Command("/usr/bin/xcrun", "--find", "git").Output(); err == nil {
		t.Setenv("PATH", filepath.Dir(strings.TrimSpace(string(found)))+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	w := newWorld(t)
	req := w.simple()
	req.Run.Reach = reach.Commit

	dir := t.TempDir()
	plantedAt, mark := filepath.Join(dir, "program"), filepath.Join(dir, "ran")
	if err := os.WriteFile(plantedAt, []byte("#!/bin/sh\necho ran >> '"+mark+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ran := func() bool { return os.Remove(mark) == nil }
	// A commit with a signature, on a branch of its own.
	signed := "tree " + git(t, w.person, "rev-parse", "HEAD^{tree}") + "\nauthor a <a@example.invalid> 1700000000 +0000\n" +
		"committer a <a@example.invalid> 1700000000 +0000\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n aGVsbG8=\n -----END PGP SIGNATURE-----\n\nsigned\n"
	commit, err := tryGit(w.person, signed, "hash-object", "-t", "commit", "-w", "--stdin")
	if err != nil {
		t.Fatal(commit, err)
	}
	git(t, w.person, "update-ref", "refs/heads/signed", strings.TrimSpace(commit))
	included := filepath.Join(dir, "included")
	if err := os.WriteFile(included, []byte("[filter \"y\"]\n\tclean = "+plantedAt+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	write(t, w.person, ".git/info/attributes", "code.go filter=x\n")
	for _, setting := range [][2]string{
		{"include.path", included}, {"filter.x.clean", plantedAt}, {"filter.x.process", plantedAt},
		{"log.showSignature", "true"}, {"gpg.program", plantedAt},
		{"remote.o.url", w.node}, {"remote.o.promisor", "true"}, {"remote.o.uploadpack", plantedAt},
		{"hook.x.command", plantedAt}, {"hook.x.event", "reference-transaction"},
	} {
		git(t, w.person, "config", setting[0], setting[1])
	}
	// The controls: git that reads the folder's settings starts it. Without the helper's own -c,
	// which would hide nothing here.
	used, err := program()
	if err != nil {
		t.Fatal(err)
	}
	plain := func(args ...string) {
		cmd := exec.Command(used, append([]string{"-C", w.person}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0"}
		_ = cmd.Run()
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(w.person, "code.go"), later, later); err != nil {
		t.Fatal(err)
	}
	for _, control := range [][]string{{"status"}, {"log", "-1", "signed"}, {"cat-file", "-e", strings.Repeat("1", 40)}} {
		if plain(control...); !ran() {
			t.Fatalf("the control of git %v starts nothing", control)
		}
	}
	if plain("update-ref", "refs/heads/control", "HEAD"); !ran() {
		t.Log("no git here runs a hook of the settings: it takes 2.54 or later")
	}

	result, _ := run(t, w.ship, req)
	pr := completed(t, result)
	if ran() {
		t.Error("a program of the folder ran")
	}
	if got := git(t, w.person, "-c", "hook.x.enabled=false", "rev-parse", "refs/heads/"+branch); got != pr.Commit {
		t.Errorf("the branch holds %s, not %s", got, pr.Commit)
	}
}

func TestOnlyNamedCommandsRunInAPersonsFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	program, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		repo repo
		args []string
	}{
		{source(program, w.person), []string{"status"}},
		{source(program, w.person), []string{"log", "-1"}},
		{source(program, w.person), []string{"-c", "core.quotePath=true", "diff"}},
		{source(program, w.person), []string{"--literal-pathspecs", "fetch"}},
		{person(program, w.person), []string{"rev-parse", "HEAD"}},
		{person(program, w.person), nil},
	} {
		if _, err := c.repo.run(context.Background(), nil, append(c.args, "")...); err == nil || !strings.Contains(err.Error(), "is not run in a person's folder") {
			t.Errorf("%v: %v", c.args, err)
		}
	}
	if _, err := source(program, w.person).run(context.Background(), nil, "rev-parse", "HEAD"); err != nil {
		t.Error(err)
	}
}
