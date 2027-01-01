package claudecode

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/verify"
	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	// checksTime bounds all the checks of an attempt together, apart from the agent's own time.
	checksTime = 30 * time.Minute
	// keptOutput is what is kept of the start of a command's output, and again of its end.
	keptOutput = 32 << 10
	// answerLimit bounds what a tool of the project answers when it is asked something.
	answerLimit = 16 << 20
	// reportLimit bounds the report a runner writes of one test.
	reportLimit = 16 << 20
)

// checkThenRun runs the project's checks and then, when they passed, the CLI. Nothing of the
// attempt has started a process to follow yet, so every end that is not the CLI's is made here.
func (a *attempt) checkThenRun() {
	node, end := a.checked()
	if end == nil {
		a.supervise(node)
		return
	}
	if a.stopErr == nil {
		a.stopErr = a.stop()
	}
	if a.stopErr != nil {
		*end = unproven(a.stopErr)
	}
	end.TreeHash, end.Usage = a.result.TreeHash, executors.Unused()
	a.result = *end
	// What may still be running may still be writing there.
	if a.stopErr == nil {
		a.clean()
	}
}

// checked runs the checks and starts the CLI after green ones. Otherwise end is how the attempt
// ends: with the verification Reel writes, or with why there is none.
func (a *attempt) checked() (node cli, end *executors.Result) {
	ctx, done := context.WithCancel(context.Background())
	defer done()
	go func() {
		select {
		case <-a.cancelled:
			done()
		case <-ctx.Done():
		}
	}()
	var (
		open checkAccess
		box  *boxed
		why  string
		err  error
	)
	release := func() {}
	// Waited for before the time of the checks is counted.
	if a.contained() {
		box, release, why, err = a.enter(ctx)
	} else if open.access, open.note, open.ports = a.access(); len(open.ports) > 0 {
		release, err = a.alone(ctx, "", "waiting for the checks of another open run to end")
		// Asked again: the wait may have been long, and another Reel started in it.
		if err == nil {
			if open.access, open.note, open.ports = a.access(); len(open.ports) == 0 {
				release()
				release = func() {}
			}
		}
	}
	if err != nil {
		return cli{}, &executors.Result{Status: executors.Stopped}
	}
	limit := cmp.Or(a.runtime.checksLimit, checksTime)
	until := time.Now().Add(limit)
	var report verify.Report
	if why != "" {
		report = verify.Unplaced(why)
	} else {
		report, err = a.runChecks(ctx, until, open, box)
	}
	release()
	// A report that no command of the checks made, such as of a tree that differs.
	if err == nil && a.ran == nil {
		a.ran = a.ends(report)
	}
	// The scripts of the gate run on the very change the checks passed, before an agent could leave
	// anything there.
	if err == nil && a.stopErr == nil && report.Verdict == verify.Passed && a.request.Hooks != nil && len(a.request.Hooks.Paths) > 0 {
		err = a.gate(ctx, &report, nil, a.emit)
		// The report holds the checks and now the scripts too.
		a.ran = a.ends(report)
	}
	outcome := func(res executors.Result) (cli, *executors.Result) { return cli{}, &res }
	// broken is why the checks, or the start after them, were broken off.
	broken := func(err error) (cli, *executors.Result) {
		var refusal *Error
		switch {
		case ctx.Err() != nil:
			return outcome(executors.Result{Status: executors.Stopped})
		case time.Now().After(until) && report.Verdict == "":
			return outcome(failed(executors.Timeout, "the checks ran out of their "+limit.String()))
		case errors.As(err, &refusal):
			return outcome(executors.Result{Status: executors.Failed, Failure: refusal.Failure})
		case errors.Is(err, errTree):
			return outcome(failed(executors.Validation, err.Error()))
		}
		return outcome(failed(executors.Configuration, a.clear(err.Error())))
	}
	switch {
	case a.stopErr != nil:
		return outcome(unproven(a.stopErr))
	case ctx.Err() != nil || err != nil:
		return broken(err)
	}
	tell(report, a.emit)
	unfinished := strings.Join(slices.DeleteFunc(report.Lines(), func(l string) bool { return !strings.Contains(l, ": incomplete") }), "; ")
	switch report.Verdict {
	case verify.Failed, verify.Blocked:
		return outcome(executors.Result{Status: executors.Completed, Kind: a.request.Output, Artifact: artifacts.Redact(verify.Document(report, nil))})
	case verify.TimedOut:
		return outcome(failed(executors.Timeout, "the checks ran out of their "+limit.String()+": "+unfinished))
	case verify.Unfinished:
		return outcome(failed(executors.Crash, "a check did not finish: "+unfinished))
	}
	a.report = &report
	if err = a.afresh(); err == nil {
		err = a.brief(string(artifacts.Redact([]byte(report.Log()))))
	}
	if err == nil {
		node, err = a.startCLI(ctx)
	}
	if err != nil {
		return broken(err)
	}
	return node, nil
}

