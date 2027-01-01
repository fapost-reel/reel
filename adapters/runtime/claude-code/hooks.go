package claudecode

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/verify"
)

const (
	// gateGit is how long git has over the tree of a gate, beside the limits of the scripts.
	gateGit = 10 * time.Minute
	// saidLimit is how much of what a script that let the gate go said is put into the journal.
	saidLimit = 1000
)

// gate runs the project's scripts of the request's gate over the tree as it stands and adds what they
// came to to the report. sent is the knowledge that is to be published or sent, nil for a verification:
// with it the tree has to be that very one, and the change but for the knowledge. emit hears that the
// scripts start. Every process is
// stopped when it returns, or stopErr says why not.
func (a *attempt) gate(ctx context.Context, report *verify.Report, sent []byte, emit func(kind, message string)) (err error) {
	// However it ends: a script or git may have left a process that would write on.
	defer func() {
		if a.stopErr == nil {
			a.stopErr = a.stop()
		}
		if err == nil {
			err = a.stopErr
		}
	}()
	if err := a.comparable(sent); err != nil {
		return err
	}
	// An agent may have left anything in the state directory, a cache of Go's that lies among it.
	if sent != nil {
		if err := a.afresh(); err != nil {
			return err
		}
	}
	tree, files, changed, err := a.judgedTree(ctx, report, sent)
	// What git started under the attempt's mark does not outlive it.
	if a.stopErr = a.stop(); a.stopErr != nil {
		return a.stopErr
	}
	if err != nil || report.Verdict != verify.Passed {
		return err
	}
	hooks := a.request.Hooks
	modes := make(map[string]string, len(files))
	for name, b := range files {
		modes[name] = b.mode
	}
	if len(hooks.Paths) > 0 {
		emit("check", "the project's scripts")
	}
	err = report.Hooks(ctx, verify.Hooks{
		Gate: hooks.Gate, Paths: hooks.Paths, Limit: hooks.Limit, Shown: hooks.Shown, Note: hooks.Note,
		Task: a.request.Run.Task, Base: a.request.BaseCommit, Documents: hooks.Documents, Waived: hooks.Waived,
	}, modes, changed, &checkRunner{a: a, paths: a.paths()})
	if err != nil {
		return err
	}
	// A script only checks: what it wrote would be sent with nobody having read it.
	reading, done := a.forGit(time.Now().Add(gateGit))
	defer done()
	after, git, err := a.snapshot(reading)
	if err != nil {
		return err
	}
	if after != tree {
		left, err := listTree(git, after)
		if err != nil {
			return err
		}
		report.ChangedByScripts(differing(files, left))
	}
	return nil
}

// comparable refuses a gate that is given nothing to hold the tree to: its scripts could then judge a
// file that is never sent. A project's process may leave the change out of a stage's inputs.
func (a *attempt) comparable(sent []byte) error {
	inputs := a.request.Inputs
	if sent != nil {
		inputs = append(slices.Clone(inputs), executors.Input{Kind: artifacts.Knowledge, Content: sent})
	}
	for _, kind := range []artifacts.Kind{artifacts.Change, artifacts.Knowledge} {
		if kind == artifacts.Knowledge && sent == nil {
			continue
		}
		held := false
		for _, in := range inputs {
			if in.Kind != kind {
				continue
			}
			change, err := artifacts.ParseChange(in.Content)
			if err != nil {
				return err
			}
			held = change.Tree != ""
		}
		if !held {
			return misconfigured("the stage %s is given no %s that names its tree, so nothing says what the project's scripts judge: "+
				"add it to the inputs of the stage in the project's process", a.request.Stage, kind)
		}
	}
	return nil
}

// judgedTree names the tree the scripts of a gate judge, with its files and those that differ from the
// base. One that is not what is to be sent blocks the report: nothing is run over it.
func (a *attempt) judgedTree(ctx context.Context, report *verify.Report, sent []byte) (tree string, files map[string]blob, changed []string, err error) {
	reading, done := a.forGit(time.Now().Add(gateGit))
	defer done()
	tree, git, err := a.snapshot(reading)
	if err != nil {
		return "", nil, nil, err
	}
	if sent != nil {
		beside, differs, err := a.besideChange(git, tree)
		if err == nil && !differs {
			beside, differs, err = a.besideChange(git, tree, executors.Input{Kind: artifacts.Change, Content: sent})
		}
		if err != nil {
			return "", nil, nil, err
		}
		if differs {
			*report = verify.Differs(beside)
			return tree, nil, nil, nil
		}
	}
	if files, err = listTree(git, tree); err != nil {
		return "", nil, nil, err
	}
	out, err := git("diff-tree", "-r", "-z", "--name-only", "--no-renames", a.request.BaseCommit, tree)
	return tree, files, splitZero(out), err
}

// differing are the files that are not the same in two listings of a tree.
func differing(before, after map[string]blob) (paths []string) {
	for name, was := range before {
		if after[name] != was {
			paths = append(paths, name)
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			paths = append(paths, name)
		}
	}
	slices.Sort(paths)
	return paths
}

// judged reports whether a file is a script of a gate: a change of one is compared wherever it lies.
func (a *attempt) judged(name string) bool {
	return a.request.Hooks != nil && slices.ContainsFunc(a.request.Hooks.All, func(p string) bool { return path.Clean(p) == name })
}

