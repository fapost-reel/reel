package lead_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

const (
	root = "/work/app"
	head = "1111111111111111111111111111111111111111"
	// base is where the runs the autopilot takes by itself start.
	base = "2222222222222222222222222222222222222222"
)

// judgedOne is what the agent wrote in a verification Reel wrote: one row, proven.
const judgedOne = "\n## The agent's report\n\n## Judged\n\n- proven | the brief | go test\n"

// content is text in the form its kind asks for.
func content(kind artifacts.Kind) []byte {
	text := "# " + string(kind) + "\n"
	hash := strings.Repeat("0", 40)
	var out []byte
	var err error
	switch kind {
	case artifacts.Verification:
		return []byte("---\nresult: passed\njudged: 1\n---\n\n## Checks run by Reel\n\ngo: tests (go test): pass (go version go9)\n\n## The agent's report\n\n" + text + "## Judged\n\n- proven | the brief | go test\n")
	case artifacts.Review:
		return []byte("---\nresult: passed\nfindings: 0\n---\n" + text + "## Findings\nNone\n")
	case artifacts.Classification:
		return []byte("---\nclass: T1\nclass_reason: one component\n---\n" + text)
	case artifacts.Change, artifacts.Knowledge:
		out, err = artifacts.EncodeChange(artifacts.ChangeContent{Summary: text, Base: hash, Tree: hash, Patch: "patch of " + string(kind)})
	case artifacts.PullRequest:
		out, err = artifacts.EncodePullRequest(artifacts.PullRequestContent{URL: "https://example.invalid/pull/1", Number: 1, Branch: "b", Commit: hash,
			Version: artifacts.VersionChange{Known: true}})
	default:
		return []byte(text)
	}
	if err != nil {
		panic(err)
	}
	return out
}

var usage = []journal.Measurement{{Metric: "tokens.output", Unit: "token", Source: "result", Availability: journal.Unavailable, MethodVersion: "1"}}

// turn is what one attempt of the fake agent does.
type turn struct {
	startErr error
	// result is what the attempt ends with; the stage's output when nil.
	result *executors.Result
	// hold keeps it running until it is cancelled; deaf keeps it running even then.
	hold, deaf bool
	// says are events it tells beside the usual two.
	says []executors.Event
}

// agent stands for every runtime, Reel's own included.
type agent struct {
	mu     sync.Mutex
	starts []executors.Request
	// do says what an attempt does; nil completes it with its stage's output.
	do func(executors.Request) turn
	// started, ended and cancelled are called at those points.
	started, ended, cancelled func(executors.Request)
	// tree is what every tree hashes to.
	tree      string
	hashed    int
	discarded []string
	// hashing runs while a tree is named, and hashErr is how that fails.
	hashing func(context.Context)
	hashErr error
	// patch is what Unfinished takes of a tree, taken and put count the calls of it and of PutBack, which
	// fail as unfinishedErr and putErr say; taking and putting run while they are at work.
	patch                 []byte
	taken, put            int
	unfinishedErr, putErr error
	taking, putting       func()
	// files are what every tree is listed to differ in from its base, listed counts the listings.
	files  map[string]string
	listed int
}