// afresh empties the state directory but for what is kept and lays it out again: a check could write
// anything there, a start file for the shell of the next one or a report that would pass for the
// agent's among it.
func (a *attempt) afresh(keep ...string) error {
	entries, err := fs.ReadDir(a.root.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if slices.Contains(keep, e.Name()) {
			continue
		}
		if err := removeState(filepath.Join(a.limits.State, e.Name())); err != nil {
			return err
		}
	}
	return a.layOut()
}

// runChecks runs the checks over the snapshot of the tree, and takes another one after them: what
// they changed is not what was checked.
func (a *attempt) runChecks(ctx context.Context, until time.Time, open checkAccess, box *boxed) (verify.Report, error) {
	none := verify.Report{}
	program, err := gitProgram(ctx)
	if err != nil {
		return none, err
	}
	// Taken before anything else, so that no check that breaks off leaves an older green.
	var kept *greenRun
	if a.request.Checks.Carries {
		if kept, err = a.takeGreen(); err != nil {
			return none, err
		}
	}
	reading, done := a.forGit(until)
	defer done()
	git, before := a.git(reading, program), a.result.TreeHash
	files, err := listTree(git, before)
	if err != nil {
		return none, err
	}
	if beside, differs, err := a.besideChange(git, before); err != nil {
		return none, err
	} else if differs {
		a.stopErr = a.stop()
		return verify.Differs(beside), a.stopErr
	}
	tree, err := readTree(git, before, files)
	if err != nil {
		return none, err
	}
	changed, err := git("diff-tree", "-r", "-z", "--name-only", "--no-renames", a.request.BaseCommit, before)
	if err != nil {
		return none, err
	}
	base, err := a.readEvidence(git, tree, splitZero(changed))
	if err != nil {
		return none, err
	}
	// Read before any command: the first one empties git's folder.
	var main verify.Tree
	if a.request.Checks.Covers {
		full := a.request.Checks.FullRun == "ci"
		if main, err = readCovered(git, tree, a.request.BaseCommit, splitZero(changed), full); err != nil {
			return none, err
		}
	}
	// What a container gave is neither carried nor kept: it is not only the tree that was checked. Nor is
	// what a tool of the home folder ran: a package installed into it changes no key.
	if box != nil || len(a.request.Tools) > 0 {
		kept = nil
	}
	if kept != nil {
		if err := kept.identify(ctx, reading, until, open); err != nil {
			return none, err
		}
	}
	// What git started under the attempt's mark does not outlive it.
	if a.stopErr = a.stop(); a.stopErr != nil {
		return none, a.stopErr
	}
	req := verify.Request{
		Profiles: a.request.Checks.Profiles, FullRun: cmp.Or(a.request.Checks.FullRun, "local"),
		Root: a.limits.Tree, Base: a.request.BaseCommit, Changed: splitZero(changed),
		Evidence: a.request.Checks.Evidence, Before: filepath.Join(a.limits.State, copyDir), Stacks: a.request.Checks.Stacks,
		Main:   main,
		Proves: a.request.Checks.Proves, Compares: a.request.Checks.Compares, Clean: a.clear,
		// What runs now, for the page: the checks are silent for minutes.
		Began: func(command string) { a.emit("check", short(a.clear(command))) },
	}
	if a.request.Hooks != nil {
		req.Scripts = a.request.Hooks.All
	}
	if a.request.Checks.Inert {
		req.Tell = func(line string) { a.emit("checks", short(line)) }
		req.Search = a.searcher(git, before)
	}
	open.set(&req, a.request.Checks.ToCI)
	req.Seen = a.request.Checks.Seen
	runner := &checkRunner{a: a, until: until, base: base, known: files, ports: open.ports, box: box, paths: a.paths()}
	if a.request.Checks.Compares && box == nil {
		runner.stood, runner.unfit = a.stands(files)
	}
	var guarded map[string]string
	if box != nil {
		// Before the first command in the container.
		guarded = guardedFiles(a.limits.Tree, a.request.Run.Repository)
		if err := a.keepBefore(guarded); err != nil {
			return none, fmt.Errorf("how the project stands before the checks cannot be written down: %w", err)
		}
		// Also when the checks break off before they are compared below.
		defer a.runtime.guarding.Delete(a.request.Attempt)
		if why := a.seen(ctx, box); why != "" {
			return verify.Unplaced(why), cmp.Or(ctx.Err(), a.unguard())
		}
		req.Root, req.Place, req.Container = box.Dir, verify.InContainer, box.Name
		runner.paths = a.paths(box.Dir)
	}
	if kept != nil {
		if req.Carried, err = kept.carried(ctx, until, files); err != nil {
			return none, err
		}
	}
	report, err := verify.Run(ctx, req, tree, runner)
	// Kept at once: what follows can still break off, and the checks have ended.
	if err == nil {
		a.ran = a.ends(report)
	}
	if box != nil {
		// Also when the checks broke off: what they ran may have written before that. No git is run
		// over the tree after a difference.
		held, failed := a.tampered(ctx, guarded)
		switch {
		case failed != nil:
			return none, failed
		case held != nil:
			a.ran = append(a.ran, a.ends(*held)...)
			return *held, a.stopErr
		case errors.Is(err, errNoWord) && a.stopErr == nil:
			unplaced := verify.Unplaced(errNoWord.Error())
			a.ran = append(a.ran, a.ends(unplaced)...)
			return unplaced, nil
		}
	}
	if err != nil {
		return none, err
	}
	again, done := a.forGit(until)
	defer done()
	after, git, err := a.snapshot(again)
	if err != nil {
		return none, err
	}
	if after != before {
		left, err := listTree(git, after)
		if err != nil {
			return none, err
		}
		report.Changed(differing(files, left))
		a.ran = a.ends(report)
	}
	a.stopErr = a.stop()
	if a.stopErr == nil && kept != nil && after == before && ctx.Err() == nil {
		if err := kept.keep(ctx, until, report, files); err != nil {
			return none, err
		}
	}
	return report, a.stopErr
}

