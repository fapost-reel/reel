// Command reel-build places a build of Reel in a data directory, for "make next" and "make stable",
// keeps a next built from origin's main running, for "make follow", and in CI tags a release. It
// builds in a clone of its own, so that nothing uncommitted gets in: origin's main for next, the
// newest release for stable. It checks a build for stable and, as its last act, puts the finished
// folder among the builds. A Reel that runs is not touched, but for the next that "follow" started.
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
	"sync"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/forge/github"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/forge"
)

const usage = "Usage: reel-build next|stable|main [--data DIR]\n" +
	"       reel-build follow [--data DIR] [--beside DIR] [--port N] [--work DIR] [--no-open]\n" +
	"       reel-build tag --checked SHA\n"

// check is the name of the check on GitHub that a build waits for.
const check = "checks"

func main() {
	// SIGHUP too: a build runs in a group of its own, which a terminal that closes does not reach.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// The first signal ends the command cleanly, a second one ends the process.
	context.AfterFunc(ctx, stop)
	dir, err := os.Getwd()
	if err == nil {
		err = run(ctx, os.Args[1:], maker{repo: dir, run: command, out: os.Stdout, forge: &github.Forge{}})
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "reel-build: %v\n", err)
		os.Exit(1)
	}
}

// stopWait is how long what a program that was stopped started is waited for.
var stopWait = 10 * time.Second