// TreeFiles lists the tree as TreeHash names it, under the same hooks.
func (a *agent) TreeFiles(ctx context.Context, _ executors.Request) (executors.Listing, error) {
	a.mu.Lock()
	a.listed++
	hashing := a.hashing
	a.mu.Unlock()
	if hashing != nil {
		hashing(ctx)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return executors.Listing{Tree: a.tree, Files: maps.Clone(a.files)}, errors.Join(ctx.Err(), a.hashErr)
}

func (a *agent) Capabilities(context.Context) (executors.Capabilities, error) {
	return executors.Capabilities{Usage: true, Cancel: true}, nil
}

func (a *agent) Validate(context.Context, executors.Request) error { return nil }

func (a *agent) Start(_ context.Context, req executors.Request) (executors.Execution, error) {
	a.mu.Lock()
	a.starts = append(a.starts, req)
	do, started, tree := a.do, a.started, a.tree
	a.mu.Unlock()
	var t turn
	if do != nil {
		t = do(req)
	}
	if t.startErr != nil {
		return nil, t.startErr
	}
	e := &execution{agent: a, req: req, turn: t, events: make(chan executors.Event, 2+len(t.says)), cancel: make(chan struct{})}
	e.events <- executors.Event{Type: "tree", Message: tree}
	e.events <- executors.Event{Type: "note", Message: req.Stage}
	for _, said := range t.says {
		e.events <- said
	}
	close(e.events)
	if started != nil {
		started(req)
	}
	return e, nil
}

func (a *agent) TreeHash(ctx context.Context, _ executors.Request) (string, error) {
	a.mu.Lock()
	a.hashed++
	hashing := a.hashing
	a.mu.Unlock()
	if hashing != nil {
		hashing(ctx)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tree, errors.Join(ctx.Err(), a.hashErr)
}

// Unfinished refuses what the runtime of Claude Code refuses of a patch.
func (a *agent) Unfinished(ctx context.Context, _ executors.Request) ([]byte, error) {
	a.mu.Lock()
	a.taken++
	taking := a.taking
	a.mu.Unlock()
	if taking != nil {
		taking()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if named := artifacts.NameSecrets(a.patch); named != "" {
		return nil, fmt.Errorf("the unfinished change %s: %s", artifacts.HoldsSecret, named)
	}
	return bytes.Clone(a.patch), errors.Join(ctx.Err(), a.unfinishedErr)
}

// PutBack writes nothing for a request that is over, and finishes what it began.
func (a *agent) PutBack(ctx context.Context, _ executors.Request, hash string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	a.put++
	putting := a.putting
	a.mu.Unlock()
	if putting != nil {
		putting()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if hash == "" {
		return errors.New("no tree to put back")
	}
	if a.putErr != nil {
		return a.putErr
	}
	a.tree = hash
	return nil
}

func (a *agent) Discard(_ context.Context, attempt string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.discarded = append(a.discarded, attempt)
	return nil
}

func (a *agent) requests() []executors.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.starts)
}

// stages are the names of the stages that were started, in order.
func (a *agent) stages() (out []string) {
	for _, r := range a.requests() {
		out = append(out, r.Stage)
	}
	return out
}

type execution struct {
	agent  *agent
	req    executors.Request
	turn   turn
	events chan executors.Event
	cancel chan struct{}
	once   sync.Once
}

func (e *execution) Observe() <-chan executors.Event { return e.events }

func (e *execution) Cancel(context.Context) error {
	if f := e.agent.cancelled; f != nil {
		f(e.req)
	}
	e.once.Do(func() { close(e.cancel) })
	return nil
}

func (e *execution) Result(ctx context.Context) (executors.Result, error) {
	var res executors.Result
	switch {
	case e.turn.deaf:
		<-ctx.Done()
		return res, ctx.Err()
	case e.turn.hold:
		select {
		case <-e.cancel:
			res = executors.Result{Status: executors.Stopped, Usage: usage}
		case <-ctx.Done():
			return res, ctx.Err()
		}
	case e.turn.result != nil:
		res = *e.turn.result
	default:
		res = executors.Result{Status: executors.Completed, Kind: e.req.Output, Artifact: content(e.req.Output), Usage: usage}
	}
	if f := e.agent.ended; f != nil {
		f(e.req)
	}
	return res, nil
}

// box is a sandbox of which only the check and the stop are asked.
type box struct {
	workspace.Sandbox
	mu          sync.Mutex
	check, stop error
	stopped     []string
	// alive are the attempts a process of which runs, aliveErr is how asking fails.
	alive    map[string]bool
	aliveErr error
	// stopping runs before a process is stopped.
	stopping func(attempt string)
	// checking runs while the sandbox proves itself.
	checking func(context.Context)
}

// set changes what the sandbox says while a daemon runs.
func (b *box) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
}

func (b *box) Alive(_ context.Context, attempt string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.alive[attempt], b.aliveErr
}

func (b *box) Check(ctx context.Context) error {
	if b.checking != nil {
		b.checking(ctx)
	}
	return cmp.Or(ctx.Err(), b.check)
}

func (b *box) Stop(_ context.Context, attempt string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped = append(b.stopped, attempt)
	if b.stopping != nil {
		b.stopping(attempt)
	}
	return b.stop
}

// trees are a main checkout with changes and the trees of autopilot runs.
type trees struct {
	mu               sync.Mutex
	main, restoreErr error
	changes          []string
	list             []workspace.Tree
	listErr          error
	restored, kept   []string
	removed          []string
	// created are the trees made for the queue, each from the commit in from; createErr makes one fail.
	created, from []string
	// repos are the repositories the trees were made from, one for each of created.
	repos     []string
	createErr error
	// listing runs before the trees are listed.
	listing func()
	// placed are the trees that were moved beside the project.
	placed []string
	// creating runs while a tree is made.
	creating func()
	// patches are what was put into trees, putErr what putting fails with, putting runs while it does.
	patches []string
	putErr  error
	putting func()
	// was is the commit the last patch was said to be made from.
	was string
	// carried are the paths each tree was asked to carry, carriedFrom the folder to take them from.
	carried     [][]string
	carriedFrom []string
	// filled is what each Fill was asked for, filledFrom the folder; left and fillErr are what it
	// answers, filling runs while it works.
	filled     []settings.Derived
	filledFrom []string
	left       []workspace.Left
	fillErr    error
	filling    func(context.Context)
}

func (t *trees) Create(_ context.Context, run, repo, project, commit string, carry []string) (workspace.Tree, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.carried = append(t.carried, carry)
	if t.createErr != nil {
		return workspace.Tree{}, t.createErr
	}
	if t.creating != nil {
		t.creating()
	}
	tree := workspace.Tree{Run: run, Path: "/work/trees/" + run}
	t.created, t.from, t.list = append(t.created, tree.Path), append(t.from, commit), append(t.list, tree)
	t.repos, t.carriedFrom = append(t.repos, repo), append(t.carriedFrom, project)
	return tree, nil
}

func (t *trees) Place(_ context.Context, tree workspace.Tree, beside string) (workspace.Tree, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if at := slices.Index(t.created, tree.Path); at >= 0 {
		tree.Path = beside + "/" + tree.Run + "/tree"
		t.created[at], t.list[len(t.list)-1].Path = tree.Path, tree.Path
		t.placed = append(t.placed, tree.Path)
		return tree, nil
	}
	return tree, errors.New("a fake tree that was not made is not placed")
}

func (t *trees) Fill(ctx context.Context, tree workspace.Tree, project string, d settings.Derived) ([]workspace.Left, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.filled, t.filledFrom = append(t.filled, d), append(t.filledFrom, project)
	if t.filling != nil {
		t.filling(ctx)
	}
	return t.left, errors.Join(ctx.Err(), t.fillErr)
}

func (t *trees) Put(_ context.Context, _ workspace.Tree, was string, patch []byte) (string, error) {
	if t.putting != nil {
		t.putting()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.patches, t.was = append(t.patches, string(patch)), was
	return strings.Repeat("3", 40), t.putErr
}

func (t *trees) made() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.created)
}