// ends are how each line of a report ended, cleared as all is that a record keeps: a name or a reason may
// hold what a script printed.
func (a *attempt) ends(report verify.Report) []journal.CheckEnd {
	out := report.CheckResults()
	clean := func(s string) string { return short(a.clear(s)) }
	for i := range out {
		out[i].Profile, out[i].Check, out[i].Reason = clean(out[i].Profile), clean(out[i].Check), clean(out[i].Reason)
	}
	return out
}

func splitZero(out []byte) []string {
	return slices.DeleteFunc(strings.Split(string(out), "\x00"), func(s string) bool { return s == "" })
}

// searcher finds the files of the snapshot with a line that matches, by git, and leaves no process.
// The disk may hold a name in letters of another case, so the case is no matter.
// It works under git's own context, and before any check: the first one empties git's folder.
func (a *attempt) searcher(git gitRun, tree string) func(context.Context, string) ([]string, error) {
	return func(_ context.Context, pattern string) ([]string, error) {
		out, err := git("grep", "-l", "-z", "-I", "-i", "-E", "-e", pattern, tree)
		if a.stopErr = a.stop(); a.stopErr != nil {
			return nil, a.stopErr
		}
		var exit *exec.ExitError
		// 1 is git's answer that no line matched.
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil, nil
		}
		var names []string
		for _, name := range splitZero(out) {
			names = append(names, strings.TrimPrefix(name, tree+":"))
		}
		return names, err
	}
}

