// Command reel-build places a build of Reel in a data directory, for "make next" and "make stable".
// It builds origin's main in a clone of its own, so that nothing uncommitted gets in, checks it and,
// as its last act, puts the finished folder among the builds. A running Reel is not touched.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
)

const usage = "Usage: reel-build next|stable [--data DIR]\n"

// macTests are the packages with tests that Linux does not run, so the check on GitHub says nothing of them.
var macTests = []string{"./adapters/runtime/claude-code/...", "./adapters/sandbox/...", "./adapters/trees/...", "./adapters/secrets/...", "./adapters/desktop/...", "./cmd/reel/..."}

// check is the name of the check on GitHub that a build waits for.
const check = "checks"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.Getwd()
	if err == nil {
		err = run(ctx, os.Args[1:], maker{repo: dir, run: command, out: os.Stdout})
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "reel-build: %v\n", err)
		os.Exit(1)
	}
}

// command runs a program in dir. Its standard output is returned, and both go to out where it is
// given.
func command(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	if out != nil {
		c.Stdout, c.Stderr = out, out
		return nil, c.Run()
	}
	said, err := c.Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) && len(failed.Stderr) > 0 {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(failed.Stderr)))
	}
	return said, err
}

type maker struct {
	// repo is Reel's repository, where the command is run.
	repo string
	run  func(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error)
	out  io.Writer
}

func run(ctx context.Context, args []string, m maker) error {
	if len(args) == 0 || args[0] != "next" && args[0] != "stable" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	data := flags.String("data", "", "")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New(usage)
	}
	var err error
	if *data == "" {
		*data, err = sqlite.DefaultDir()
	} else {
		*data, err = filepath.Abs(*data)
	}
	if err != nil {
		return err
	}
	return m.place(ctx, local.Folder{Data: *data}, args[0] == "stable")
}