func (t *trees) Main(_ context.Context, run, repo, _ string) (workspace.Tree, error) {
	return workspace.Tree{Run: run, Path: repo}, t.main
}

func (t *trees) List(context.Context) ([]workspace.Tree, error) {
	if t.listing != nil {
		t.listing()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.list), t.listErr
}

func (t *trees) Restore(_ context.Context, _ string, patch []byte, keep []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.restoreErr == nil {
		t.restored, t.kept, t.changes = append(t.restored, string(patch)), keep, keep
	}
	return t.restoreErr
}

func (t *trees) Changes(context.Context, string) ([]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.changes), nil
}

func (t *trees) Remove(_ context.Context, tree workspace.Tree) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.removed = append(t.removed, tree.Path)
	t.list = slices.DeleteFunc(t.list, func(x workspace.Tree) bool { return x.Path == tree.Path })
	return nil
}

func (t *trees) gone() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.removed)
}

// outbox stands for the way out beside the ship stage: the checks before a start, the preview and
// the pull request on the forge.
type outbox struct {
	mu     sync.Mutex
	refuse error
	// refuseOf is what a start from the commit is refused with.
	refuseOf map[string]error
	asked    []string
	// levels are those Ready was asked for.
	levels []reach.Level
	// names are the checks seen on pull requests.
	names    []string
	namesErr error
	// required are the names a look at a pull request was last asked about.
	required []string
	// digest is what a preview is named by; noPreview makes one fail. previews are the requests.
	digest    string
	noPreview error
	previews  []executors.Request
	// state is how every pull request stands, after the errors of stateErrs, one for each look.
	state     forge.State
	stateErrs []error
	stateErr  error
	// mergeErrs are what the merges fail with, one each; merged are the commits asked for.
	mergeErrs []error
	merged    []string
	looks     int
	// sent is what is out there of any run, sentFor the commits it was asked about, looking runs
	// while it is asked.
	sent    forge.Sent
	sentFor []string
	looking func(context.Context)
	// endings is how often the forge was asked how a pull request ended. closed says it was closed,
	// mergedAt when it was merged, now when zero, and none that the forge gives no time. commits are
	// those a merged one holds, nil for the branch's head and what updates joined to it.
	endings  int
	closed   bool
	mergedAt time.Time
	timeless bool
	commits  []string
	under    map[string][]string
	endErr   error
	// ending runs while the forge is asked how one ended, without the fake's lock.
	ending func(context.Context)
	// reads is how often the reviews were asked for, reviews what they are beside the end of the pull
	// request, readErr what such a look fails with. reading runs meanwhile, without the fake's lock.
	reads   int
	reviews forge.Reviews
	readErr error
	reading func(context.Context)
	// words are the forge's, GitHub's when empty.
	words forge.Words
	// base is the default branch the forge names, "main" when empty.
	base    string
	baseErr error
	// checksRun is what a look for CI finds, after ciHangs has let it go; ciLooks counts them.
	checksRun forge.ChecksRun
	ciErr     error
	ciHangs   bool
	ciLooks   int
	basesFor  int
	// states are what the next looks find, one each, before state holds again.
	states []forge.State
	// flips makes every second look find a rule of the branch in the way.
	flips bool
	// merging runs as a merge takes effect.
	merging func()
	// updates are the updates asked for, as "<commit of the pull request> <recorded base>". tip is
	// the default branch's commit, identity what else goes into a new commit's hash.
	updates       []string
	tip, identity string
	conflict      bool
	raises        bool
	// collected is how often a conflict was read, and collectErr how reading it fails.
	collected  int
	collectErr error
	// based are the bases each commit of an update holds.
	based map[string][]string
	// updateErr is how every update fails.
	updateErr error
	// lose is how many pushes of an update are lost after they were recorded.
	lose int
	// beforeRecord runs before an update is recorded.
	beforeRecord func()
}