// blob is a file of a tree as git names it.
type blob struct{ mode, hash string }

func listTree(git gitRun, tree string) (map[string]blob, error) {
	out, err := git("ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil {
		return nil, err
	}
	files := map[string]blob{}
	for _, entry := range splitZero(out) {
		head, name, _ := strings.Cut(entry, "\t")
		if f := strings.Fields(head); len(f) == 3 && f[1] == "blob" {
			files[name] = blob{f[0], f[2]}
		}
	}
	return files, nil
}

// besideChange compares the tree with the one of the change that is verified, and names the files that
// differ. An earlier attempt may have left something there, which would be checked and never sent. What
// lies under the project's knowledge is the consolidation's and is sent, but for a script of a gate.
// of stands for that change where the tree has to be another one, knowledge included.
func (a *attempt) besideChange(git gitRun, tree string, of ...executors.Input) (paths []string, differs bool, err error) {
	var change artifacts.ChangeContent
	inputs := a.request.Inputs
	if len(of) > 0 {
		inputs = of
	}
	for _, in := range inputs {
		if in.Kind == artifacts.Change {
			if change, err = artifacts.ParseChange(in.Content); err != nil {
				return nil, false, err
			}
		}
	}
	if change.Tree == "" || change.Tree == tree {
		return nil, false, nil
	}
	// The objects of that tree went with the attempt that wrote it, so it is made again.
	if err := a.root.WriteFile("git/patch", []byte(change.Patch), 0o600); err != nil {
		return nil, false, err
	}
	if _, err := git("read-tree", change.Base); err != nil {
		return nil, false, err
	}
	if _, err := git("apply", "--cached", "--whitespace=nowarn", filepath.Join(a.limits.State, "git", "patch")); err != nil {
		return nil, false, fmt.Errorf("the change that is verified cannot be made again: %w", err)
	}
	was, err := git("write-tree")
	if err != nil {
		return nil, false, err
	}
	out, err := git("diff-tree", "-r", "-z", "--name-only", "--no-renames", strings.TrimSpace(string(was)), tree)
	if err != nil {
		return nil, false, err
	}
	paths = slices.DeleteFunc(splitZero(out), func(name string) bool {
		return len(of) == 0 && strings.HasPrefix(name, ".ai/knowledge/") && !a.judged(name)
	})
	return paths, len(paths) > 0, nil
}

// snapshotTree holds what decides the checks as the snapshot has it, so that no link is followed, no
// ignored file, a person's own settings among them, is read, and no check changes it for the next.
type snapshotTree struct {
	files map[string]blob
	texts map[string][]byte
	heads map[string]string
}

func readTree(git gitRun, tree string, files map[string]blob) (snapshotTree, error) {
	t := snapshotTree{files, map[string][]byte{}, map[string]string{}}
	shell := false
	for name, b := range files {
		shell = shell || strings.HasPrefix(name, ".ai/profiles/shell/")
		// What says which checks run: the profiles and maps, the manifests of node and php, what the
		// other modules read, and the tests tests/run.sh finds.
		test := path.Dir(name) == "tests" && strings.HasSuffix(name, ".t.sh")
		if strings.HasPrefix(name, ".ai/profiles/") && strings.HasSuffix(name, "/profile.yaml") || strings.HasPrefix(name, ".ai/verify/") ||
			b.mode != "120000" && (name == "package.json" || name == "composer.json" || name == "composer.lock" || test || verify.Reads(name)) {
			text, err := git("cat-file", "blob", b.hash)
			if err != nil {
				return t, err
			}
			t.texts[name] = text
		}
	}
	if !shell {
		return t, nil
	}
	return t, t.readShebangs(git, tree)
}