// tell puts the lines of a report into the journal, and what the scripts that let the gate go said.
func tell(report verify.Report, emit func(kind, message string)) {
	for _, line := range report.Lines() {
		emit("checks", short(line))
	}
	for _, said := range report.Said() {
		text := string(artifacts.Redact([]byte(said)))
		if len(text) > saidLimit {
			text = strings.ToValidUTF8(text[:saidLimit], "") + "…"
		}
		emit("hooks", text)
	}
}

// guard runs the scripts of the consolidation over what its agent left, before its report leaves the
// adapter. A refusal takes the place of the report.
func (a *attempt) guard() {
	if a.request.Hooks == nil || a.result.Status != executors.Completed || a.result.Kind != artifacts.Knowledge {
		return
	}
	ctx, done := context.WithCancel(context.Background())
	defer done()
	go func() {
		select {
		case <-a.cancelled:
			done()
		case <-ctx.Done():
		}
	}()
	report := verify.Report{Verdict: verify.Passed}
	err := a.gate(ctx, &report, a.result.Artifact, a.emit)
	a.ran = append(a.ran, a.ends(report)...)
	agent := a.result
	end := a.ended(ctx, &report, err)
	if end == nil {
		tell(report, a.emit)
		if report.Verdict == verify.Passed {
			return
		}
		a.result.Kind, a.result.Artifact = artifacts.Refusal, artifacts.Redact(verify.Document(report, nil))
		return
	}
	end.Model, end.RuntimeVersion, end.TreeHash, end.Usage = agent.Model, agent.RuntimeVersion, agent.TreeHash, agent.Usage
	a.result = *end
}

// ended is how an attempt ends whose gate was broken off, nil for one that was not.
func (a *attempt) ended(ctx context.Context, report *verify.Report, err error) *executors.Result {
	var refusal *Error
	var res executors.Result
	switch {
	case a.stopErr != nil:
		res = unproven(a.stopErr)
	case ctx.Err() != nil:
		res = executors.Result{Status: executors.Stopped}
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		res = executors.Result{Status: executors.Failed, Failure: refusal.Failure}
	case errors.Is(err, errTree):
		res = failed(executors.Validation, a.clear(err.Error()))
	default:
		res = failed(executors.Configuration, a.clear(err.Error()))
	}
	return &res
}

// Gate runs the scripts of a stage that has no agent, in an attempt of its own, and leaves nothing
// behind but what a process nobody stopped may still use.
func (r *Runtime) Gate(ctx context.Context, req executors.Request, emit func(kind, message string)) executors.Result {
	broken := func(err error) executors.Result {
		var refusal *Error
		switch {
		case ctx.Err() != nil:
			return executors.Result{Status: executors.Stopped}
		case errors.As(err, &refusal):
			return executors.Result{Status: executors.Failed, Failure: refusal.Failure}
		}
		return failed(executors.Configuration, err.Error())
	}
	var sent, change []byte
	for _, in := range req.Inputs {
		switch in.Kind {
		case artifacts.Knowledge:
			sent = in.Content
		case artifacts.Change:
			change = in.Content
		}
	}
	// Notes of a release written again come with no knowledge: the tree that is sent is the change's own.
	if sent == nil && req.Run.Release {
		sent = change
	}
	switch {
	case r.Sandbox == nil || !filepath.IsAbs(r.Data):
		return broken(misconfigured("the runtime has no sandbox or no data directory"))
	case !plainID.MatchString(req.Attempt):
		return broken(misconfigured("the attempt has no plain id"))
	case !filepath.IsAbs(req.Tree) || !commitHash.MatchString(req.BaseCommit):
		return broken(misconfigured("the request names no tree or no base commit"))
	case req.Hooks == nil || sent == nil:
		return broken(misconfigured("the request names no scripts or nothing that is to be sent"))
	}
	if info, err := os.Stat(filepath.Join(req.Tree, ".git")); err != nil || !info.IsDir() {
		return broken(misconfigured("the tree is no repository with its own .git directory"))
	}
	program, home, err := r.locate()
	if err != nil {
		return broken(err)
	}
	if err := r.Sandbox.Check(ctx); err != nil {
		return broken(misconfigured("the sandbox does not work here: %w", err))
	}
	a := &attempt{runtime: r, request: req, program: program, home: home, events: make(chan executors.Event, 1), cancelled: make(chan struct{})}
	if _, err := a.prepare(); err != nil {
		return broken(misconfigured("%w", err))
	}
	unwatch := context.AfterFunc(ctx, func() { a.once.Do(func() { close(a.cancelled) }) })
	defer unwatch()
	report := verify.Report{Verdict: verify.Passed}
	err = a.gate(ctx, &report, sent, emit)
	end := a.ended(ctx, &report, err)
	// What may still be running may still be writing there.
	if a.stopErr == nil {
		a.clean()
	} else {
		_ = a.root.Close()
	}
	if end != nil {
		return *end
	}
	tell(report, emit)
	if report.Verdict == verify.Passed {
		return executors.Result{Status: executors.Completed}
	}
	return executors.Result{Status: executors.Completed, Kind: artifacts.Refusal, Artifact: artifacts.Redact(verify.Document(report, nil))}
}