// joined is the commit that joins a commit with a base, the same for the same two.
func joined(commit, base, identity string) string {
	sum := sha256.Sum256([]byte(commit + base + identity))
	return hex.EncodeToString(sum[:])[:40]
}

// Update refuses what the adapter of git refuses: another head, a conflict, and what the record
// refuses. The new commit has no check yet.
func (o *outbox) Update(_ context.Context, _, _ string, pull artifacts.PullRequestContent, into, base string,
	record func(commit, base string, held bool) error) error {
	o.mu.Lock()
	o.updates = append(o.updates, pull.Commit+" "+base)
	if base == "" {
		base = cmp.Or(o.tip, strings.Repeat("7", 40))
	}
	commit := joined(pull.Commit, base, o.identity)
	held, conflict, raises, before, fails := o.state.Head, o.conflict, o.raises, o.beforeRecord, o.updateErr
	bases := o.based[pull.Commit]
	o.mu.Unlock()
	switch {
	case fails != nil:
		return fails
	case into != "main":
		return fmt.Errorf("%w: it no longer goes into the default branch", forge.ErrRefused)
	case slices.Contains(bases, base):
		// The adapter joins no base twice: the forge has not caught up, and nothing is recorded.
		return fault{executors.Network}
	case conflict:
		return forge.ErrConflict
	case held != pull.Commit && held != commit:
		return fmt.Errorf("%w: the branch holds another commit", forge.ErrRefused)
	}
	if before != nil {
		before()
	}
	if err := record(commit, base, raises); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.lose > 0 {
		o.lose--
		return fault{executors.Network}
	}
	if o.based == nil {
		o.based = map[string][]string{}
	}
	o.based[commit] = append(slices.Clone(bases), base)
	if o.under == nil {
		o.under = map[string][]string{}
	}
	o.under[commit] = append(slices.Clone(o.under[pull.Commit]), pull.Commit)
	if o.state.Head != commit {
		o.state.Head, o.state.Behind, o.state.Passed, o.state.Pending, o.state.Failed = commit, false, 0, 0, 0
	}
	return nil
}