// load takes the texts of the files that pick names; a link has none.
func (t snapshotTree) load(git gitRun, pick func(name string) bool) error {
	for name, b := range t.files {
		if _, ok := t.texts[name]; ok || b.mode == "120000" || !pick(name) {
			continue
		}
		text, err := git("cat-file", "blob", b.hash)
		if err != nil {
			return err
		}
		t.texts[name] = text
	}
	return nil
}

// readCovered gives the base commit's tree with what covers and requires ask of it, the changed
// scripts as they were among it. Under ci a changed library is narrowed by who calls its functions,
// so the snapshot gets the text of every script too.
func readCovered(git gitRun, tree snapshotTree, commit string, changed []string, narrowed bool) (verify.Tree, error) {
	files, err := listTree(git, commit)
	if err != nil {
		return nil, err
	}
	was := snapshotTree{files, map[string][]byte{}, map[string]string{}}
	if err := was.load(git, func(name string) bool {
		return strings.HasPrefix(name, ".ai/profiles/") && strings.HasSuffix(name, "/profile.yaml") ||
			strings.HasSuffix(name, ".sh") && slices.Contains(changed, name)
	}); err != nil {
		return nil, err
	}
	library := func(name string) bool { return strings.HasSuffix(name, ".sh") && !strings.HasPrefix(name, "tests/") }
	if !narrowed || !slices.ContainsFunc(changed, library) {
		return was, nil
	}
	return was, tree.load(git, func(name string) bool {
		return strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".bash") || tree.heads[name] != ""
	})
}

// readShebangs finds the scripts that no name tells by one search of the snapshot.
func (t snapshotTree) readShebangs(git gitRun, tree string) error {
	out, err := git("grep", "-z", "-n", "-I", "-E", "^#!", tree)
	var exit *exec.ExitError
	// 1 is git's answer that no line matched.
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	for rest := string(out); rest != ""; {
		var name, line, text string
		name, rest, _ = strings.Cut(rest, "\x00")
		line, rest, _ = strings.Cut(rest, "\x00")
		text, rest, _ = strings.Cut(rest, "\n")
		if line == "1" {
			t.heads[strings.TrimPrefix(name, tree+":")] = text
		}
	}
	return err
}

func (t snapshotTree) Files() map[string]bool {
	out := make(map[string]bool, len(t.files))
	for name, b := range t.files {
		out[name] = b.mode == "120000"
	}
	return out
}

func (t snapshotTree) Shebang(name string) string { return t.heads[name] }

func (t snapshotTree) Read(name string) ([]byte, error) {
	text, ok := t.texts[name]
	if !ok {
		return nil, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
	}
	return text, nil
}

// checkRunner runs the commands of the checks in the sandbox of the attempt, as the CLI would but
// with no network and no token.
type checkRunner struct {
	a     *attempt
	until time.Time
	paths *strings.Replacer
	// base are the changed files as the base commit has them, for the copy without the change.
	base map[string]baseFile
	// known are the files of the snapshot: what else the tree holds git does not know.
	known map[string]blob
	// stood is the tree before the first check, unfit why no copy of it would be the base.
	stood map[string]time.Time
	unfit error
	// ports are Reel's own when the checks reach the loopback, nil when they do not.
	ports []int
	// box is the container the checks run in, nil for the sandbox of this Mac. A script of the
	// project is run on this Mac all the same.
	box *boxed
}