// command runs a program in dir. Its standard output is returned, and both go to out where it is
// given. A program whose output goes there, a build or a test, runs in a group of processes of its
// own: stopping it stops what it started too, npm and go among them, not make alone. One that
// answers stays in the terminal's group, so that git and ssh may ask there.
func command(ctx context.Context, dir string, out io.Writer, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	c.WaitDelay = stopWait
	if out != nil {
		c.Stdout, c.Stderr = out, out
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
		err := c.Run()
		if ctx.Err() != nil && c.Process != nil {
			// What did not end by then.
			_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
		return nil, err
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
	// forge asks GitHub, and says how git signs in there.
	forge *github.Forge
}

func run(ctx context.Context, args []string, m maker) error {
	if len(args) > 0 && args[0] == "tag" {
		flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		checked := flags.String("checked", "", "")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *checked == "" {
			return errors.New(usage)
		}
		return m.tag(ctx, *checked)
	}
	if len(args) > 0 && args[0] == "follow" {
		f, err := newFollower(args[1:], m)
		if err != nil {
			return err
		}
		return f.follow(ctx)
	}
	if len(args) == 0 || args[0] != "next" && args[0] != "stable" && args[0] != "main" {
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
	if args[0] == "main" {
		return m.placeMain(ctx, local.Folder{Data: *data})
	}
	return m.place(ctx, local.Folder{Data: *data}, args[0] == "stable")
}

// inClone clones origin's main, with its history or only its tip, for as long as do takes.
func (m maker) inClone(ctx context.Context, history bool, do func(clone string) error) error {
	work, err := os.MkdirTemp("", "reel-build")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	clone, err := m.clone(ctx, work, history)
	if err != nil {
		return err
	}
	return do(clone)
}

// place builds origin's main, or for stable the newest release, where it is not built yet, runs the
// checks it has not passed yet and puts it among the builds. The first stable build becomes the
// current one. Next is quick: it runs no tests of this Mac, which "make stable" does.
func (m maker) place(ctx context.Context, folder local.Folder, stable bool) error {
	return m.inClone(ctx, stable, func(clone string) error {
		if !stable {
			said, err := m.git(ctx, clone, "show", "-s", "--format=%H %cI", "HEAD")
			if err != nil {
				return err
			}
			commit, when, _ := strings.Cut(said, " ")
			at, err := readTime(commit, when)
			if err != nil {
				return err
			}
			return m.put(ctx, folder, clone, builds.Build{Commit: commit, At: at})
		}
		r, err := m.newest(ctx, clone)
		if err != nil {
			return err
		}
		if done, err := m.standing(folder, r); done || err != nil {
			return err
		}
		if _, err := m.git(ctx, clone, "checkout", "--quiet", "--detach", r.commit); err != nil {
			return err
		}
		return m.put(ctx, folder, clone, builds.Build{Commit: r.commit, At: r.at, Release: &builds.Release{Version: r.version, News: r.news}})
	})
}

// put builds what the clone holds and puts it among the builds: a release for stable, a commit of main that passed its check for a
// Mac on main, else a build for next.
func (m maker) put(ctx context.Context, folder local.Folder, clone string, want builds.Build) error {
	commit, stable := want.Commit, want.Release != nil
	if err := os.MkdirAll(folder.Builds(), 0o700); err != nil {
		return err
	}

	// A build that is there already is not built again: only what it has not passed is asked anew.
	b, err := folder.Read(commit)
	_, missing := folder.Program(commit)
	there := err == nil && missing == nil
	if !there {
		b = builds.Build{Commit: commit, At: want.At}
	}
	if want.Main != nil {
		b.Main, b.GitHub = want.Main, builds.Passed
	}
	var staged string
	if !there && !stable {
		b.Mac = builds.Unknown
	}
	// The tests of this Mac want the page and the notification program built, as CI and a build have them.
	if !there || stable && b.Mac != builds.Passed {
		fmt.Fprintf(m.out, "Building %s\n", commit)
		if _, err := m.run(ctx, clone, m.out, "make", "build"); err != nil {
			return fmt.Errorf("%s cannot be built: %w", commit, err)
		}
	}
	if !there {
		// A folder of this run's own: another run of the same commit may be under way.
		if staged, err = os.MkdirTemp(folder.Builds(), ".partial-"+commit+"-"); err != nil {
			return err
		}
		defer os.RemoveAll(staged)
		if err := move(filepath.Join(clone, "bin", "reel"), filepath.Join(staged, "reel")); err != nil {
			return err
		}
	}
	if stable && b.Mac != builds.Passed {
		b.Mac = builds.Passed
		if !m.tested(ctx, clone) {
			b.Mac = builds.Failed
		}
		// A test that was interrupted says nothing of the build.
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	// Asked last: in the minutes of the tests the check on GitHub may have ended.
	if b.GitHub != builds.Passed {
		b.GitHub = m.github(ctx, commit)
	}
	if stable {
		b.Release = want.Release
	}

	dir := folder.Dir(commit)
	if !there {
		if err := describe(staged, b); err != nil {
			return err
		}
		if err := prune(folder, b); err != nil {
			fmt.Fprintf(m.out, "old builds are not removed: %v\n", err)
		}
		if err := local.Sync(filepath.Join(staged, "reel")); err != nil {
			return err
		}
		// The last act: from here the build is offered.
		if err := os.Rename(staged, dir); err != nil {
			// Another run put this commit there meanwhile, whose folder stays; or what is left there
			// is no whole build.
			_, failed := folder.Read(commit)
			_, missing := folder.Program(commit)
			if there = failed == nil && missing == nil; !there {
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
				if err := os.Rename(staged, dir); err != nil {
					return err
				}
			}
		}
	}
	if there {
		// What another run found passed meanwhile stays passed.
		if other, err := folder.Read(commit); err == nil {
			if other.GitHub == builds.Passed {
				b.GitHub = builds.Passed
			}
			// Next tested nothing, so what stands is what counts.
			if other.Mac == builds.Passed || !stable {
				b.Mac = other.Mac
			}
		}
		if err := describe(dir, b); err != nil {
			return err
		}
	}
	if want.Main != nil {
		for _, what := range builds.MissingOfMain(b) {
			fmt.Fprintf(m.out, "%s: %s\n", commit, what)
		}
		if b.Mac != builds.Passed && b.Mac != builds.Failed {
			fmt.Fprintf(m.out, "%s: the tests on this Mac were not run\n", commit)
		}
		fmt.Fprintf(m.out, "%s is among the builds. Switch to it on This Mac.\n", commit)
		return nil
	}
	missed := builds.Missing(b)
	if !stable && b.Mac != builds.Passed && b.Mac != builds.Failed {
		// The last of them is that of the tests, which next never runs.
		missed = append(missed[:len(missed)-1], "the tests on this Mac were not run: `make stable` runs them")
	}
	for _, what := range missed {
		fmt.Fprintf(m.out, "%s: %s\n", commit, what)
	}
	if !stable {
		fmt.Fprintf(m.out, "%s is among the builds: next runs it; stable takes only a release.\n", commit)
		return nil
	}
	return m.stand(folder, b)
}

// describe writes what the folder of a build says of it. Only "make stable" writes that it is a release, and only "make main" that it
// follows main; what the other wrote stays.
func describe(dir string, b builds.Build) error {
	err := local.Describe(dir, b)
	if err == nil && b.Release != nil {
		err = local.DescribeRelease(dir, *b.Release)
	}
	if err == nil && b.Main != nil {
		err = local.DescribeMain(dir, *b.Main)
	}
	return err
}

// stand says where a release that is among the builds stands, and makes the first one current.
func (m maker) stand(folder local.Folder, b builds.Build) error {
	name := builds.Number(b) + " (" + b.Commit[:min(len(b.Commit), 7)] + ")"
	passed := len(builds.Missing(b)) == 0
	state, ok, err := folder.Load()
	if err != nil {
		return err
	}
	if !ok {
		if !passed {
			return fmt.Errorf("%s is not stable until it has passed its checks: run `make stable` again once it has", name)
		}
		unlock, err := folder.LockParent()
		if err != nil {
			return err
		}
		defer unlock()
		if state, ok, err = folder.Load(); err != nil {
			return err
		}
		if !ok {
			if err := folder.Save(builds.State{Current: b.Commit}); err != nil {
				return err
			}
			fmt.Fprintf(m.out, "%s is stable. `reel serve` runs it from now on; a Reel that runs goes on until it is stopped: Ctrl+C in its terminal, or `reel login stop` for one started at login.\n", name)
			return nil
		}
	}
	switch {
	case state.Current == b.Commit:
		fmt.Fprintf(m.out, "%s is stable: the build that runs has its number now.\n", name)
	case !passed:
		return fmt.Errorf("%s is among the builds and cannot be switched to until it has passed its checks: run `make stable` again once it has", name)
	default:
		fmt.Fprintf(m.out, "%s is among the builds. Switch to it on This Mac.\n", name)
	}
	return nil
}

// sayEvery is how often the tests of this Mac say what they are at.
const sayEvery = 30 * time.Second

// tested runs the tests of this Mac and reports whether they passed. They take minutes, and Go says
// nothing of a package before it is over, so now and then it is said what they are at.
func (m maker) tested(ctx context.Context, clone string) bool {
	// The list is the Makefile's of the commit that is built. ALL=1 is the whole of it: without it
	// `make mac` runs what differs from origin's main, which in a release's clone is nothing. A Makefile
	// of before the variable ignores it.
	said, err := m.run(ctx, clone, nil, "make", "-n", "mac", "ALL=1")
	if err != nil {
		fmt.Fprintf(m.out, "The tests of this Mac cannot be listed: %v\n", err)
		return false
	}
	p := &progress{out: m.out, began: time.Now()}
	for _, word := range strings.Fields(string(said)) {
		if strings.HasPrefix(word, "./") {
			p.left = append(p.left, word)
		}
	}
	p.all = len(p.left)
	fmt.Fprintf(m.out, "Testing on this Mac, which takes several minutes: %s\n", strings.Join(p.left, " "))
	ended := make(chan error, 1)
	go func() {
		_, err := m.run(ctx, clone, p, "make", "mac", "ALL=1")
		ended <- err
	}()
	still := time.NewTicker(sayEvery)
	defer still.Stop()
	for {
		select {
		case err := <-ended:
			p.end(err)
			return err == nil
		case <-still.C:
			p.still()
		}
	}
}

// progress passes on what the tests print, a line at a time, and reads from it what they are at.
type progress struct {
	mu      sync.Mutex
	out     io.Writer
	partial []byte
	// left are the packages with no result yet. Go prints the results in the order of the list, so the
	// first of them is the one waited for.
	left []string
	all  int
	// began is when the tests began.
	began time.Time
}

func (p *progress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.partial = append(p.partial, b...)
	for {
		end := bytes.IndexByte(p.partial, '\n')
		if end < 0 {
			return len(b), nil
		}
		line := p.partial[:end+1]
		p.partial = p.partial[end+1:]
		p.read(string(line))
		if _, err := p.out.Write(line); err != nil {
			return 0, err
		}
	}
}

func (p *progress) read(line string) {
	if words := strings.Fields(line); len(words) > 1 && (words[0] == "ok" || words[0] == "FAIL" || words[0] == "?") {
		p.left = slices.DeleteFunc(p.left, func(folder string) bool {
			return strings.HasSuffix(words[1], strings.TrimSuffix(folder[1:], "/"))
		})
	}
}

func (p *progress) took() time.Duration { return time.Since(p.began).Round(time.Second) }

func (p *progress) still() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.left) > 0 {
		fmt.Fprintf(p.out, "still testing after %s: %s (%d of %d done)\n", p.took(), p.left[0], p.all-len(p.left), p.all)
	} else {
		fmt.Fprintf(p.out, "still testing after %s\n", p.took())
	}
}

func (p *progress) end(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.partial) > 0 {
		fmt.Fprintf(p.out, "%s\n", p.partial)
	}
	how := "passed"
	if err != nil {
		how = "failed"
	}
	fmt.Fprintf(p.out, "The tests of this Mac %s after %s\n", how, p.took())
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

// account is origin's repository on GitHub and the account this clone asks it as: the one that
// "git config reel.account" names, else the only one gh holds. Never the one gh has active.
func (m maker) account(ctx context.Context) (forge.Repository, string, error) {
	var none forge.Repository
	origin, err := m.git(ctx, m.repo, "remote", "get-url", "origin")
	if err != nil {
		return none, "", fmt.Errorf("the address of origin cannot be read: %w", err)
	}
	// The address is in no error: it may hold a password.
	r, ok, err := m.forge.Parse(ctx, origin)
	if err != nil || !ok {
		return none, "", errors.New("origin is no repository of GitHub")
	}
	account, err := m.git(ctx, m.repo, "config", "--local", "--default", "", "--get", "reel.account")
	if err != nil || account != "" {
		return r, account, err
	}
	logins, err := m.forge.Accounts(ctx, r)
	switch {
	case err != nil:
		return none, "", err
	case len(logins) == 0:
		return none, "", errors.New("gh holds no account of github.com: sign in with `gh auth login`")
	case len(logins) > 1:
		return none, "", fmt.Errorf("gh holds several accounts, %s: name the one of this clone with `git config reel.account <login>`", strings.Join(logins, ", "))
	}
	return r, logins[0], nil
}

// github is what the check on GitHub came to for exactly this commit. Where GitHub cannot be asked,
// or has not finished, it is unknown, never passed. It asks as this clone's own account.
func (m maker) github(ctx context.Context, commit string) builds.Check {
	var said []byte
	r, account, err := m.account(ctx)
	if err == nil {
		said, err = m.forge.CheckRuns(ctx, r, account, commit, check)
	}
	var status, conclusion string
	if err == nil {
		status, conclusion, err = newestRun(said, commit)
	}
	switch {
	case err != nil:
		fmt.Fprintf(m.out, "GitHub cannot be asked: %v\n", err)
		return builds.Unknown
	case status != "completed":
		return builds.Unknown
	case conclusion == "success":
		return builds.Passed
	}
	return builds.Failed
}

// checkRuns asks GitHub for the runs of the check on the commit with gh and the token of CI's job,
// which "tag" has: no account of a person is asked for there.
func (m maker) checkRuns(ctx context.Context, commit string) ([]byte, error) {
	return m.run(ctx, m.repo, nil, "gh", "api",
		"repos/{owner}/{repo}/commits/"+commit+"/check-runs?check_name="+check+"&per_page=100")
}

// newestRun is the state of the check on the commit in GitHub's answer: a check that was run again
// counts by its newest run. The status is "" where it has no run.
func newestRun(said []byte, commit string) (status, conclusion string, err error) {
	var answer struct {
		Runs []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Head       string `json:"head_sha"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(said, &answer); err != nil {
		return "", "", err
	}
	var newest int64
	for _, r := range answer.Runs {
		if r.Name == check && r.Head == commit && (status == "" || r.ID > newest) {
			newest, status, conclusion = r.ID, r.Status, r.Conclusion
		}
	}
	return status, conclusion, nil
}