// Conflict refuses what the adapter of git refuses: another head, another base, and a branch that
// merges clean by now.
func (o *outbox) Conflict(_ context.Context, _, _ string, pull artifacts.PullRequestContent, into string) (artifacts.Joined, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.collected++
	var none artifacts.Joined
	switch {
	case o.collectErr != nil:
		return none, o.collectErr
	case into != "main":
		return none, fmt.Errorf("%w: it no longer goes into the default branch", forge.ErrRefused)
	case o.state.Head != pull.Commit:
		return none, fmt.Errorf("%w: the branch holds another commit, %s", forge.ErrRefused, o.state.Head)
	case !o.conflict:
		return none, fault{executors.Network}
	}
	return artifacts.Joined{Patch: "patch of the merge", Conflict: artifacts.ConflictContent{
		Branch: pull.Branch, Into: into, Commit: pull.Commit, Main: cmp.Or(o.tip, strings.Repeat("7", 40)),
		Parted: strings.Repeat("5", 40), Number: pull.Number, URL: pull.URL,
		Files: []artifacts.ConflictFile{{Path: "code.go", Kind: "contents"}},
		// Edits that hold no word: whether one is lost is no matter of these tests.
		Both: []artifacts.BothChanged{{Path: "code.go", Task: signs("(("), Main: signs("()")}},
	}}, nil
}

func (o *outbox) Words(context.Context, string) forge.Words {
	o.mu.Lock()
	defer o.mu.Unlock()
	return cmp.Or(o.words, forge.Words{Service: "GitHub", Request: "pull request", SignIn: "gh auth login"})
}

func (o *outbox) DefaultBranch(context.Context, string, string) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.basesFor++
	return cmp.Or(o.base, "main"), o.baseErr
}

func (o *outbox) ChecksRun(ctx context.Context, _, _ string) (forge.ChecksRun, error) {
	o.mu.Lock()
	o.ciLooks++
	found, err, hangs := o.checksRun, o.ciErr, o.ciHangs
	o.mu.Unlock()
	if hangs {
		<-ctx.Done()
		return forge.ChecksRun{}, ctx.Err()
	}
	return found, err
}

func (o *outbox) Ready(_ context.Context, root, account, commit string, to reach.Level) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked, o.levels = append(o.asked, root+" "+account+" "+commit), append(o.levels, to)
	return cmp.Or(o.refuseOf[commit], o.refuse)
}

func (o *outbox) Preview(_ context.Context, req executors.Request) (forge.Preview, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.previews = append(o.previews, req)
	return forge.Preview{Branch: "b", Commit: strings.Repeat("0", 40), Digest: o.digest}, o.noPreview
}

func (o *outbox) Sent(ctx context.Context, _ executors.Request, commit string) forge.Sent {
	o.mu.Lock()
	o.sentFor = append(o.sentFor, commit)
	looking, sent := o.looking, o.sent
	o.mu.Unlock()
	if looking != nil {
		looking(ctx)
	}
	return sent
}

func (o *outbox) CheckNames(context.Context, string, string) ([]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.names, o.namesErr
}

func (o *outbox) State(ctx context.Context, _, _ string, _ artifacts.PullRequestContent, required []string) (forge.State, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(required) > 0 {
		o.required = required
	}
	o.looks++
	if len(o.stateErrs) > 0 {
		err := o.stateErrs[0]
		o.stateErrs = o.stateErrs[1:]
		return forge.State{}, err
	}
	if o.stateErr != nil {
		return forge.State{}, o.stateErr
	}
	state := o.state
	if len(o.states) > 0 {
		state, o.states = o.states[0], o.states[1:]
	}
	state.Blocked = state.Blocked || o.flips && o.looks%2 == 1
	state.Base = cmp.Or(state.Base, "main")
	return state, ctx.Err()
}