func (r *checkRunner) Run(ctx context.Context, c verify.Command) (verify.Done, error) {
	var none verify.Done
	switch {
	case ctx.Err() != nil:
		return none, ctx.Err()
	// A script of the project has a limit of its own, and the time of the checks is none of it.
	case !c.Own && !time.Now().Before(r.until):
		return verify.Done{Code: -1, Late: true, Unstarted: true}, nil
	}
	a := r.a
	// A script of the project is never run in a container.
	contained := r.box != nil && !c.Own
	var here sandboxed
	if !contained {
		ready, done, err := r.sandboxed(ctx, c)
		if done != nil || err != nil {
			return *cmp.Or(done, &none), err
		}
		here = ready
	}
	stdin, err := os.Open(os.DevNull)
	if err != nil {
		return none, err
	}
	defer stdin.Close()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return none, err
	}
	defer null.Close()
	stdout, toStdout, err := os.Pipe()
	if err != nil {
		return none, err
	}
	defer stdout.Close()
	// A question is answered on the standard output; a check says what it says on either.
	stderr := toStdout
	if c.Question {
		stderr = null
	}
	var process workspace.Process
	if contained {
		process, err = r.inContainer(ctx, c, stdin, toStdout, stderr)
	} else {
		process, err = a.runtime.Sandbox.Start(ctx, here.limits, workspace.Command{
			// The login shell of the agent's own commands, so that a check finds the tools they find.
			Path: "/bin/zsh", Args: append([]string{"-lc", `exec "$@"`, "zsh"}, here.args...),
			Env: override(a.env(), here.env...), Stdin: stdin, Stdout: toStdout, Stderr: stderr,
		})
	}
	_ = toStdout.Close()
	if err != nil {
		return none, fmt.Errorf("a check cannot be started: %w", err)
	}
	var answer []byte
	out := &capture{keep: c.Keep, see: c.See, refusal: verify.Refusal}
	if contained {
		out.refusal = verify.ContainerRefusal
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		if c.Question {
			answer, _ = io.ReadAll(io.LimitReader(stdout, answerLimit))
			_, _ = io.Copy(io.Discard, stdout)
		} else {
			out.read(stdout, r.clean)
		}
	}()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = process.Wait()
	}()
	late, over := false, false
	until, own := r.deadline(c)
	// Without a limit it waits for the command or a cancel.
	var expired <-chan time.Time
	if !until.IsZero() {
		limit := time.NewTimer(time.Until(until))
		defer limit.Stop()
		expired = limit.C
	}
	select {
	case <-ended:
	case <-ctx.Done():
		a.interrupt(process, ended)
	case <-expired:
		// With both reached the time of the checks ran out.
		over = own && time.Now().Before(r.until)
		late = !over
		a.interrupt(process, ended)
	}
	// A child the check left would run beside the next check, or beside the agent.
	a.stopErr = a.stop()
	if a.stopErr == nil {
		select {
		case <-read:
		case <-time.After(10 * time.Second):
		}
	}
	_ = stdout.Close()
	<-read
	switch {
	case a.stopErr != nil:
		return none, a.stopErr
	case ctx.Err() != nil:
		return none, ctx.Err()
	}
	<-ended
	// A command in a container that was not broken off has a code only when it was written down there.
	if contained && process.Code() < 0 && !late && !over {
		return none, errNoWord
	}
	done := verify.Done{Code: process.Code(), Late: late, Refused: out.refused, Busy: out.busy, Port: out.port, Output: out.kept(), Kept: out.matched}
	if c.Question {
		done.Output = answer
	}
	done.Over = over
	if c.Report {
		done.Report = a.readReport()
	}
	return done, nil
}

// sandboxed is a command as the sandbox runs it.
type sandboxed struct {
	limits    workspace.Limits
	args, env []string
}

