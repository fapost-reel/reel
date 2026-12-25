package docker

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

// proc is one process of an invented /proc.
type proc struct{ environ, cwd, state string }

const (
	token     = "attempt-1-WORD"
	runFolder = "/shared/httpd/shop.worktrees/reel-runs/r1"
)

// swept runs the sweep over an invented /proc, as Jig's test does: kill only writes the signal down,
// and takes the process away where takes says so.
func swept(t *testing.T, procs map[string]proc, takes, mode, token, folder string) (answer string, signals []string) {
	t.Helper()
	dir := real(t)
	root := filepath.Join(dir, "proc")
	for pid, p := range procs {
		at := filepath.Join(root, pid)
		put(t, filepath.Join(at, "environ"), "X=1\x00"+p.environ+"\x00")
		state := p.state
		if state == "" {
			state = "S (sleeping)"
		}
		put(t, filepath.Join(at, "status"), "Name:\tsh\nState:\t"+state+"\n")
		if err := os.Symlink(p.cwd, filepath.Join(at, "cwd")); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(dir, "signals")
	prelude := `kill() { echo "$1 $2" >> "` + log + `"; case "` + takes + `" in *"$1"*) rm -rf "` + root + `/$2" ;; esac; }
sleep() { :; }
`
	script := prelude + strings.ReplaceAll(sweepScript, "/proc", root)
	out, err := exec.Command("/bin/sh", "-c", script, "sh", token, folder, mode).Output()
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(log)
	if len(content) > 0 {
		signals = strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	}
	return strings.TrimSuffix(string(out), "\n"), signals
}

func TestTheSweepEndsTheExactMarkAndTheRunsFolderAlone(t *testing.T) {
	t.Parallel()
	procs := map[string]proc{
		"10": {environ: mark + "=" + token, cwd: "/elsewhere"},
		"11": {environ: mark + "=" + token + "2", cwd: "/elsewhere"},
		"12": {environ: "OTHER_" + mark + "=" + token, cwd: "/elsewhere"},
		"13": {environ: "X=" + mark + "=" + token, cwd: "/elsewhere"},
		"14": {environ: "", cwd: runFolder + "/tree/public"},
		"15": {environ: "", cwd: runFolder + "0/tree"},
		"16": {environ: "", cwd: runFolder},
		"17": {environ: "", cwd: "/shared/httpd/shop"},
		"18": {environ: mark + "=" + token, cwd: "/elsewhere", state: "Z (zombie)"},
	}
	answer, signals := swept(t, procs, "-TERM", "end", token, runFolder)
	slices.Sort(signals)
	if want := []string{"-TERM 10", "-TERM 14", "-TERM 16"}; answer != "0" || !slices.Equal(signals, want) {
		t.Errorf("%q %v", answer, signals)
	}
	// The project's own folder: no folder is handed over, and what a person runs there lives.
	answer, signals = swept(t, procs, "-TERM", "end", token, "")
	if want := []string{"-TERM 10"}; answer != "0" || !slices.Equal(signals, want) {
		t.Errorf("by the mark alone: %q %v", answer, signals)
	}
	// Root's pass goes by the folder alone: no environment counts.
	answer, signals = swept(t, procs, "-TERM", "end", "", runFolder)
	slices.Sort(signals)
	if want := []string{"-TERM 14", "-TERM 16"}; answer != "0" || !slices.Equal(signals, want) {
		t.Errorf("by the folder alone: %q %v", answer, signals)
	}
	if answer, signals = swept(t, procs, "-TERM", "list", token, ""); answer != "1" || signals != nil {
		t.Errorf("list: %q %v", answer, signals)
	}
}

func TestTheSweepKillsWhatIgnoresTermAndSaysWhatStays(t *testing.T) {
	t.Parallel()
	one := map[string]proc{"10": {environ: mark + "=" + token, cwd: "/elsewhere"}}
	answer, signals := swept(t, one, "-KILL", "end", token, "")
	if answer != "0" || !slices.Equal(signals, []string{"-TERM 10", "-KILL 10"}) {
		t.Errorf("%q %v", answer, signals)
	}
	// What never goes is counted as left, and the wait for it ends.
	if answer, _ = swept(t, one, "-NONE", "end", token, ""); answer != "1" {
		t.Errorf("%q", answer)
	}
}

// Stop answers that nothing is left only where Docker said so.
func TestStopSaysStoppedOnlyWithProof(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		set     func(f *fake)
		stopped bool
	}{
		"nothing left":       {set: func(*fake) {}, stopped: true},
		"a leftover":         {set: func(f *fake) { f.set("sweep-devilbox", "1\n") }},
		"a leftover of root": {set: func(f *fake) { f.set("sweep-0", "2\n") }},
		"no number":          {set: func(f *fake) { f.set("sweep-devilbox", "MYSQL_PASSWORD=lantern\n") }},
		"an empty answer":    {set: func(f *fake) { f.set("sweep-devilbox", "") }},
		"the search fails":   {set: func(f *fake) { f.set("sweep-fails", "") }},
		"Docker is silent":   {set: func(f *fake) { f.set("down", "") }},
		"paused":             {set: func(f *fake) { f.box(boxID, described{state: "paused"}) }},
		"stopped":            {set: func(f *fake) { f.box(boxID, described{state: "stopped"}) }, stopped: true},
		"gone":               {set: func(f *fake) { _ = os.RemoveAll(filepath.Join(f.dir, "containers", boxID)) }, stopped: true},
		"started again since": {set: func(f *fake) {
			f.box(boxID, described{started: "2026-12-25T12:00:00Z"})
			f.set("sweep-fails", "")
		}, stopped: true},
	} {
		f := newFake(t)
		d := f.docker()
		folder, box := f.tree(d, placedTree)
		f.started(d, workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Placed: true, Args: []string{"true"}})
		c.set(f)
		// As after a restart of Reel: what was written down is all there is.
		restarted := f.docker()
		err := restarted.Stop(ctx, "attempt-1")
		if c.stopped != (err == nil) || err != nil && !errors.Is(err, workspace.ErrAlive) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "lantern") {
			t.Errorf("%s: the answer is quoted: %v", name, err)
		}
		_, statErr := os.Stat(restarted.recordPath("attempt-1"))
		if kept := statErr == nil; kept == c.stopped {
			t.Errorf("%s: the record is kept: %v", name, kept)
		}
	}
}