// Ending fails as State does, and holds a commit only when the merged branch has it.
func (o *outbox) Ending(ctx context.Context, _, _ string, pull artifacts.PullRequestContent) (forge.Ending, error) {
	o.mu.Lock()
	o.endings++
	hook := o.ending
	o.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := cmp.Or(o.endErr, o.stateErr); err != nil {
		return forge.Ending{}, err
	}
	switch {
	case o.state.Merged:
	case o.closed || o.state.Closed:
		return forge.Ending{}, ctx.Err()
	default:
		return forge.Ending{Open: true}, ctx.Err()
	}
	head := o.state.Head
	held := o.commits
	if held == nil {
		held = append(slices.Clone(o.under[head]), head)
	}
	base := cmp.Or(o.state.Base, "main")
	out := forge.Ending{Merged: true, Base: base, At: o.mergedAt,
		Holds: slices.Contains(held, pull.Commit) && base == cmp.Or(o.base, "main")}
	if out.At.IsZero() && !o.timeless {
		out.At = time.Now()
	}
	return out, ctx.Err()
}

// Reviews fails as State does, and says that the pull request ended when Ending would.
func (o *outbox) Reviews(ctx context.Context, _, _ string, pull artifacts.PullRequestContent) (forge.Reviews, error) {
	o.mu.Lock()
	o.reads++
	hook := o.reading
	o.mu.Unlock()
	if hook != nil {
		hook(ctx)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := cmp.Or(o.readErr, o.stateErr, ctx.Err()); err != nil {
		return forge.Reviews{}, err
	}
	if pull.Number < 1 {
		return forge.Reviews{}, fault{executors.Configuration}
	}
	out := o.reviews
	out.Author = "author"
	if o.state.Merged || o.state.Closed || o.closed {
		out.Ended = time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)
	}
	return out, nil
}

// Asked is nobody.
func (o *outbox) Asked(_ context.Context, _, account string, _ []string) (forge.Found, error) {
	return forge.Found{Repository: forge.Repository{Host: "example.invalid", Owner: "owner", Name: "name"}, Account: account}, nil
}

func (o *outbox) Merge(_ context.Context, _, _ string, pull artifacts.PullRequestContent, required []string) error {
	o.mu.Lock()
	missing := o.state.Missing
	o.mu.Unlock()
	if len(required) > 0 && len(missing) > 0 {
		return fmt.Errorf("%w: the check did not pass", forge.ErrRefused)
	}
	return o.merge(pull, false)
}

// merge refuses by the checks as the adapter of GitHub does.
func (o *outbox) merge(pull artifacts.PullRequestContent, unchecked bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.merged = append(o.merged, pull.Commit)
	if len(o.mergeErrs) > 0 {
		err := o.mergeErrs[0]
		o.mergeErrs = o.mergeErrs[1:]
		if err != nil {
			return err
		}
	}
	switch {
	case o.state.Head != "" && pull.Commit != o.state.Head:
		return fmt.Errorf("%w: the branch holds another commit", forge.ErrRefused)
	case o.state.Behind:
		return fault{executors.Network}
	case o.state.Failed > 0:
		return fmt.Errorf("%w: a check failed", forge.ErrRefused)
	case o.state.Pending > 0:
		return fault{executors.Network}
	case o.state.Passed == 0 && !unchecked:
		return fmt.Errorf("%w: no check ran", forge.ErrRefused)
	}
	o.state.Merged = true
	if o.merging != nil {
		o.merging()
	}
	return nil
}

func (o *outbox) set(change func(*outbox)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	change(o)
}

// contents can be made to fail, as a full disk or a damaged file would.
type contents struct {
	nodestest.Contents
	mu           sync.Mutex
	noPut, noGet func([]byte) bool
}

func (c *contents) Put(ctx context.Context, b []byte) (string, error) {
	c.mu.Lock()
	fail := c.noPut
	c.mu.Unlock()
	if fail != nil && fail(b) {
		return "", errors.New("the disk is full")
	}
	return c.Contents.Put(ctx, b)
}

func (c *contents) Get(ctx context.Context, d string) ([]byte, error) {
	b, err := c.Contents.Get(ctx, d)
	c.mu.Lock()
	fail := c.noGet
	c.mu.Unlock()
	if err == nil && fail != nil && fail(b) {
		return nil, errors.New("the content is damaged")
	}
	return b, err
}