// place builds origin's main where it is not built yet, runs the checks it has not passed yet and
// puts it among the builds. The first stable build becomes the current one.
func (m maker) place(ctx context.Context, folder local.Folder, stable bool) error {
	has := func() (bool, error) {
		_, ok, err := folder.Load()
		return ok, err
	}
	if stable {
		if ok, err := has(); err != nil || ok {
			return errors.Join(err, errorIf(ok, folder.State()+" is there: switch builds with the button on This Mac"))
		}
	}
	if err := os.MkdirAll(folder.Builds(), 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "reel-build")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	clone := filepath.Join(work, "reel")
	origin, err := m.run(ctx, m.repo, nil, "git", "remote", "get-url", "origin")
	if err != nil {
		return fmt.Errorf("the address of origin cannot be read: %w", err)
	}
	if _, err := m.run(ctx, work, nil, "git", "clone", "--quiet", "--depth", "1", "--branch", "main", strings.TrimSpace(string(origin)), clone); err != nil {
		return fmt.Errorf("origin's main cannot be cloned: %w", err)
	}
	said, err := m.run(ctx, clone, nil, "git", "show", "-s", "--format=%H %cI", "HEAD")
	if err != nil {
		return err
	}
	commit, when, _ := strings.Cut(strings.TrimSpace(string(said)), " ")
	at, err := time.Parse(time.RFC3339, when)
	if err != nil {
		return fmt.Errorf("the time of the commit %s cannot be read: %w", commit, err)
	}

	// A build that is there already is not built again: only what it has not passed is asked anew.
	b, err := folder.Read(commit)
	_, missing := folder.Program(commit)
	there := err == nil && missing == nil
	if !there {
		b = builds.Build{Commit: commit, At: at.UTC()}
	}
	staged := filepath.Join(folder.Builds(), ".partial-"+commit)
	// The tests of this Mac want the page and the notification program built, as CI and a build have them.
	if !there || b.Mac != builds.Passed {
		fmt.Fprintf(m.out, "Building %s\n", commit)
		if _, err := m.run(ctx, clone, m.out, "make", "build"); err != nil {
			return fmt.Errorf("%s cannot be built: %w", commit, err)
		}
	}
	if !there {
		if err := os.RemoveAll(staged); err != nil {
			return err
		}
		if err := os.Mkdir(staged, 0o700); err != nil {
			return err
		}
		defer os.RemoveAll(staged)
		if err := move(filepath.Join(clone, "bin", "reel"), filepath.Join(staged, "reel")); err != nil {
			return err
		}
	}
	if b.GitHub != builds.Passed {
		b.GitHub = m.github(ctx, commit)
	}
	if b.Mac != builds.Passed {
		b.Mac = builds.Passed
		if !m.tested(ctx, clone) {
			b.Mac = builds.Failed
		}
		// A test that was interrupted says nothing of the build.
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	for _, what := range builds.Missing(b) {
		fmt.Fprintf(m.out, "%s: %s\n", commit, what)
	}
	if stable && len(builds.Missing(b)) > 0 {
		return errors.New("the first build has to have passed its checks: run `make stable` again once it has")
	}
	if there {
		if err := local.Describe(folder.Dir(commit), b); err != nil {
			return err
		}
	} else {
		if err := local.Describe(staged, b); err != nil {
			return err
		}
		if err := prune(folder, b); err != nil {
			fmt.Fprintf(m.out, "old builds are not removed: %v\n", err)
		}
		// What is left of a build of this commit that was not whole.
		if err := os.RemoveAll(folder.Dir(commit)); err != nil {
			return err
		}
		if err := local.Sync(filepath.Join(staged, "reel")); err != nil {
			return err
		}
		// The last act: from here the build is offered.
		if err := os.Rename(staged, folder.Dir(commit)); err != nil {
			return err
		}
	}
	if !stable {
		fmt.Fprintf(m.out, "%s is among the builds. Switch to it on This Mac.\n", commit)
		return nil
	}
	unlock, err := folder.LockParent()
	if err != nil {
		return err
	}
	defer unlock()
	if ok, err := has(); err != nil || ok {
		return errors.Join(err, errorIf(ok, folder.State()+" is there: switch builds with the button on This Mac"))
	}
	if err := folder.Save(builds.State{Current: commit}); err != nil {
		return err
	}
	fmt.Fprintf(m.out, "%s is stable. `reel serve` runs it from now on; a Reel that runs goes on until it is stopped.\n", commit)
	return nil
}

// sayEvery is how often the tests of this Mac say what still runs.
const sayEvery = 30 * time.Second

// tested runs the tests of this Mac side by side and reports whether all passed. They take minutes, so
// it says what it waits for; what a set printed is shown once it is over, and only where it failed.
func (m maker) tested(ctx context.Context, clone string) (passed bool) {
	type ending struct {
		set  string
		said *bytes.Buffer
		err  error
	}
	began := time.Now()
	left := slices.Clone(macTests)
	fmt.Fprintf(m.out, "Testing on this Mac, which takes several minutes: %s\n", strings.Join(left, " "))
	ended := make(chan ending, len(left))
	for _, set := range left {
		go func() {
			said := &bytes.Buffer{}
			_, err := m.run(ctx, clone, said, "go", "test", set)
			ended <- ending{set, said, err}
		}()
	}
	still := time.NewTicker(sayEvery)
	defer still.Stop()
	passed = true
	for len(left) > 0 {
		took := func() time.Duration { return time.Since(began).Round(time.Second) }
		select {
		case e := <-ended:
			left = slices.DeleteFunc(left, func(set string) bool { return set == e.set })
			if e.err == nil {
				fmt.Fprintf(m.out, "passed after %s: %s\n", took(), e.set)
				continue
			}
			passed = false
			fmt.Fprintf(m.out, "%sfailed after %s: %s: %v\n", e.said, took(), e.set, e.err)
		case <-still.C:
			fmt.Fprintf(m.out, "still testing after %s: %s\n", took(), strings.Join(left, " "))
		}
	}
	return passed
}

func errorIf(is bool, why string) error {
	if is {
		return errors.New(why)
	}
	return nil
}

// prune removes the builds that are kept no longer, the new one counted among them.
func prune(folder local.Folder, new builds.Build) error {
	list, err := folder.List()
	if err != nil {
		return err
	}
	state, _, err := folder.Load()
	if err != nil {
		return err
	}
	return folder.Prune(builds.Kept(state, append(list, new)))
}

// move renames a file, or copies it where the two are on different disks.
func move(from, to string) error {
	err := os.Rename(from, to)
	if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fs.FileMode(0o700))
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// github is what the check on GitHub came to for exactly this commit. Where GitHub cannot be asked,
// or has not finished, it is unknown, never passed. It asks as this clone's own account.
func (m maker) github(ctx context.Context, commit string) builds.Check {
	said, err := m.run(ctx, m.repo, nil, filepath.Join(m.repo, ".ai", "scripts", "jig"), "gh", "api",
		"repos/{owner}/{repo}/commits/"+commit+"/check-runs?check_name="+check+"&per_page=100")
	var answer struct {
		Runs []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Head       string `json:"head_sha"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	if err == nil {
		err = json.Unmarshal(said, &answer)
	}
	if err != nil {
		fmt.Fprintf(m.out, "GitHub cannot be asked: %v\n", err)
		return builds.Unknown
	}
	runs := answer.Runs[:0]
	for _, r := range answer.Runs {
		if r.Name == check && r.Head == commit {
			runs = append(runs, r)
		}
	}
	if len(runs) == 0 {
		return builds.Unknown
	}
	// A check that was run again counts by its newest run.
	newest := runs[0]
	for _, r := range runs[1:] {
		if r.ID > newest.ID {
			newest = r
		}
	}
	switch {
	case newest.Status != "completed":
		return builds.Unknown
	case newest.Conclusion == "success":
		return builds.Passed
	}
	return builds.Failed
}