// Both searches of a placed tree, and only the first for the project's own folder.
func TestRootSearchesAPlacedTreeAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, placed := range []bool{true, false} {
		f := newFake(t)
		d := f.docker()
		rel, folderArg := "shop", ""
		if placed {
			rel, folderArg = placedTree, "/shared/httpd/shop.worktrees/reel-runs/run-1"
		}
		folder, box := f.tree(d, rel)
		f.started(d, workspace.ContainerCommand{Attempt: "attempt-1", In: box, Folder: folder, Placed: placed, Args: []string{"true"}})
		if err := d.Stop(ctx, "attempt-1"); err != nil {
			t.Fatal(err)
		}
		var passes []string
		for _, call := range f.calls() {
			if i := slices.Index(call, "end"); i >= 0 {
				// The user, the folder handed over and whether the token is.
				passes = append(passes, call[slices.Index(call, "-u")+1]+" "+call[i-1]+" "+map[bool]string{true: "token", false: "none"}[call[i-2] != ""])
			}
		}
		want := []string{"devilbox " + folderArg + " token"}
		if placed {
			want = append(want, "0 "+folderArg+" none")
		}
		if !slices.Equal(passes, want) {
			t.Errorf("placed %v: %q", placed, passes)
		}
	}
}

// Where nothing was started in a container, Docker is not asked.
func TestAnAttemptThatStartedNothingCostsNoQuestion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake(t)
	for _, attempt := range []string{"attempt-1", "main-ABC", "../x"} {
		if err := f.docker().Stop(ctx, attempt); err != nil {
			t.Error(err)
		}
		if alive, err := f.docker().Alive(ctx, attempt); alive || err != nil {
			t.Error(alive, err)
		}
	}
	if calls := f.calls(); calls != nil {
		t.Errorf("asked %q", calls)
	}
}