// world is one machine: what survives a daemon, and what stands for the outside.
type world struct {
	// logged is what the daemons wrote to their log, to be read once they stopped.
	logged  bytes.Buffer
	t       *testing.T
	ctx     context.Context
	store   *nodestest.Memory
	content *contents
	tasks   *nodestest.Tasks
	source  *processtest.Source
	agent   *agent
	box     *box
	trees   *trees
	outbox  *outbox
	project string
	// containers finds the container the project lives in, nil for none.
	containers workspace.Containers
	// programs is what the sandbox finds of the programs of the Mac, nil for none asked.
	programs workspace.Programs
	// parted is how the base of a run and the commit to continue on have parted, partErr how asking fails.
	parted  forge.Apart
	partErr error
	// checkedOut is the commit of the checkout, head unless a test says otherwise.
	checkedOut string
	// closed is a leader of the line that stands beside the one that carries the work.
	closed bool
}

// newWorld has a project whose route of T1 ends in ship.
func newWorld(t *testing.T) *world {
	source := processtest.New()
	source.Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	// A project with checks that Reel runs: what Reel did not check itself is not merged unasked.
	source.Settings = settings.Team{Profiles: []string{"generic", "go"}}
	for i, stage := range source.Proc.Routes[process.T1].Stages {
		source.Proc.Routes[process.T1].Stages[i].Checks = stage.Output == artifacts.Verification
	}
	w := &world{
		t: t, ctx: context.Background(), store: &nodestest.Memory{}, content: &contents{}, tasks: &nodestest.Tasks{},
		source: source, agent: &agent{tree: "as-it-was"}, box: &box{}, trees: &trees{}, parted: forge.Apart{New: 1},
		outbox: &outbox{digest: strings.Repeat("a", 64), state: forge.State{Head: strings.Repeat("0", 40)}},
	}
	p, err := w.engine(w.store).AddProject(w.ctx, root)
	w.must(err)
	w.project = p.ID
	w.must(w.engine(w.store).SetTrust(w.ctx, p.ID, "", true))
	w.must(w.engine(w.store).SetAccount(w.ctx, p.ID, "octocat"))
	return w
}

// unmarked gives the world a route from before Reel ran the checks of a project.
func (w *world) unmarked() {
	for i := range w.source.Proc.Routes[process.T1].Stages {
		w.source.Proc.Routes[process.T1].Stages[i].Checks = false
	}
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) engine(store nodes.Store) *nodes.Engine {
	return &nodes.Engine{Version: "reel-test", Store: store, Content: w.content, Tasks: w.tasks, Source: w.source, Now: time.Now}
}

func (w *world) leader(store nodes.Store) *lead.Leader {
	return &lead.Leader{
		Engine:   w.engine(store),
		Runtimes: map[string]executors.Runtime{"claude-code": w.agent, executors.Reel: w.agent},
		Sandbox:  w.box, Trees: w.trees, Parting: w, Outbox: w.outbox, Containers: w.containers, Programs: w.programs, ChecksClosed: w.closed,
		Head: func(context.Context, string) (string, error) { return cmp.Or(w.checkedOut, head), nil },
		Base: func(context.Context, string) (string, error) { return base, nil },
		Log:  slog.New(slog.NewTextHandler(io.MultiWriter(w.t.Output(), &w.logged), nil)),
	}
}

func (w *world) Apart(context.Context, string, string, string) (forge.Apart, error) {
	return w.parted, w.partErr
}

// daemon runs a leader over the store until the returned function stops it.
func (w *world) daemon(store nodes.Store) (stop func()) { return run(w, w.leader(store)) }

// settle lets the daemon do all it can: the clock of the bubble is fake, so this takes no time.
func settle() {
	time.Sleep(10 * time.Minute)
	synctest.Wait()
}

func (w *world) task(id string) {
	w.t.Helper()
	w.must(w.engine(w.store).CreateTask(w.ctx, w.project, nodes.NewTask{ID: id, Title: id, Class: process.T1}))
}

func (w *world) manual(id string) nodes.Run {
	w.t.Helper()
	w.task(id)
	r, err := w.engine(w.store).StartManual(w.ctx, w.project, id, head)
	w.must(err)
	return r
}

func (w *world) auto(id string, mode nodes.Switch) nodes.Run {
	w.t.Helper()
	w.task(id)
	w.must(w.engine(w.store).SetAutopilot(w.ctx, w.project, mode))
	w.trees.mu.Lock()
	w.trees.list = append(w.trees.list, workspace.Tree{Run: "tree-" + id, Path: "/work/trees/" + id})
	w.trees.mu.Unlock()
	r, err := w.engine(w.store).StartAutopilot(w.ctx, w.project, id, head, "/work/trees/"+id)
	w.must(err)
	return r
}