// sandboxed lays out the state directory for a command and says what the sandbox is to run. done is
// how the command ended when nothing of it is started.
func (r *checkRunner) sandboxed(ctx context.Context, c verify.Command) (ready sandboxed, done *verify.Done, err error) {
	a := r.a
	// Go's build cache stays: without it every command would build the project anew.
	if err := a.afresh("gocache"); err != nil {
		return ready, nil, err
	}
	limits := a.limits.Offline()
	// A script of the project is no check: it reaches what it did.
	if len(r.ports) > 0 && !c.Own {
		limits.Loopback, limits.Closed = true, r.ports
	}
	if c.Without != nil {
		copying, stop := context.WithDeadline(ctx, r.until)
		err := r.copyBefore(copying, c)
		late := errors.Is(copying.Err(), context.DeadlineExceeded)
		stop()
		a.stopErr = a.stop()
		switch {
		case a.stopErr != nil:
			return ready, nil, a.stopErr
		case ctx.Err() != nil:
			return ready, nil, ctx.Err()
		case late:
			return ready, &verify.Done{Code: -1, Late: true, Unstarted: true}, nil
		case err != nil:
			return ready, &verify.Done{Code: -1, Uncopied: a.clear(err.Error())}, nil
		}
		limits.Tree = filepath.Join(a.limits.State, copyDir)
		// The copy is thrown away, and a folder may be a link there that is none here.
		limits.Frozen, limits.Links = slices.Clone(notForNodes), nil
	}
	env, err := r.files(c)
	if err != nil {
		return ready, nil, err
	}
	// Go's build cache stays between the checks and holds results of tests, which a command before
	// could have put there: every test is run.
	env = append([]string{"GOFLAGS=-count=1"}, env...)
	args := slices.Clone(c.Args)
	if c.Report {
		to := strings.NewReplacer(verify.ReportFile, filepath.Join(limits.State, "checks", reportName))
		for _, list := range [][]string{args, env} {
			for i := range list {
				list[i] = to.Replace(list[i])
			}
		}
	}
	return sandboxed{limits, args, env}, nil, nil
}

// reportName is the file of a command's report among those of the checks.
const reportName = "report"

// deadline is when a command is broken off, the zero time for never; own says that a limit of the
// command's own, within the time of the checks, is what comes first.
func (r *checkRunner) deadline(c verify.Command) (until time.Time, own bool) {
	switch {
	// A script of the project has a limit of its own, which is its lateness.
	case c.Own && c.Limit > 0:
		return time.Now().Add(c.Limit), false
	case c.Own:
		return time.Time{}, false
	case c.Limit > 0 && time.Now().Add(c.Limit).Before(r.until):
		return time.Now().Add(c.Limit), true
	}
	return r.until, false
}

// files writes the files of a command where the state directory keeps them and returns its
// environment.
func (r *checkRunner) files(c verify.Command) ([]string, error) {
	env := slices.Clone(c.Env)
	if err := r.a.root.Mkdir("checks", 0o700); err != nil {
		return nil, err
	}
	for name, content := range c.Files {
		if err := r.a.root.WriteFile("checks/"+name, content, 0o600); err != nil {
			return nil, err
		}
		env = append(env, name+"="+filepath.Join(r.a.limits.State, "checks", name))
	}
	for name, files := range c.Dirs {
		if err := r.a.root.Mkdir("checks/"+name, 0o700); err != nil {
			return nil, err
		}
		for file, content := range files {
			if err := r.a.root.WriteFile("checks/"+name+"/"+file, content, 0o600); err != nil {
				return nil, err
			}
		}
		env = append(env, name+"="+filepath.Join(r.a.limits.State, "checks", name))
	}
	return env, nil
}

// clean clears a line of output of secrets and of the paths of this machine.
func (r *checkRunner) clean(line []byte) []byte {
	return []byte(strings.ToValidUTF8(r.paths.Replace(string(artifacts.Redact(line))), "\uFFFD"))
}

// paths replaces the places of this machine that an output may name, the longer before what holds
// them. macOS names /private/var as /var too.
func (a *attempt) paths(trees ...string) *strings.Replacer {
	words := map[string]string{}
	for _, tree := range trees {
		words[tree] = "<tree>"
	}
	for path, word := range map[string]string{
		a.home: "~", os.Getenv("HOME"): "~", a.runtime.Data: "<data>",
		a.request.Tree: "<tree>", a.limits.Tree: "<tree>", a.limits.State: "<state>",
		filepath.Join(a.limits.State, copyDir): "<tree>",
	} {
		if len(path) > 1 {
			words[path] = word
			words[strings.TrimPrefix(path, "/private")] = word
		}
	}
	var pairs []string
	names := make([]string, 0, len(words))
	for name := range words {
		names = append(names, name)
	}
	slices.SortFunc(names, func(x, y string) int { return cmp.Or(len(y)-len(x), strings.Compare(x, y)) })
	for _, name := range names {
		pairs = append(pairs, name, words[name])
	}
	return strings.NewReplacer(pairs...)
}

