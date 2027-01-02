// Package ship is the runtime of the ship stage, which Reel carries out itself: it commits what
// was verified and takes it as far as the run's level says, to a branch of the project's own
// repository, to a branch on the forge or to a pull request.
// A change of the team's file that a person said yes to goes the same way (team.go).
//
// What the files hold is taken from the artifacts alone. Git runs here only in a repository of
// Reel's, where no node has been, the bare one of an attempt or the copy of a default branch, or on
// the main checkout's .git, never on a working file. It reads that .git, and only for a run or a
// change that ends at a commit adds to it: the commit's objects and one new branch. No node can write
// that .git.
package ship

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	know "github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Why a run is not ready.
var (
	ErrChooseAccount = errors.New("the account is not chosen")
	ErrNoRepository  = forge.ErrNoRepository
	ErrNotOnForge    = errors.New("the base commit is not in the default branch on the forge")
)

// ChooseAccount carries the logins to choose from, for the page to offer them.
type ChooseAccount struct {
	Logins []string
	// Service is what the forge of the accounts is called.
	Service string
}

func (e *ChooseAccount) Error() string {
	return "ship: several accounts are known (" + strings.Join(e.Logins, ", ") + "); choose the one of this project"
}

// Unwrap makes it an ErrChooseAccount.
func (e *ChooseAccount) Unwrap() error { return ErrChooseAccount }

const (
	host      = "github.com"
	knowledge = ".ai/knowledge/"
	// limit bounds a whole ship.
	limit = 10 * time.Minute
)

// Runtime carries out the ship stage. It runs no agent and no model.
type Runtime struct {
	Forge forge.Forge
	// Data is Reel's directory: the repository an attempt builds its commit in is kept under it.
	Data string
	// Copies are Reel's own copies of the projects' default branches, which a run of the autopilot
	// starts from. With nil there is none.
	Copies Copies
	// Knows reads the knowledge of a tree of a repository. Keeping knowledge needs it.
	Knows func(ctx context.Context, dir, tree string) (know.Base, error)
	// Now is the clock of events.
	Now func() time.Time
	// Sending says how far a run may be taken at this moment, whether what is sent has to be shown
	// first, and the digest of the person's yes. It is asked right before anything leaves or is
	// written; nil holds to what the request says.
	Sending func(ctx context.Context, run string) (to reach.Level, show bool, yes string, err error)
	// Gates runs the project's scripts before anything is written or sent.
	Gates executors.Gates

	// fetching keeps one fetch at a time on each copy.
	fetching sync.Map

	// Set only by tests.
	bound time.Duration
}

var _ executors.Runtime = (*Runtime)(nil)