func (w *world) read(fn func(nodes.Tx) error) {
	w.t.Helper()
	w.must(w.store.Read(w.ctx, fn))
}

func (w *world) run(id string) (r nodes.Run) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { r, err = tx.Run(id); return err })
	return r
}

func (w *world) nodesOf(run string) (list []nodes.Node) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { list, err = tx.Nodes(run); return err })
	return list
}

func (w *world) attempts(run string) (all []nodes.Attempt) {
	w.t.Helper()
	for _, n := range w.nodesOf(run) {
		w.read(func(tx nodes.Tx) error {
			list, err := tx.Attempts(n.ID)
			all = append(all, list...)
			return err
		})
	}
	return all
}

// statuses are those of the attempts of a run, in order.
func (w *world) statuses(run string) (out []nodes.AttemptStatus) {
	w.t.Helper()
	for _, a := range w.attempts(run) {
		out = append(out, a.Status)
	}
	return out
}

// events are those of a run of a type, or with a type that ends in "." of all that begin with it; of the
// "pull." ones not that ship opened it, which every run that sends has, and not the record of its checks.
func (w *world) events(run, kind string) (out []journal.Event) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) {
		out, err = tx.RunEvents(nodes.EventFilter{Run: run, Types: []string{kind}})
		if kind == "pull." {
			out = slices.DeleteFunc(out, func(e journal.Event) bool {
				return e.Type == nodes.PullOpened || e.Type == nodes.PullChecks || strings.HasPrefix(e.Type, nodes.PullReviews)
			})
		}
		return err
	})
	return out
}

// lost leaves an attempt as a daemon that died in it would: claimed, started, with the tree it saw.
func (w *world) lost(run, tree string) nodes.Attempt {
	w.t.Helper()
	e := w.engine(w.store)
	list := w.nodesOf(run)
	a, err := e.Claim(w.ctx, list[len(list)-1].ID)
	w.must(err)
	w.must(e.Started(w.ctx, a.ID))
	if tree != "" {
		w.must(e.Record(w.ctx, a.ID, executors.Event{Type: "tree", Message: tree}))
	}
	return a
}

// state is where a run stands, for a message of a test.
func (w *world) state(run string) string {
	r := w.run(run)
	return fmt.Sprintf("%s %s %q, attempts %v, started %v", r.Status, r.Need, r.Reason, w.statuses(run), w.agent.stages())
}

// fault is a refusal to start that knows why.
type fault struct{ kind executors.ErrorKind }

func (f fault) Error() string            { return string(f.kind) }
func (f fault) Fault() executors.Failure { return executors.Failure{Kind: f.kind, Message: f.Error()} }

// full is a store that stops taking writes, or fails the read or write that comes as the given one.
type full struct {
	nodes.Store
	full          atomic.Bool
	reads, writes atomic.Int32
}

func (f *full) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	if f.reads.Load() > 0 && f.reads.Add(-1) == 0 {
		return errors.New("the database is locked")
	}
	return f.Store.Read(ctx, fn)
}

func (f *full) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	// Like the real one, and unlike the memory, it writes nothing for a request that is over.
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.full.Load() {
		return errors.New("the database is full")
	}
	if f.writes.Load() > 0 && f.writes.Add(-1) == 0 {
		return errors.New("the database is locked")
	}
	return f.Store.Write(ctx, fn)
}

// run is daemon for a leader that a test has changed.
func run(w *world, l *lead.Leader) (stop func()) {
	ctx, cancel := context.WithCancel(w.ctx)
	ended := make(chan error, 1)
	go func() { ended <- l.Run(ctx) }()
	return func() {
		cancel()
		// One that died in its recovery says so, as it would.
		if err := <-ended; err != nil && !errors.Is(err, dead) {
			w.t.Error(err)
		}
	}
}

// looked is how often the forge was asked how a pull request stands.
func (o *outbox) looked() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.looks
}

func signs(to string) string {
	return "diff --git a/code.go b/code.go\n--- a/code.go\n+++ b/code.go\n@@ -1 +1 @@\n-(\n+" + to + "\n"
}