// clear is a message of Reel's own with no secret and no path of this machine.
func (a *attempt) clear(message string) string {
	return string(artifacts.Redact([]byte(a.paths().Replace(message))))
}

// capture keeps the start and the end of an output, and looks at every line of it for what the
// sandbox refused. matched are the lines that keep asks for, the oldest of them given up first.
type capture struct {
	head, tail []byte
	left       int
	refused    bool
	busy       bool
	// port says that a line shows a port of this Mac refused.
	port bool
	// refusal says whether a line shows a refusal, of the sandbox or of a service in a container.
	refusal func([]byte) bool
	// see is told every line, cleaned, with what the line showed before that; nil for nobody.
	see func(line []byte, refused, busy bool)
	// key counts the lines that may still belong to a private key that began.
	key     int
	keep    *regexp.Regexp
	matched []byte
}

var keyLine = regexp.MustCompile(`^[+\s]*[A-Za-z0-9+/=]+\s*$|-----END `)

func (c *capture) read(from io.Reader, clean func([]byte) []byte) {
	lines := bufio.NewReaderSize(from, 64<<10)
	for {
		line, long, err := nextLine(lines)
		switch {
		case long:
			c.add([]byte(longOutput))
		case len(line) > 0:
			// Judged as written: cleaning turns a home into "~", which no refusal is told by.
			refused, busy := c.refusal(line), verify.Busy(line)
			c.refused, c.busy = c.refused || refused, c.busy || busy
			c.port = c.port || verify.PortRefusal(line)
			cleaned := clean(c.withoutKey(line))
			// What it is told may be named where the output never goes.
			if c.see != nil {
				c.see(cleaned, refused, busy)
			}
			c.add(cleaned)
			c.match(cleaned)
		}
		if err != nil {
			return
		}
	}
}

const longOutput = "[a line over the size limit was left out]\n"

// withoutKey hides the body of a private key: a line alone does not show that it is one.
func (c *capture) withoutKey(line []byte) []byte {
	switch {
	case bytes.Contains(line, []byte("-----BEGIN ")) && bytes.Contains(line, []byte("PRIVATE KEY")):
		c.key = 200
	case c.key > 0 && keyLine.Match(line):
		c.key--
		return []byte("[redacted]\n")
	default:
		c.key = 0
	}
	return line
}

func (c *capture) add(line []byte) {
	if c.tail == nil && len(c.head)+len(line) <= keptOutput {
		c.head = append(c.head, line...)
		return
	}
	c.tail = append(c.tail, line...)
	if over := len(c.tail) - keptOutput; over > 0 {
		c.left += over
		c.tail = c.tail[:copy(c.tail, c.tail[over:])]
	}
}

func (c *capture) match(line []byte) {
	if c.keep == nil || !c.keep.Match(line) {
		return
	}
	c.matched = append(c.matched, line...)
	if over := len(c.matched) - keptLines; over > 0 {
		next := bytes.IndexByte(c.matched[over:], '\n') + 1
		c.matched = c.matched[:copy(c.matched, c.matched[over+next:])]
	}
}

func (c *capture) kept() []byte {
	out := slices.Clone(c.head)
	if c.left > 0 {
		out = fmt.Appendf(out, "[%d bytes left out]\n", c.left)
	}
	return bytes.ToValidUTF8(append(out, c.tail...), []byte("\uFFFD"))
}

// readReport is what a runner wrote for programs, nil for nothing that can be taken: it is the
// test's to write as much as the runner's, so it is read as a result of the agent is.
func (a *attempt) readReport() []byte {
	if dir, err := a.root.Lstat("checks"); err != nil || !dir.IsDir() {
		return nil
	}
	content, err := a.readPlain("checks/"+reportName, reportLimit, errors.New("not a report"))
	if err != nil {
		return nil
	}
	return content
}