func (r *Runtime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Capabilities says that nothing is measured here and that a ship can be cancelled.
func (*Runtime) Capabilities(context.Context) (executors.Capabilities, error) {
	return executors.Capabilities{Cancel: true}, nil
}

// refusal is an error that knows why an attempt that met it failed.
type refusal struct {
	kind  executors.ErrorKind
	cause error
}

func (e *refusal) Error() string { return "ship: " + e.cause.Error() }
func (e *refusal) Unwrap() error { return e.cause }

// Fault is read by executors.FailureOf.
func (e *refusal) Fault() executors.Failure {
	return executors.Failure{Kind: e.kind, Message: string(artifacts.Redact([]byte(e.Error())))}
}

func refuse(kind executors.ErrorKind, format string, args ...any) error {
	return &refusal{kind, fmt.Errorf(format, args...)}
}

// notPushed is a refusal that is forge.ErrUnpushed too.
type notPushed struct{ error }

func (u notPushed) Unwrap() []error { return []error{u.error, forge.ErrUnpushed} }

// kindOf is why an attempt that met the error failed.
func kindOf(err error) executors.ErrorKind {
	var known interface{ Fault() executors.Failure }
	var network net.Error
	switch {
	case errors.As(err, &known):
		return known.Fault().Kind
	case errors.Is(err, forge.ErrAccount):
		return executors.Authentication
	case errors.As(err, &network):
		return executors.Network
	}
	return executors.Validation
}

var (
	plainID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	fullCommit = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

// branchOf is the branch of a run: the same for every attempt, so that a repeat finds it. It is
// the one the run was given when it started; a run from before has none and keeps the older name.
func branchOf(run executors.RunInfo) string {
	if run.Branch != "" {
		return run.Branch
	}
	id := run.ID
	if len(id) > 8 {
		id = id[len(id)-8:]
	}
	return "reel/" + run.Task + "-" + id
}

// checkout refuses what is no main checkout.
func checkout(root string) error {
	if !filepath.IsAbs(root) {
		return refuse(executors.Configuration, "the project's folder is not an absolute path")
	}
	if info, err := os.Stat(filepath.Join(root, ".git")); err != nil || !info.IsDir() {
		return refuse(executors.Configuration, "%s is no repository with its own .git directory", root)
	}
	return nil
}

func program() (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", refuse(executors.Configuration, "git is not found")
	}
	return path, nil
}

// Validate refuses a request that is not for this runtime or cannot be carried out.
func (r *Runtime) Validate(ctx context.Context, req executors.Request) error {
	_, err := r.check(ctx, req)
	return err
}

// levelOf is where the run of a request ends. A preview to be shown first is the leader's work, so
// "ask" is no level of a stage.
func levelOf(run executors.RunInfo) (reach.Level, error) {
	switch {
	case run.Reach == "":
		return reach.Fallback, nil
	case run.Reach == reach.Ask || !run.Reach.Valid():
		return "", refuse(executors.Configuration, "a stage cannot take a run to %q", run.Reach)
	}
	return run.Reach, nil
}

func (r *Runtime) check(ctx context.Context, req executors.Request) (git string, err error) {
	level, err := levelOf(req.Run)
	if err != nil {
		return "", err
	}
	switch {
	case !filepath.IsAbs(r.Data) || r.Forge == nil && level != reach.Commit:
		return "", refuse(executors.Configuration, "the runtime has no forge or no data directory")
	case req.Executor.Runtime != executors.Reel:
		return "", refuse(executors.Configuration, "this runtime runs Reel's own stages, not %s", req.Executor.Runtime)
	case req.Output != artifacts.PullRequest:
		return "", refuse(executors.Configuration, "Reel has no stage of its own that writes a %q", req.Output)
	case !plainID.MatchString(req.Attempt):
		return "", refuse(executors.Configuration, "the attempt has no plain id")
	case !fullCommit.MatchString(req.BaseCommit):
		return "", refuse(executors.Configuration, "the base commit is not a full hash")
	case !plainID.MatchString(req.Run.ID) || req.Run.Task == "" || req.Run.StartedAt.IsZero():
		return "", refuse(executors.Configuration, "the request does not say whose attempt it is")
	}
	if err := checkout(req.Run.Repository); err != nil {
		return "", err
	}
	if git, err = program(); err != nil {
		return "", err
	}
	name := exec.CommandContext(ctx, git, "check-ref-format", "refs/heads/"+branchOf(req.Run))
	name.Env, name.Dir = []string{}, "/"
	if err := name.Run(); err != nil {
		return "", refuse(executors.Configuration, "the task %q does not make a branch name", req.Run.Task)
	}
	return git, nil
}

// Start validates the request and ships in the background. ctx bounds the start alone.
func (r *Runtime) Start(ctx context.Context, req executors.Request) (executors.Execution, error) {
	git, err := r.check(ctx, req)
	if ctx.Err() != nil {
		return nil, refuse(executors.Cancelled, "the start was cancelled: %w", ctx.Err())
	}
	if err != nil {
		return nil, err
	}
	bound := r.bound
	if bound == 0 {
		bound = limit
	}
	asked, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s := &shipping{
		runtime: r, request: req, program: git, asked: asked, cancelBefore: cancel, bound: bound,
		events: make(chan executors.Event, 16), done: make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		defer close(s.events)
		defer cancel()
		s.result = s.run()
		lost := int(s.lost.Load())
		s.result.Lost = &lost
	}()
	return s, nil
}

// shipping is one attempt.
type shipping struct {
	runtime *Runtime
	request executors.Request
	program string

	// Cancel and the start of what cannot be taken back, the push or the writing of the branch,
	// decide under mu which of them came first.
	mu           sync.Mutex
	cancelled    bool
	pushing      bool
	cancelBefore context.CancelFunc
	// asked ends at a cancel alone; bound is how long the ship may take beside the project's scripts.
	asked context.Context
	bound time.Duration

	// events is never waited on: what does not fit while nobody reads is dropped.
	events chan executors.Event
	done   chan struct{}
	// lost counts the events that did not fit.
	lost atomic.Int64
	// result is written before done is closed.
	result executors.Result
	tree   string
}

// Observe is closed when the attempt has ended.
func (s *shipping) Observe() <-chan executors.Event { return s.events }

// Cancel stops a ship that has not begun to push. One that has goes to its end, so that what is
// sent is also recorded. Cancel returns nil once the attempt has ended.
func (s *shipping) Cancel(ctx context.Context) error {
	s.mu.Lock()
	if !s.pushing {
		s.cancelled = true
		s.cancelBefore()
	}
	s.mu.Unlock()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Result waits for the attempt to end.
func (s *shipping) Result(ctx context.Context) (executors.Result, error) {
	select {
	case <-s.done:
		return s.result, nil
	case <-ctx.Done():
		return executors.Result{}, ctx.Err()
	}
}

// beginPush says whether the push may begin at the level: from here on neither a cancel nor a
// lowered level stops it.
func (s *shipping) beginPush(ctx context.Context, level reach.Level) error {
	// The forge is asked first, so that what can change while it answers is asked after it.
	if run := s.request.Run; run.Release {
		tip, err := s.runtime.Fresh(ctx, run.Repository, run.Account)
		if err != nil {
			return refuse(kindOf(err), "nothing was sent: it is not known whether anything was merged after the notes: %w", err)
		}
		if tip != s.request.BaseCommit {
			return refuse(executors.Validation, "nothing was sent: more was merged after the notes were written")
		}
	}
	if ask := s.runtime.Sending; ask != nil {
		to, show, yes, err := ask(ctx, s.request.Run.ID)
		if errors.Is(err, nodes.ErrUntrusted) {
			return refuse(executors.Configuration, "nothing was sent: you do not trust this project")
		}
		if err != nil {
			return refuse(executors.Configuration, "nothing was sent: the level of the project cannot be read: %w", err)
		}
		if nearer, _ := reach.Effective(level, to); nearer != level || show && level != reach.Commit && (yes == "" || yes != s.request.Run.Shown) {
			return refuse(executors.Validation, "nothing was sent: the level of the project was lowered meanwhile")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelled {
		return context.Canceled
	}
	s.pushing = true
	return nil
}

// begun reports whether the step that cannot be taken back was let begin.
func (s *shipping) begun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pushing
}

func (s *shipping) wasCancelled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelled
}

func (s *shipping) emit(kind, message string) {
	message = cut(string(artifacts.Redact([]byte(message))), 1000)
	select {
	case s.events <- executors.Event{Type: kind, Message: message, At: s.runtime.now()}:
	default:
		s.lost.Add(1)
	}
}

func (s *shipping) ended(status executors.Status, kind executors.ErrorKind, message string) executors.Result {
	return executors.Result{Status: status, TreeHash: s.tree,
		Failure: executors.Failure{Kind: kind, Message: string(artifacts.Redact([]byte(message)))}}
}

// stopped is how an attempt ends that met an error before the push began: nothing was sent.
func (s *shipping) stopped(whole context.Context, err error) executors.Result {
	switch {
	case s.wasCancelled():
		return s.ended(executors.Stopped, executors.Cancelled, "cancelled before anything was sent")
	case whole.Err() != nil:
		return s.ended(executors.Failed, executors.Timeout, "the ship took too long; nothing was sent")
	}
	return s.ended(executors.Failed, kindOf(err), err.Error())
}

func (s *shipping) failed(err error) executors.Result {
	return s.ended(executors.Failed, kindOf(err), err.Error())
}

type inputs struct {
	brief, verification []byte
	change, knowledge   artifacts.ChangeContent
	// conflict is set where the run resolves one: the work joins the branch of a pull request.
	conflict *artifacts.ConflictContent
}

func (s *shipping) inputs() (in inputs, err error) {
	contents := map[artifacts.Kind][]byte{}
	for _, i := range s.request.Inputs {
		contents[i.Kind] = i.Content
	}
	// Notes written again come with no knowledge: the run before them wrote it.
	again := s.request.Run.Release && len(contents[artifacts.Knowledge]) == 0
	for _, kind := range []artifacts.Kind{artifacts.Brief, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		if len(contents[kind]) == 0 && !(again && kind == artifacts.Knowledge) {
			return in, refuse(executors.Validation, "there is no %s to ship", kind)
		}
	}
	in.brief, in.verification = contents[artifacts.Brief], contents[artifacts.Verification]
	if artifacts.DidNotPass(artifacts.Verification, in.verification) {
		return in, refuse(executors.Validation, "the verification did not pass")
	}
	if in.change, err = artifacts.ParseChange(contents[artifacts.Change]); err != nil {
		return in, refuse(executors.Validation, "the change: %w", err)
	}
	if again {
		// The tree of no knowledge is the change's own, with no words of its own.
		in.knowledge = in.change
		in.knowledge.Summary = ""
	} else if in.knowledge, err = artifacts.ParseChange(contents[artifacts.Knowledge]); err != nil {
		return in, refuse(executors.Validation, "the knowledge: %w", err)
	}
	if in.change.Base != s.request.BaseCommit || in.knowledge.Base != s.request.BaseCommit {
		return in, refuse(executors.Validation, "the change and the knowledge are not counted from the run's base commit")
	}
	if told := contents[artifacts.Conflict]; len(told) > 0 {
		conflict, err := artifacts.ParseConflict(told)
		if err != nil {
			return in, refuse(executors.Validation, "the conflict: %w", err)
		}
		in.conflict = &conflict
	}
	return in, nil
}

// sending is what a ship is about to do, all of it worked out and none of it done.
type sending struct {
	level reach.Level
	// bare holds the commit, who is the person it is in the name of, as git's variables.
	bare repo
	who  []string
	tree string
	// verified is the tree of the change, before what the knowledge adds to it.
	verified string
	// repository, account and base are where the branch goes; none is set for a commit.
	repository    forge.Repository
	account, base string
	// shown is all that a person is shown of it, and what is sent.
	shown forge.Preview
	// version is what the commit does to the version; a merge waits for a person where it raises it.
	version artifacts.VersionChange
	// joins is the conflict the commit resolves, nil for an ordinary sending. title is then that of
	// the pull request that is there, as far as the run can tell.
	joins *artifacts.ConflictContent
	title string
	// arrived says that the branch holds the commit already: an earlier try sent it.
	arrived bool
}

// prepare works out what to send, in dir. It changes nothing outside dir: a preview is this alone.
func (s *shipping) prepare(ctx context.Context, dir string) (sending, error) {
	var none sending
	level, err := levelOf(s.request.Run)
	if err != nil {
		return none, err
	}
	in, err := s.inputs()
	if err != nil {
		return none, err
	}
	run := s.request.Run
	out := sending{level: level}
	if level != reach.Commit {
		out.repository, out.account, out.base, err = s.runtime.target(ctx, s.program, run.Repository, run.Account)
		if err != nil {
			return none, err
		}
		out.shown.Repository = out.repository.Host + "/" + out.repository.Owner + "/" + out.repository.Name
		out.shown.Account = out.account
	}
	if out.bare, err = s.fetch(ctx, dir); err != nil {
		return none, err
	}
	tree, left, err := assemble(ctx, out.bare, s.request.BaseCommit, in)
	if err != nil {
		return none, err
	}
	out.tree, out.verified, s.tree = tree, in.change.Tree, tree
	list, err := out.bare.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-only", s.request.BaseCommit+"^{tree}", tree)
	if err != nil {
		return none, refuse(executors.Validation, "%w", err)
	}
	var files, private []string
	for path := range strings.SplitSeq(string(list), "\x00") {
		if path == "" {
			continue
		}
		files = append(files, path)
		if isPrivate(path) {
			private = append(private, string(artifacts.Redact([]byte(path))))
		}
	}
	if len(private) > 0 {
		return none, refuse(executors.Validation, "these files are the person's own and are never sent: %s: take them out of the change, or commit their removal by hand, then run again", strings.Join(private, ", "))
	}
	// A name of a file may hold a key too, and these names are shown and go into the texts, the
	// artifact and the events.
	for _, paths := range [][]string{files, left} {
		for i, path := range paths {
			paths[i] = string(artifacts.Redact([]byte(path)))
		}
	}
	// At the level commit no repository is asked for, and the texts stay as they are written.
	defuse := func(text string) string { return s.runtime.defused(out.repository, text) }
	title := pullTitle(in.brief, in.knowledge.Summary, run.Task)
	if in.conflict != nil {
		out.shown.Files, out.shown.LeftOut = files, left
		out.title = withIssue(cut(defuse(title), titleLimit), run.Issue)
		return s.join(ctx, out, in, defuse)
	}
	var text string
	var parts bodyParts
	if opensPull(level) {
		var documents []string
		for _, path := range files {
			if strings.HasPrefix(path, knowledge) {
				documents = append(documents, path)
			}
		}
		parts = bodyParts{brief: in.brief, verification: in.verification, changes: in.change.Summary,
			knowledge: in.knowledge.Summary, leftOut: left, documents: documents, notes: run.Notes,
			deferred: run.Deferred, dismissed: run.Dismissed, waived: run.Waived, through: s.through(),
			run: run.ID, defuse: defuse}
		text = pullText(parts)
		out.shown.Own = ownText(title, text)
		// A person's words stand for the text they were written over and no other: what Reel has to
		// say since, such as a finding or a waiver, would else not be in them.
		if w := run.Wording; w != nil && w.Over == out.shown.Own {
			title, text, out.shown.Reworded = titled(w.Title), worded(w.Text), true
		}
		// Never more than can be sent, so that it can be saved again as it is.
		out.shown.Words = forge.PullText{Title: unbroken(title), Text: cut(unbroken(text), bodyLimit)}
	}
	title = withIssue(cut(defuse(title), titleLimit), run.Issue)
	if out.shown.Commit, out.who, err = s.commit(ctx, out.bare, tree, title, "", defuse, s.request.BaseCommit); err != nil {
		return none, err
	}
	out.shown.Files, out.shown.LeftOut = files, left
	out.shown.Branch = branchOf(run)
	if opensPull(level) {
		out.shown.Title, out.shown.Base = title, out.base
		out.shown.Body = parts.described(text)
	}
	out.shown.Digest = digest(level, out.base, out.shown)
	return out, nil
}

// isPrivate reports whether a file is Jig's own on this machine: a task's files, the runtime's, or
// the person's settings, which may hold a token. A Mac's disk folds case, so the names do too.
func isPrivate(path string) bool {
	p := strings.ToLower(path)
	return strings.HasPrefix(p, ".ai/workspace/") || strings.HasPrefix(p, ".ai/runtime/") || p == settings.OwnFile
}

func opensPull(level reach.Level) bool { return level == reach.PullRequest || level == reach.Merge }

// digest names everything of a preview, the branch a pull request goes into and the level. Each
// text stands behind its length, so that no two sets of them read alike.
func digest(level reach.Level, base string, p forge.Preview) string {
	all := sha256.New()
	put := func(texts ...string) {
		for _, text := range texts {
			fmt.Fprintf(all, "%d:%s", len(text), text)
		}
	}
	put(string(level), p.Title, p.Body, p.Branch, p.Commit, p.Repository, base, p.Account)
	for _, list := range [][]string{p.Files, p.LeftOut} {
		put(strconv.Itoa(len(list)))
		put(list...)
	}
	return hex.EncodeToString(all.Sum(nil))
}

// Preview is what the ship stage would send for the request. It works in a directory of its own,
// beside a running attempt if there is one, and leaves nothing.
func (r *Runtime) Preview(ctx context.Context, req executors.Request) (forge.Preview, error) {
	var none forge.Preview
	// Nothing of a preview is kept under the attempt's id.
	req.Attempt = "preview"
	git, err := r.check(ctx, req)
	if err != nil {
		return none, err
	}
	root := filepath.Join(r.Data, "ship")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	dir, err := os.MkdirTemp(root, "preview-")
	if err != nil {
		return none, refuse(executors.Configuration, "%w", err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := (&shipping{runtime: r, request: req, program: git}).prepare(ctx, dir)
	if err != nil {
		return none, err
	}
	// Only who looks needs it: a ship sends the commit and not its description.
	out.shown.Changes, err = r.looked(ctx, out.bare, req.BaseCommit, out.verified, out.tree)
	return out.shown, err
}

// bounded are the contexts of a stretch of the ship: before ends at a cancel, whole only when the
// ship took too long.
func (s *shipping) bounded() (before, whole context.Context, stop context.CancelFunc) {
	whole, end := context.WithTimeout(context.WithoutCancel(s.asked), s.bound)
	before, cancel := context.WithCancel(whole)
	release := context.AfterFunc(s.asked, cancel)
	return before, whole, func() {
		release()
		cancel()
		end()
	}
}

// run ships. A run that resolves a conflict never ends as a fault of the settings, which would
// suspend the project's autopilot: its own pull request is all that waits.
func (s *shipping) run() executors.Result {
	result := s.ship()
	if result.Failure.Kind == executors.Configuration &&
		slices.ContainsFunc(s.request.Inputs, func(i executors.Input) bool { return i.Kind == artifacts.Conflict }) {
		result.Failure.Kind = executors.Validation
	}
	return result
}

func (s *shipping) ship() executors.Result {
	before, whole, stop := s.bounded()
	defer func() { stop() }()
	dir, err := s.runtime.scratch(s.request.Attempt)
	if err != nil {
		return s.stopped(whole, refuse(executors.Configuration, "%w", err))
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			s.emit("state", "the repository of the attempt stayed: "+err.Error())
		}
	}()
	out, err := s.prepare(before, dir)
	if err != nil {
		return s.stopped(whole, err)
	}
	// The last lock: a criterion that waits for a check of a pull request, or was not proven here, goes
	// nowhere without one.
	for _, i := range s.request.Inputs {
		if i.Kind == artifacts.Verification && !opensPull(out.level) && len(artifacts.CIRows(i.Content))+len(artifacts.UnprovenOf(i.Content)) > 0 {
			return s.stopped(whole, refuse(executors.Validation, "a criterion is proven only by a check of a pull request or is not proven here, and the level opens none"))
		}
	}
	if left := out.shown.LeftOut; len(left) > 0 {
		s.emit("left_out", "not sent, no verified change holds them: "+strings.Join(left, ", "))
	}
	if yes := s.request.Run.Shown; yes != "" && yes != out.shown.Digest {
		return s.stopped(whole, refuse(executors.Validation, "what would be sent is no longer what was shown; nothing was sent"))
	}
	if s.request.Hooks != nil {
		if res, ended := s.gate(before, whole, dir, out); ended {
			return res
		}
		// The scripts have limits of their own, and what follows has the whole of the ship's again.
		stop()
		before, whole, stop = s.bounded()
	}
	out.version = versionOf(before, out.bare, s.request.BaseCommit, out.shown.Commit)
	if out.level == reach.Commit {
		return s.keep(before, whole, out)
	}
	return s.send(before, whole, out)
}

// keep puts the commit into the project's own repository as a new branch.
func (s *shipping) keep(before, whole context.Context, out sending) executors.Result {
	commit, branch := out.shown.Commit, out.shown.Branch
	made, err := keepBranch(before, whole, s.program, newBranch{
		bare: out.bare, root: s.request.Run.Repository, base: s.request.BaseCommit, commit: commit, name: branch,
		who: out.who, log: "reel: run " + s.request.Run.ID, begin: func() error { return s.beginPush(before, out.level) },
	})
	switch {
	case errors.Is(err, errNoBranch):
		return s.ended(executors.Failed, executors.Timeout, err.Error())
	case errors.Is(err, forge.ErrUnknown):
		return s.ended(executors.Undetermined, executors.Unknown, err.Error())
	case err != nil && s.begun():
		return s.failed(err)
	case err != nil:
		return s.stopped(whole, err)
	}
	if made {
		s.emit("branched", branch+" "+commit)
	}
	return s.recorded(out, forge.PullRequest{}, true)
}

// unknownOutcome is a step that may or may not have taken effect. It is a forge.ErrUnknown.
type unknownOutcome string

func (u unknownOutcome) Error() string { return string(u) }
func (unknownOutcome) Unwrap() error   { return forge.ErrUnknown }

var errNoBranch = errors.New("the ship took too long; no branch was made")

// newBranch is a branch to be made in the project's own repository.
type newBranch struct {
	// bare holds the commit, who is its committer as git's variables.
	bare repo
	who  []string
	// root is the project's folder, base the commit's parent.
	root, base, commit, name, log string
	// begin is asked right before the first write; its refusal leaves the repository as it was.
	begin func() error
}

// keepBranch makes the branch hold the commit, with what stands on it. One that holds it already is
// left as it is, and made is false. It never moves a ref.
func keepBranch(before, whole context.Context, program string, b newBranch) (made bool, err error) {
	commit, branch := b.commit, b.name
	into, err := unhooked(before, source(program, b.root))
	if err != nil {
		return false, refuse(executors.Configuration, "%w", err)
	}
	into.env = append(into.env, b.who...)
	ref := "refs/heads/" + branch
	// A symbolic ref would be written through, to another branch.
	if _, err := into.run(before, nil, "symbolic-ref", "-q", ref); err == nil {
		return false, refuse(executors.Validation, "%s stands for another ref; nothing is overwritten", branch)
	}
	held, clash, err := into.held(before, ref)
	switch {
	case err != nil:
		return false, refuse(executors.Configuration, "%w", err)
	case held == commit:
		return false, nil
	case held != "":
		return false, refuse(executors.Validation, "the branch %s holds other work; nothing is overwritten", branch)
	case clash != "":
		return false, refuse(executors.Validation, "the branch %s cannot be made beside %s", branch, clash)
	}
	// A worktree may stand on the name before the branch is born: making it would move it.
	trees, err := into.run(before, nil, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return false, refuse(executors.Configuration, "%w", err)
	}
	if slices.Contains(strings.Split(string(trees), "\x00"), "branch "+ref) {
		return false, refuse(executors.Validation, "a worktree stands on %s; nothing may move it", branch)
	}
	// A base only Reel's copy holds is not there yet: its history goes along, or the branch would be
	// broken.
	excluded := []string{"^" + b.base}
	if _, err := into.run(before, nil, "cat-file", "-e", b.base+"^{commit}"); err != nil {
		excluded = shared(before, b.bare, into, b.root, b.base)
	}
	if err := b.begin(); err != nil {
		return false, err
	}

	if err := transfer(whole, b.bare, into, commit, excluded...); err != nil {
		if whole.Err() != nil {
			return false, errNoBranch
		}
		return false, refuse(executors.Configuration, "%w", err)
	}
	// The old value of zeros lets git make the ref and never move one.
	if _, err := into.run(whole, nil, "update-ref", "--no-deref", "-m", b.log,
		ref, commit, strings.Repeat("0", len(commit))); err != nil {
		// Whether it was written, the ref says. It is read also when the time is up.
		asking, cancel := context.WithTimeout(context.WithoutCancel(whole), time.Minute)
		defer cancel()
		now, _, asked := into.held(asking, ref)
		switch {
		case asked != nil:
			return false, unknownOutcome("whether the branch was made is not known: " + err.Error())
		case now != commit:
			return false, refuse(executors.Validation, "the branch %s cannot be made: %w", branch, err)
		}
	}
	return true, nil
}

// pushBranch sends the commit, which the repository at there.dir has, to its branch on the forge.
// begin is asked once the branch is known not to hold other work; a branch that holds the commit
// already is left, and pushed is false. With from the branch is one that is there: it holds from or
// the commit, and is not made anew when it is gone.
func pushBranch(before, whole context.Context, there remote, commit, branch, from string, begin func() error) (pushed bool, err error) {
	held, err := there.head(before, branch)
	switch {
	case err != nil:
		return false, err
	case held == "" && from != "":
		return false, refuse(executors.Validation, "the branch %s is not there any more", branch)
	case held != "" && held != commit && held != from:
		return false, refuse(executors.Validation, "the branch %s holds other work; nothing is overwritten", branch)
	}
	if err := begin(); err != nil {
		return false, err
	}
	if held == commit {
		return false, nil
	}
	if err := there.push(whole, commit, branch); err != nil {
		// Whether it arrived, only the forge knows.
		now, asked := there.head(whole, branch)
		switch {
		case asked != nil:
			return false, unknownOutcome("whether the branch was pushed is not known: " + err.Error())
		case now != commit:
			return false, err
		}
	}
	return true, nil
}

// openPull returns the open pull request of the head branch, or opens one, so that a repeat opens no
// second. begin is asked right before one is opened.
func (r *Runtime) openPull(ctx context.Context, repository forge.Repository, account string, p forge.NewPullRequest, begin func() error) (forge.PullRequest, error) {
	var none forge.PullRequest
	pr, found, err := r.Forge.Find(ctx, repository, account, p.Head)
	switch {
	case err != nil && ctx.Err() != nil:
		return none, refuse(executors.Timeout, "the branch is pushed; the ship took too long to open the pull request")
	case err != nil:
		return none, err
	case found:
		return pr, nil
	}
	if err := begin(); err != nil {
		return none, err
	}
	if pr, err = r.Forge.Open(ctx, repository, account, p); err != nil {
		// One may be there all the same: the answer was lost, or somebody else opened it.
		if again, found, findErr := r.Forge.Find(ctx, repository, account, p.Head); findErr == nil && found {
			return again, nil
		}
		if errors.Is(err, forge.ErrUnknown) || ctx.Err() != nil {
			return none, unknownOutcome("whether the pull request was opened is not known: " + err.Error())
		}
		return none, err
	}
	return pr, nil
}

// send pushes the commit to its branch on the forge and, if the level says so, opens the pull request.
func (s *shipping) send(before, whole context.Context, out sending) executors.Result {
	commit, branch := out.shown.Commit, out.shown.Branch
	repository, account := out.repository, out.account
	there := s.runtime.remote(s.program, out.bare.dir, repository, account)
	from, begin := "", func() error { return s.beginPush(before, out.level) }
	if c := out.joins; c != nil {
		from, begin = c.Commit, func() error {
			// What was sent before is recorded as sent, whatever became of its pull request since.
			if !out.arrived {
				if err := s.stillOpen(before, out); err != nil {
					return err
				}
			}
			return s.beginPush(before, out.level)
		}
	}
	pushed, err := pushBranch(before, whole, there, commit, branch, from, begin)
	switch {
	case errors.Is(err, forge.ErrUnknown):
		return s.ended(executors.Undetermined, executors.Unknown, err.Error())
	case err != nil && s.begun():
		return s.failed(err)
	case err != nil:
		return s.stopped(whole, err)
	}
	if pushed {
		s.emit("pushed", branch+" "+commit)
	}
	if c := out.joins; c != nil {
		// The pull request is there: none is opened, and its text stays.
		s.emit("titled", out.title)
		return s.recorded(out, forge.PullRequest{URL: c.URL, Number: c.Number}, false)
	}
	if !opensPull(out.level) {
		return s.recorded(out, forge.PullRequest{}, false)
	}

	// Told on its own for the scripts that run later: what is kept of the pull request has no title.
	s.emit("titled", out.shown.Title)
	pr, err := s.runtime.openPull(whole, repository, account,
		forge.NewPullRequest{Title: out.shown.Title, Body: out.shown.Body, Head: branch, Base: out.base},
		func() error { return nil })
	switch {
	case errors.Is(err, forge.ErrUnknown):
		return s.ended(executors.Undetermined, executors.Unknown, err.Error())
	case err != nil:
		return s.failed(err)
	}
	s.emit("pull_request", pr.URL)
	return s.recorded(out, pr, false)
}

// recorded is the result of a ship that got where its level says. pr is empty when none was opened,
// local says that the branch is in the project's own repository.
func (s *shipping) recorded(out sending, pr forge.PullRequest, local bool) executors.Result {
	content, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{
		URL: pr.URL, Number: pr.Number, Branch: out.shown.Branch, Commit: out.shown.Commit, Local: local,
		LeftOut: out.shown.LeftOut, Version: out.version})
	if err != nil {
		return s.failed(refuse(executors.Validation, "%w", err))
	}
	return executors.Result{Status: executors.Completed, Kind: artifacts.PullRequest, Artifact: content, TreeHash: out.tree}
}

// unhooked is the repository with every hook its settings name switched off. core.hooksPath stops
// only the hooks of a directory; git 2.54 also runs a hook.<name>.command.
func unhooked(ctx context.Context, g repo) (repo, error) {
	list, err := g.run(ctx, nil, "config", "-z", "--name-only", "--get-regexp", `^hook\.`)
	var exit *exec.ExitError
	switch {
	// git says 1 when no setting matches.
	case errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil:
		return g, nil
	case err != nil:
		return g, err
	}
	var env []string
	count := 0
	for key := range strings.SplitSeq(string(list), "\x00") {
		last := strings.LastIndex(key, ".")
		if last <= len("hook") {
			continue
		}
		// As variables, since a name may hold what "-c name=value" would take apart.
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s.enabled", count, key[:last]),
			fmt.Sprintf("GIT_CONFIG_VALUE_%d=false", count))
		count++
	}
	g.env = append(append(slices.Clip(g.env), env...), "GIT_CONFIG_COUNT="+strconv.Itoa(count))
	return g, nil
}

// held is the commit a ref of the repository holds, "" when there is none. clash is a ref that
// leaves no room for it, above its name or below.
func (g repo) held(ctx context.Context, ref string) (commit, clash string, err error) {
	// The patterns take the refs below a name too.
	out, err := g.run(ctx, nil, "for-each-ref", "--format=%(refname) %(objectname)", ref, path.Dir(ref))
	if err != nil {
		return "", "", err
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		switch name, object, _ := strings.Cut(line, " "); {
		case name == ref:
			commit = object
		case strings.HasPrefix(name, ref+"/") || strings.HasPrefix(ref, name+"/"):
			clash = name
		}
	}
	return commit, clash, nil
}

// scratch makes the directory of an attempt and removes those a crash left long ago.
func (r *Runtime) scratch(attempt string) (string, error) {
	root := filepath.Join(r.Data, "ship")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	old, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, e := range old {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 6*limit {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
	dir := filepath.Join(root, attempt)
	return dir, os.Mkdir(dir, 0o700)
}

// Ready is asked before a run's first token: whether its work could be taken as far as to. For a
// commit that is a matter of this machine alone. Otherwise account "" stands for the only one known,
// and commit, what the run starts from, has to be in the default branch as that is on the forge, or
// the branch would carry what is not the run's.
func (r *Runtime) Ready(ctx context.Context, root, account, commit string, to reach.Level) error {
	if !fullCommit.MatchString(commit) {
		return refuse(executors.Configuration, "the base commit is not a full hash")
	}
	if err := checkout(root); err != nil {
		return err
	}
	git, err := program()
	if err != nil {
		return err
	}
	if to == reach.Commit {
		_, _, err := identity(ctx, git, root)
		return err
	}
	if r.Forge == nil {
		return refuse(executors.Configuration, "the runtime has no forge")
	}
	repository, account, base, err := r.target(ctx, git, root, account)
	if err != nil {
		return err
	}
	tip, err := r.remote(git, "/", repository, account).head(ctx, base)
	if err != nil {
		return err
	}
	if tip == "" {
		return refuse(executors.Configuration, "%w: there is no branch %s there; push it first", ErrNotOnForge, base)
	}
	if tip == commit {
		return nil
	}
	// A commit the person has not fetched is one Reel fetched into its copy, so both are asked.
	copy := ""
	if r.Copies != nil {
		if dir := r.Copies.Of(root); checkout(dir) == nil {
			copy = dir
		}
	}
	asked := func(dir string) repo {
		if dir == copy {
			return ofReel(git, dir)
		}
		return source(git, dir)
	}
	within := func(dir, ref string) bool {
		_, err := asked(dir).run(ctx, nil, "merge-base", "--is-ancestor", commit, ref)
		return err == nil
	}
	// A repository that has the forge's tip can tell, and its no stands.
	told := false
	for _, dir := range []string{root, copy} {
		if dir == "" {
			continue
		}
		if _, err := asked(dir).run(ctx, nil, "cat-file", "-e", tip+"^{commit}"); err != nil {
			continue
		}
		if within(dir, tip) {
			return nil
		}
		told = true
		// Unless its history is cut short: then the copy, which has all of it, may know better.
		if _, err := os.Lstat(filepath.Join(dir, ".git", "shallow")); err != nil {
			break
		}
	}
	// Neither has the tip: what was fetched before was pushed. The copy's ref says so only of the
	// repository and branch it was fetched from.
	if !told {
		if within(root, "refs/remotes/origin/"+base) {
			return nil
		}
		if copy != "" {
			from, err := ofReel(git, copy).text(ctx, "config", "--get", fromKey)
			if err == nil && from == fetchedFrom(repository, base) && within(copy, copyRef) {
				return nil
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return notPushed{refuse(executors.Configuration, "%w: %s is not known to be in %s; push it, or fetch and start from that branch",
		ErrNotOnForge, commit[:12], base)}
}

// target is where a checkout's work goes: the repository of its origin, the account to act as and
// the default branch.
func (r *Runtime) target(ctx context.Context, git, root, account string) (forge.Repository, string, string, error) {
	repository, err := r.origin(ctx, git, root)
	if err != nil {
		return forge.Repository{}, "", "", err
	}
	account, base, err := r.as(ctx, repository, account)
	if err != nil {
		return forge.Repository{}, "", "", err
	}
	return repository, account, base, nil
}

// origin is the repository of the forge that a checkout's origin names.
func (r *Runtime) origin(ctx context.Context, git, root string) (forge.Repository, error) {
	var none forge.Repository
	// The person's settings count here: they may write their addresses short.
	address, err := person(git, root).run(ctx, nil, "remote", "get-url", "origin")
	if err != nil {
		return none, refuse(executors.Configuration, "%w: %s has no remote named origin", ErrNoRepository, root)
	}
	// The address may hold a password, so it goes into no error.
	repository, ok, err := r.Forge.Parse(ctx, strings.TrimSpace(string(address)))
	if err != nil {
		return none, &refusal{kindOf(err), err}
	}
	if !ok {
		// Only the host is told of an address nobody read.
		if repository.Host != "" {
			return none, refuse(executors.Configuration, "%w: point origin of %s at a repository of %s or of a GitLab; if %s is a GitLab, sign in with: %s",
				ErrNoRepository, root, host, repository.Host, r.Forge.Words(repository).SignIn)
		}
		return none, refuse(executors.Configuration, "%w: point origin of %s at a repository of %s", ErrNoRepository, root, host)
	}
	return repository, nil
}

// as proves that the account, or the only one known when it is "", may write to the repository, and
// returns it with the default branch.
func (r *Runtime) as(ctx context.Context, repository forge.Repository, account string) (string, string, error) {
	if account == "" {
		logins, err := r.Forge.Accounts(ctx, repository)
		switch {
		case err != nil:
			return "", "", &refusal{kindOf(err), err}
		case len(logins) == 0:
			return "", "", refuse(executors.Authentication, "%w: no account of %s is known here; sign in with: %s",
				forge.ErrAccount, repository.Host, r.Forge.Words(repository).SignIn)
		case len(logins) > 1:
			return "", "", &refusal{executors.Configuration, &ChooseAccount{Logins: logins, Service: r.Forge.Words(repository).Service}}
		}
		account = logins[0]
	}
	base, err := r.Forge.Check(ctx, repository, account)
	if err != nil {
		return "", "", &refusal{kindOf(err), err}
	}
	return account, base, nil
}

// at is the repository a pull request is in, who asks about it and the default branch there. It refuses
// when the checkout's origin is no longer that repository: what is asked, or merged, would be another
// one's.
func (r *Runtime) at(ctx context.Context, root, account string, pull artifacts.PullRequestContent) (
	forge.Repository, string, string, error,
) {
	var none forge.Repository
	switch {
	case r.Forge == nil:
		return none, "", "", refuse(executors.Configuration, "the runtime has no forge")
	case pull.Number < 1 || pull.Local:
		return none, "", "", refuse(executors.Configuration, "no pull request was opened")
	}
	if err := checkout(root); err != nil {
		return none, "", "", err
	}
	git, err := program()
	if err != nil {
		return none, "", "", err
	}
	repository, err := r.origin(ctx, git, root)
	if err != nil {
		return none, "", "", err
	}
	// What an address of the repository looks like, its forge knows.
	if !r.Forge.Owns(repository, pull.URL) {
		return none, "", "", refuse(executors.Configuration, "origin of %s is no longer the repository of the pull request", root)
	}
	account, base, err := r.as(ctx, repository, account)
	if err != nil {
		return none, "", "", err
	}
	return repository, account, base, nil
}

// State is how the pull request of a run stands now.
func (r *Runtime) State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error) {
	repository, account, _, err := r.at(ctx, root, account, pull)
	if err != nil {
		return forge.State{}, err
	}
	return r.Forge.State(ctx, repository, account, pull.Number, required)
}

// Ending is how the pull request of a run ended, of the commit the run sent. A merge into another branch
// than the default one does not hold it.
func (r *Runtime) Ending(ctx context.Context, root, account string, pull artifacts.PullRequestContent) (forge.Ending, error) {
	repository, account, base, err := r.at(ctx, root, account, pull)
	if err != nil {
		return forge.Ending{}, err
	}
	end, err := r.Forge.Ending(ctx, repository, account, pull.Number, pull.Commit)
	end.Holds = end.Holds && end.Base == base
	return end, err
}

// Reviews is what the forge holds of the review of the pull request of a run.
func (r *Runtime) Reviews(ctx context.Context, root, account string, pull artifacts.PullRequestContent) (forge.Reviews, error) {
	repository, account, _, err := r.at(ctx, root, account, pull)
	if err != nil {
		return forge.Reviews{}, err
	}
	return r.Forge.Reviews(ctx, repository, account, pull.Number)
}

// Merge merges the pull request of a run, as the commit the run sent and as no other, once the required
// checks passed on it.
func (r *Runtime) Merge(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) error {
	repository, account, _, err := r.at(ctx, root, account, pull)
	if err != nil {
		return err
	}
	return r.Forge.Merge(ctx, repository, account, pull.Number, pull.Commit, required)
}

// fetch makes the attempt's bare repository and brings the base commit with its history into it.
func (s *shipping) fetch(ctx context.Context, dir string) (repo, error) {
	return s.runtime.bareAt(ctx, s.program, dir, s.request.Run.Repository, s.request.BaseCommit)
}

// emptyRepository makes a bare repository of Reel's under dir, for commits named as commit is. No
// setting of the person's reaches it.
func emptyRepository(ctx context.Context, program, dir, commit string) (repo, error) {
	format := "sha1"
	if len(commit) == 64 {
		format = "sha256"
	}
	bare := repo{program: program, dir: filepath.Join(dir, "repo"), env: isolated(dir)}
	bare.args = []string{"--git-dir=" + bare.dir}
	start := repo{program: program, dir: dir, env: bare.env}
	if _, err := start.run(ctx, nil, "init", "-q", "--bare", "--template=", "--object-format="+format, bare.dir); err != nil {
		return bare, refuse(executors.Configuration, "%w", err)
	}
	return bare, nil
}

// bareAt makes a bare repository of Reel's under dir that holds the commit of the project at root,
// with its history.
func (r *Runtime) bareAt(ctx context.Context, program, dir, root, base string) (repo, error) {
	bare, err := emptyRepository(ctx, program, dir, base)
	if err != nil {
		return bare, err
	}
	holding, err := r.Holding(ctx, root, base)
	if err != nil {
		return bare, refuse(executors.Configuration, "the project has no commit %s: %w", base, err)
	}
	read := source(program, holding)
	if _, err := read.run(ctx, nil, "cat-file", "-e", base+"^{commit}"); err != nil {
		return bare, refuse(executors.Configuration, "the project has no commit %s", base)
	}
	if err := transfer(ctx, read, bare, base); err != nil {
		return bare, refuse(executors.Configuration, "%w", err)
	}
	// A shallow repository ends where this file says; without it git misses the parents.
	shallow, err := os.ReadFile(filepath.Join(holding, ".git", "shallow"))
	if err == nil {
		err = os.WriteFile(filepath.Join(bare.dir, "shallow"), shallow, 0o600)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return bare, refuse(executors.Configuration, "%w", err)
	}
	return bare, nil
}

// rebuild applies the patch of a change to the base in the index of the bare repository, and refuses
// one that does not give the tree it was taken from.
func rebuild(ctx context.Context, bare repo, base, what string, c artifacts.ChangeContent) error {
	if _, err := bare.run(ctx, nil, "read-tree", base); err != nil {
		return refuse(executors.Configuration, "%w", err)
	}
	if _, err := bare.run(ctx, strings.NewReader(c.Patch), "apply", "--cached", "--whitespace=nowarn"); err != nil {
		return refuse(executors.Validation, "the patch of the %s does not apply: %w", what, err)
	}
	got, err := bare.text(ctx, "write-tree")
	switch {
	case err != nil:
		return refuse(executors.Validation, "%w", err)
	case got != c.Tree:
		return refuse(executors.Validation, "the patch of the %s does not give its tree", what)
	}
	return nil
}

// assemble builds the tree to send and names what of the knowledge's tree is left out of it.
//
// What is sent is the verified change plus what consolidation did under .ai/knowledge/.
func assemble(ctx context.Context, bare repo, base string, in inputs) (tree string, left []string, err error) {
	tree, left, changed, added, err := compose(ctx, bare, base, in.change, in.knowledge)
	if err != nil {
		return "", nil, err
	}
	if len(changed) > 0 {
		return "", nil, refuse(executors.Validation, "what was verified is no longer what lies there, changed after the verification: %s",
			strings.Join(changed[:min(len(changed), 20)], ", "))
	}
	return tree, left, oneCase(ctx, bare, tree, added)
}

// compose is the tree of the change with the knowledge that consolidation's own tree holds. left
// and changed are the files outside the knowledge that only that tree has, and that it changed or
// removed; added are the documents taken from it. Both patches are applied anew, and each has to
// give the tree it was taken from.
func compose(ctx context.Context, bare repo, base string, change, written artifacts.ChangeContent) (tree string, left, changed, added []string, err error) {
	fail := func(err error) (string, []string, []string, []string, error) { return "", nil, nil, nil, err }
	if err := rebuild(ctx, bare, base, "change", change); err != nil {
		return fail(err)
	}
	if err := rebuild(ctx, bare, base, "knowledge", written); err != nil {
		return fail(err)
	}

	between, err := differing(ctx, bare, change.Tree, written.Tree)
	if err != nil {
		return fail(err)
	}
	var removed, set strings.Builder
	for _, d := range between {
		switch {
		// The path is compared exactly: one that differs in case is not the knowledge's.
		case !strings.HasPrefix(d.path, knowledge):
			if d.status == "A" {
				left = append(left, d.path)
			} else {
				changed = append(changed, d.path)
			}
		case d.status == "D":
			removed.WriteString(indexLine("0", strings.Repeat("0", len(base)), d.path))
		case !ordinary(d.mode):
			return fail(refuse(executors.Validation, "the knowledge holds what is not a regular file: %s", d.path))
		default:
			set.WriteString(indexLine(d.mode, d.object, d.path))
			added = append(added, d.path)
		}
	}
	if _, err := bare.run(ctx, nil, "read-tree", change.Tree); err != nil {
		return fail(refuse(executors.Configuration, "%w", err))
	}
	if _, err := bare.run(ctx, strings.NewReader(removed.String()+set.String()), "update-index", "-z", "--index-info"); err != nil {
		return fail(refuse(executors.Validation, "%w", err))
	}
	if tree, err = bare.text(ctx, "write-tree"); err != nil {
		return fail(refuse(executors.Validation, "%w", err))
	}
	return tree, left, changed, added, nil
}

// difference is one file that two trees do not hold alike: its mode and object in the first and in
// the second, and git's letter for what became of it.
type difference struct {
	path, oldMode, oldObject, mode, object, status string
}

func differing(ctx context.Context, bare repo, from, to string) (out []difference, err error) {
	raw, err := bare.run(ctx, nil, "diff-tree", "-r", "-z", "--no-renames", "--no-abbrev", from, to)
	if err != nil {
		return nil, refuse(executors.Validation, "%w", err)
	}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		is := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(is) != 5 {
			return nil, refuse(executors.Unknown, "git listed the difference in a form of its own")
		}
		out = append(out, difference{fields[i+1], is[0], is[2], is[1], is[3], is[4]})
	}
	return out, nil
}

// indexLine is a line of update-index that puts an object at path; the mode 0 takes the path out.
func indexLine(mode, object, path string) string { return mode + " " + object + "\t" + path + "\x00" }

func ordinary(mode string) bool { return mode == "100644" || mode == "100755" }

// oneCase refuses knowledge under a name that differs only in case from another of the tree: on
// the person's disk the two would be one file.
func oneCase(ctx context.Context, bare repo, tree string, added []string) error {
	if len(added) == 0 {
		return nil
	}
	list, err := bare.run(ctx, nil, "ls-tree", "-r", "-z", "--name-only", "--full-tree", tree)
	if err != nil {
		return refuse(executors.Validation, "%w", err)
	}
	// Every file and every folder on its way, by its name in lower case.
	names := map[string]string{}
	var clashes []string
	each := func(path string, see func(string)) {
		for i := 0; i <= len(path); i++ {
			if i == len(path) || path[i] == '/' {
				see(path[:i])
			}
		}
	}
	for path := range strings.SplitSeq(string(list), "\x00") {
		each(path, func(name string) {
			low := strings.ToLower(name)
			if first, ok := names[low]; ok && first != name {
				clashes = append(clashes, low)
			}
			names[low] = name
		})
	}
	for _, path := range added {
		var clash bool
		each(path, func(name string) { clash = clash || slices.Contains(clashes, strings.ToLower(name)) })
		if clash {
			return refuse(executors.Validation, "the knowledge holds %s, which differs only in case from another name", path)
		}
	}
	return nil
}

// identity is the name and the e-mail the person commits under in this checkout.
func identity(ctx context.Context, git, root string) (string, string, error) {
	mine := person(git, root)
	setting := func(name string) (string, error) {
		value, err := mine.text(ctx, "config", "--get", name)
		if err != nil || value == "" {
			return "", refuse(executors.Configuration, "git has no %s for this project; set it with: git config %s \"…\"", name, name)
		}
		return value, nil
	}
	name, err := setting("user.name")
	if err != nil {
		return "", "", err
	}
	email, err := setting("user.email")
	if err != nil {
		return "", "", err
	}
	return name, email, nil
}

// commit commits the tree on the base in the person's name. The same inputs give the same commit,
// so that a repeated ship finds what it pushed. who is the committer, as git's variables.
func (s *shipping) commit(ctx context.Context, bare repo, tree, title, more string, defuse func(string) string, parents ...string) (commit string, who []string, err error) {
	message := title + "\n\nReel run " + s.request.Run.ID + ", task " + s.request.Run.Task + "\n"
	if more != "" {
		message += "\n" + cut(defuse(neutral(string(artifacts.Redact([]byte(more))))), bodyLimit) + "\n"
	}
	// The forge acts on a commit message as on a body.
	if left := block("Deferred findings", s.request.Run.Deferred); left != "" {
		message += "\n" + cut(defuse(neutral(string(artifacts.Redact([]byte(left))))), bodyLimit) + "\n"
	}
	if waived := block("Hook waivers", s.request.Run.Waived); waived != "" {
		message += "\n" + cut(defuse(neutral(string(artifacts.Redact([]byte(waived))))), bodyLimit) + "\n"
	}
	message = unsaid(message)
	if through := s.through(); through != "" {
		message += "\n" + through + "\n"
	}
	return commitOn(ctx, s.program, bare, s.request.Run.Repository, tree, message, s.request.Run.StartedAt, parents...)
}

// through is the line that says how far a release's notes go, "" for other work: Jig reads it, and
// Reel does to tell what a release described.
func (s *shipping) through() string {
	if !s.request.Run.Release {
		return ""
	}
	return "Release-Notes-Through: " + s.request.BaseCommit
}

var saidThrough = regexp.MustCompile(`(?m)^Release-Notes-Through:`)

// unsaid keeps a line of a text from being read as the word on how far notes go, which is Reel's
// alone: Jig takes the first such line it finds. The line stays to be read, as a quote.
func unsaid(text string) string { return saidThrough.ReplaceAllString(text, "> $0") }

// commitOn commits the tree on the parents, authored by the person who commits in the checkout at
// root, at the given time.
func commitOn(ctx context.Context, program string, bare repo, root, tree, message string, at time.Time, parents ...string) (commit string, who []string, err error) {
	name, email, err := identity(ctx, program, root)
	if err != nil {
		return "", nil, err
	}
	date := "@" + strconv.FormatInt(at.Unix(), 10) + " +0000"
	for _, role := range []string{"AUTHOR", "COMMITTER"} {
		bare.env = append(slices.Clip(bare.env), "GIT_"+role+"_NAME="+name, "GIT_"+role+"_EMAIL="+email, "GIT_"+role+"_DATE="+date)
	}
	args := []string{"commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	made, err := bare.run(ctx, strings.NewReader(message), append(args, "-F", "-")...)
	if err != nil {
		return "", nil, refuse(executors.Configuration, "%w", err)
	}
	return string(bytes.TrimSpace(made)), []string{"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}, nil
}

// repo runs git: in a directory, with a whole environment and arguments before every command.
type repo struct {
	program, dir string
	env, args    []string
	// only are the subcommands run in a person's folder, nil in a repository of Reel's.
	only []string
}

// Nothing of a repository or of the person's settings makes git run a program.
var quiet = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.askPass=",
	// A patch must not name .git, under a name a file system takes for it either.
	"-c", "core.protectHFS=true", "-c", "core.protectNTFS=true", "-c", "core.autocrlf=false"}

// command is git that ends with everything it started when ctx does.
func (g repo) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, g.program, slices.Concat(quiet, g.args, args)...)
	cmd.Dir, cmd.Env = g.dir, g.env
	cmd.Err = cmp.Or(g.gitHeld(), g.foreign(args), cmd.Err)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// foreign refuses a subcommand that is not one of those run in a person's folder: one that reads its
// files, or shows a commit, would have to do without the folder's settings, and these calls do not.
func (g repo) foreign(args []string) error {
	if g.only == nil {
		return nil
	}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case args[i] == "--literal-pathspecs":
		case slices.Contains(g.only, args[i]):
			return nil
		default:
			return fmt.Errorf("git %s is not run in a person's folder", args[i])
		}
	}
	return errors.New("a git command without a subcommand is not run in a person's folder")
}

// gitHeld fails where one of the folders the command reads is of a project git is held off.
func (g repo) gitHeld() error {
	folders := []string{g.dir}
	for _, arg := range g.args {
		if at, ok := strings.CutPrefix(arg, "--git-dir="); ok {
			folders = append(folders, at)
		}
	}
	for _, folder := range folders {
		if err := workspace.GitHeld(folder); err != nil {
			return err
		}
	}
	return nil
}

// run returns the output of a command. The error of a failed one quotes what git said, cleared of
// known secrets.
func (g repo) run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := g.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = stdin, &stderr
	out, err := cmd.Output()
	if err != nil {
		said := cut(strings.ToValidUTF8(string(artifacts.Redact(bytes.TrimSpace(stderr.Bytes()))), ""), 500)
		return out, fmt.Errorf("git %s: %w: %s", args[0], errors.Join(ctx.Err(), err), said)
	}
	return out, nil
}

// text is run for a command that answers in one line.
func (g repo) text(ctx context.Context, args ...string) (string, error) {
	out, err := g.run(ctx, nil, args...)
	return string(bytes.TrimSpace(out)), err
}

// inherited is the environment with the named variables of Reel's own and nothing else of it.
func inherited(names []string, more ...string) []string {
	env := []string{"LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0"}
	for _, name := range append([]string{"PATH"}, names...) {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env, more...)
}

var unconfigured = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1"}

// isolated is for work on this machine: no setting of the person's reaches it, and nothing is
// fetched or sent.
func isolated(home string) []string {
	return inherited(nil, append([]string{"HOME=" + home, "GIT_ALLOW_PROTOCOL=none"}, unconfigured...)...)
}

// source reads the .git of a repository that may be the person's, and nothing of its files.
func source(program, root string) repo {
	r := ofReel(program, root)
	r.only = []string{"cat-file", "config", "for-each-ref", "index-pack", "ls-tree", "merge-base",
		"pack-objects", "rev-list", "rev-parse", "symbolic-ref", "update-ref", "worktree"}
	return r
}

// ofReel is a copy Reel keeps, or makes: its settings are Reel's own.
func ofReel(program, dir string) repo {
	return repo{program: program, dir: "/", env: isolated(os.DevNull), args: []string{"--git-dir=" + filepath.Join(dir, ".git")}}
}

// person reads the checkout's settings as the person has them.
func person(program, root string) repo {
	return repo{program: program, dir: "/", env: inherited([]string{"HOME", "XDG_CONFIG_HOME"}),
		args: []string{"--git-dir=" + filepath.Join(root, ".git")}, only: []string{"config", "remote"}}
}

// transfer packs the commit and its history in one repository straight into the other, but for
// what the excluded revisions ("^commit") already hold there.
func transfer(ctx context.Context, from, to repo, commit string, excluded ...string) error {
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	// The parent's ends are closed once both run: a half that dies then ends the other.
	defer read.Close()
	defer write.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pack := from.command(ctx, "pack-objects", "--revs", "--stdout", "-q")
	index := to.command(ctx, "index-pack", "--stdin")
	var packed, indexed bytes.Buffer
	pack.Stdin, pack.Stdout, pack.Stderr = strings.NewReader(strings.Join(append([]string{commit}, excluded...), "\n")+"\n"), write, &packed
	index.Stdin, index.Stderr = read, &indexed
	if err := pack.Start(); err != nil {
		return err
	}
	if err := index.Start(); err != nil {
		cancel()
		_ = pack.Wait()
		return err
	}
	_, _ = read.Close(), write.Close()
	indexErr, packErr := index.Wait(), pack.Wait()
	if indexErr == nil && packErr == nil {
		return nil
	}
	return errors.Join(ctx.Err(), fmt.Errorf("copying commit %s: pack-objects: %v: %s; index-pack: %v: %s",
		commit, packErr, packed.String(), indexErr, indexed.String()))
}

// remote is the forge's side of git, run from dir.
type remote struct {
	program, dir, address string
	settings              []string
	// signIn is the command that signs an account of the forge in.
	signIn string
}

// remote is the forge's side of git for the repository, run from dir as the account.
func (r *Runtime) remote(program, dir string, repository forge.Repository, account string) remote {
	address, settings := r.Forge.Remote(repository, account)
	return remote{program: program, dir: dir, address: address, settings: settings, signIn: r.Forge.Words(repository).SignIn}
}

// git reaches the forge: the person's home is where gh and glab keep the accounts, and no setting
// of git's is read, which could send the push, and the token with it, elsewhere.
func (r remote) git(args ...string) (repo, []string) {
	env := inherited([]string{"HOME", "USER", "LANG", "GH_CONFIG_DIR", "GLAB_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR",
		"DBUS_SESSION_BUS_ADDRESS", "HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"}, unconfigured...)
	// A transfer that stands still ends by itself, also when Reel is gone.
	config := []string{"-c", "http.followRedirects=false", "-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=120",
		// The default branch has often moved past what the checkout knows. Without asking what both
		// sides have, git would then send the whole history.
		"-c", "push.negotiate=true"}
	return repo{program: r.program, dir: r.dir, env: env, args: append(config, r.settings...)}, args
}

// explained is why git did not get through to the forge.
func (r remote) explained(err error) error {
	said := err.Error()
	for _, sign := range []string{"Authentication failed", "could not read Username", "could not read Password",
		"Permission denied", "Repository not found", "returned error: 401", "returned error: 403"} {
		if strings.Contains(said, sign) {
			return refuse(executors.Authentication, "the forge did not let the account in; sign it in with: %s: %w", r.signIn, err)
		}
	}
	return refuse(executors.Network, "the forge was not reached: %w", err)
}

// head is the commit a branch holds on the forge, "" when there is no such branch.
func (r remote) head(ctx context.Context, branch string) (string, error) {
	git, args := r.git("ls-remote", r.address, "refs/heads/"+branch)
	out, err := git.run(ctx, nil, args...)
	if err != nil {
		return "", r.explained(err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		// A pattern matches the ends of longer names too.
		if object, name, _ := strings.Cut(line, "\t"); name == "refs/heads/"+branch {
			return object, nil
		}
	}
	return "", nil
}

// push sends the commit to the branch, never by force.
func (r remote) push(ctx context.Context, commit, branch string) error {
	git, args := r.git("push", "--porcelain", "--no-verify", "--no-follow-tags", r.address, commit+":refs/heads/"+branch)
	out, err := git.run(ctx, nil, args...)
	return r.refusedRef(branch, out, err)
}

// delete removes the branch from the forge while it holds the commit, and no other way. With an
// expected value the flag forces nothing: it is git's only deletion on such a condition.
func (r remote) delete(ctx context.Context, commit, branch string) error {
	git, args := r.git("push", "--porcelain", "--no-verify", "--no-follow-tags",
		"--force-with-lease=refs/heads/"+branch+":"+commit, r.address, ":refs/heads/"+branch)
	out, err := git.run(ctx, nil, args...)
	return r.refusedRef(branch, out, err)
}

// refusedRef is why a push of one branch failed, nil where it did not.
func (r remote) refusedRef(branch string, out []byte, err error) error {
	if err == nil {
		return nil
	}
	// A line that begins with ! is the refusal of one ref.
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.HasPrefix(line, "!") {
			_, why, _ := strings.Cut(strings.TrimPrefix(line, "!\t"), "\t")
			return refuse(executors.Validation, "the forge refused the branch %s: %s", branch, cut(why, 200))
		}
	}
	return r.explained(err)
}
