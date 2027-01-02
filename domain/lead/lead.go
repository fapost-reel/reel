// Package lead carries the runs of the daemon forward: it claims the node a running run is at,
// starts its executor, keeps what the executor says and returns, and takes the next node, until
// the run waits for a person or ends.
//
// It reads what to do from the store and is not called to do it, so a button of the page, a
// restart and anything that comes later work alike and no signal can be missed.
package lead

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// Outbox is the way out of this machine beside the ship stage itself.
type Outbox interface {
	// Ready fails, saying what to do, when the work of the checkout at root, started from the commit,
	// could not be taken as far as to as the account. Nothing of the forge is asked for reach.Commit. A
	// commit that is not in the default branch is forge.ErrUnpushed.
	Ready(ctx context.Context, root, account, commit string, to reach.Level) error
	// Preview is what the ship stage would send for the request. It changes nothing.
	Preview(ctx context.Context, req executors.Request) (forge.Preview, error)
	// Sent is what is out there of the run of the request, which made commit, "" where nobody can
	// tell. It changes nothing, and what it could not learn is unknown and never none.
	Sent(ctx context.Context, req executors.Request, commit string) forge.Sent
	// State is how the pull request of a run stands now. It fails when the checkout's origin is no
	// longer the repository the pull request is in, and Merge does too.
	// State names which of the required checks did not pass, and Merge refuses without them.
	State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error)
	Merge(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) error
	// Ending is how the pull request of a run ended, of the commit pull names: Holds says that this
	// commit is in what was merged into the default branch. It fails as State does.
	Ending(ctx context.Context, root, account string, pull artifacts.PullRequestContent) (forge.Ending, error)
	// Reviews is what the forge holds of the review of that pull request. It fails as State does, and with
	// forge.ErrNoReviews where Reel does not read reviews.
	Reviews(ctx context.Context, root, account string, pull artifacts.PullRequestContent) (forge.Reviews, error)
	// Asked are the pull requests that the account may have to review in the repository of the checkout's origin, or the
	// only account known when it is "", and those that the addresses lead to. It fails as Reviews does.
	Asked(ctx context.Context, root, account string, addresses []string) (forge.Found, error)
	// Update brings the branch of a pull request, which holds pull.Commit, up to date with into, the
	// branch it goes into, and pushes without force. base is "" for a new update; with the recorded base
	// of one that was cut short it makes the same commit. record is asked right before the push with
	// the new commit and whether it raises the version or may, and its refusal sends nothing. A conflict
	// is forge.ErrConflict; what no repeat changes is forge.ErrRefused or a failure of the kind validation
	// or configuration.
	Update(ctx context.Context, root, account string, pull artifacts.PullRequestContent, into, base string,
		record func(commit, base string, held bool) error) error
	// Conflict joins what the branch of a pull request holds with into and says where the two could not
	// be settled. It changes nothing. What a person has to see is forge.ErrRefused, and a branch that
	// merges clean by now is a failure of the kind network.
	Conflict(ctx context.Context, root, account string, pull artifacts.PullRequestContent, into string) (artifacts.Joined, error)
	// DefaultBranch is the branch the forge names as the default of the checkout's repository, the
	// one a pull request goes into.
	DefaultBranch(ctx context.Context, root, account string) (string, error)
	// ChecksRun looks whether checks run on the pull requests into that branch.
	ChecksRun(ctx context.Context, root, account string) (forge.ChecksRun, error)
	// CheckNames are the names of the checks seen on the pull requests into that branch.
	CheckNames(ctx context.Context, root, account string) ([]string, error)
	// Words are those of the forge of the checkout's origin, for a sentence a person reads. It may
	// run programs, so it is asked only where a sentence is made.
	Words(ctx context.Context, root string) forge.Words
}

// Bases gives the autopilot's runs their base commit from Reel's own copy of a project's default
// branch, so that the person's repository is not written.
type Bases interface {
	// Fresh returns the commit the forge gave as the default branch of the checkout at root in this
	// very call, or an error; never an older one.
	Fresh(ctx context.Context, root, account string) (string, error)
	// Fetched is the commit of that branch as the copy has it from its last Fresh, "" where there is no copy of the
	// repository the checkout is of now. Nothing is fetched and no forge is asked.
	Fetched(ctx context.Context, root string) (string, error)
	// Holding is the repository that has the commit: the checkout itself or Reel's copy.
	Holding(ctx context.Context, root, commit string) (string, error)
	// Mend is asked when the copy did not give what stands on the commit. A copy that cannot give it
	// whole is given up, so that the next Fresh makes it anew, and mended says so.
	Mend(ctx context.Context, root, commit string) (mended bool, err error)
	// Titles are those of what was merged last into the branch up to the commit, newest first, read
	// from the checkout and the copy as they are.
	Titles(ctx context.Context, root, commit string) ([]string, error)
	// Since compares a commit of the checkout with the copy as it is: nothing is fetched. documents
	// are the hashes, by path, of those to look up on the default branch.
	Since(ctx context.Context, root, commit string, documents map[string]string) (forge.Since, error)
}

// namesWithin is how long an attempt waits for the forge's word on the names of its checks.
const namesWithin = 30 * time.Second

// waitLook is how long a run that waits for the provider, or for a switch of builds, goes without
// being looked at.
const waitLook = 10 * time.Second

// Leader leads every running run. One leads a machine's database. Its fields are set before Run,
// and all of them are required but the logger and the durations.
type Leader struct {
	Engine *nodes.Engine
	// Runtimes are those an executor may name, by name; Reel's own stage is one.
	Runtimes map[string]executors.Runtime
	Sandbox  workspace.Sandbox
	Trees    workspace.Trees
	// Parting compares the base of a run with the commit it would continue on.
	Parting Parting
	// Containers finds the container a project lives in, nil where no check runs in one.
	Containers workspace.Containers
	// Programs finds the versions of programs a stage would find, nil where none is asked for.
	Programs workspace.Programs
	// HomeTools finds the tools of the person's home folder, nil where no run is given any.
	HomeTools workspace.HomeShelf
	Outbox    Outbox
	// Head is the full hash of the commit the main checkout at root stands on.
	Head func(ctx context.Context, root string) (string, error)
	// Branch is the branch checked out in a repository, "" for none. A conversation shows it to the
	// person; nil shows none.
	Branch func(ctx context.Context, root string) (string, error)
	// Base is the full hash of the commit a run the autopilot takes by itself starts from, when
	// nothing is fetched for it: at the level commit, and with no Bases.
	Base func(ctx context.Context, root string) (string, error)
	// Bases may be nil.
	Bases Bases
	// Publisher takes changes of the team's file and decisions on knowledge out; with nil none is made.
	Publisher Publisher
	// Folder reads how far the connection of a folder is, Connector sends its branch; with either
	// missing none is sent.
	Folder    attach.Folder
	Connector Connector
	// Releases reads what a project's next release holds; the page of releases asks it.
	Releases Releases
	// planning holds one change of a release's plan at a time.
	planning sync.Mutex
	// Scripts runs the scripts a project has for a merge or an opened pull request, HookFiles reads them. With one of them or
	// Bases nil, none runs. No runtime is given Scripts.
	Scripts   workspace.Scripts
	HookFiles ScriptFiles
	// Board opens a team's board through a server of the project, Tracker one that has an address, with the token Keys
	// holds for it; BoardSource reads what a project says of its board. A board whose port is nil is left alone, and
	// without BoardSource or Bases no card is read or moved.
	Board       external.Board
	Tracker     external.Tracker
	BoardSource BoardSource
	// BoardSetup helps a person describe a board on the page, one for each kind of tracker in the order they are offered
	// in; with none nothing is set up.
	BoardSetup []external.Connector
	// Channel speaks to the channel of a team with a token Keys holds, and ChannelSource reads what a project says of
	// it. With one of them or Bases nil, nobody is asked about a message to a team.
	Channel       external.Channel
	ChannelSource ChannelSource
	// Telegram and Desktop carry the messages to the person; with neither, none is made. Keys holds
	// the bot's token, which Keeper writes, and Page is the address the daemon's page is served at.
	Telegram notices.Telegram
	Desktop  notices.Desktop
	Keys     secrets.Store
	Keeper   secrets.Keeper
	// ChecksClosed keeps the checks of every project from this machine's ports, whatever the project
	// says, and out of every container: in a Reel that stands beside the one that carries the work.
	ChecksClosed bool
	Page         string
	Log          *slog.Logger
	// Data is Reel's data directory, where what was said in a conversation is kept; "" keeps none.
	Data string
	// Sockets give a conversation about a project Reel's tools, and Program is the file of this Reel
	// that serves them to the agent; with either missing none is held.
	Sockets ToolSockets
	Program string

	// Poll is how often the store is looked at, 250 ms when zero; Pause comes before the next
	// attempt after a failure of the network or a provider's limit, 30 s when zero.
	Poll, Pause time.Duration
	// Grace and OutsideGrace are how long a stopping daemon waits for an agent, 15 s when zero,
	// and for a stage that acts outside, 30 s when zero.
	Grace, OutsideGrace time.Duration
	// MergePoll is how often a pull request that is to be merged is looked at, 30 s when zero;
	// MergeWithin, for tests, how long after ship it may be, the project's wait for checks when
	// zero; MergeNoChecks how long no check
	// at all may be there before it is taken that none runs, 2 min when zero.
	MergePoll, MergeWithin, MergeNoChecks time.Duration
	// WatchPoll is how often one pull request that Reel does not merge is looked at, how often the
	// reviews of one are read, and how often it is asked whether a card is to be read or a team to be told
	// something, 30 s when zero.
	WatchPoll time.Duration
	// QueuePoll is how often the queue is looked at, 5 s when zero; Aside is how long a task whose
	// start was refused is left alone, 10 min when zero.
	QueuePoll, Aside time.Duration

	// newToken says that a token of Slack was saved since the loop last looked.
	newToken atomic.Bool
	// newTracker says the same of the token of a tracker, and trackerTokens holds one change of such tokens at a time.
	newTracker    atomic.Bool
	trackerTokens sync.Mutex
	// places holds the others back while a place of a tracker is made or looked for.
	places sync.Mutex

	mu sync.Mutex
	// led are the runs a goroutine leads now, each with what stops its execution.
	led map[string]context.CancelFunc
	// roadmapping holds, by project, one sending of roadmap edits at a time.
	roadmapping map[string]*sync.Mutex
	seenMerged  map[string]bool // spec/<id> tips known to be merged
	// stops are the attempts at work, each with what stops it alone.
	stops map[string]context.CancelFunc
	// broken are runs where not even a failure could be written. This process leaves them alone.
	broken map[string]bool
	// again asks for a look although nothing new may be seen: a run was let go after events that
	// may have been for it.
	again bool
	// later says that such a look is already asked for after a pause.
	later bool
	// looks are those under way into the trees of waiting runs, by tree; looksClosed lets no new one
	// begin.
	looks       map[string]*treeLook
	looksClosed bool
	// noting are the runs whose pause is being taken down, with the stop of each; followed is the last
	// event whose pauses the loop has seen to. fetches are those of the default branch a look asked
	// for, by project, and life is what they end with.
	noting   map[string]int64
	followed atomic.Int64
	fetches  map[string]*fetching
	life     context.Context
	// alone are the ready runs a hotfix holds, as the log was told; only the look touches it.
	alone map[string]bool
	wg    sync.WaitGroup
	// tidying keeps one hand at a time on the checkouts and trees.
	tidying sync.Mutex
	// swept says that what an earlier daemon left is dealt with, so that a dialog may start.
	swept atomic.Bool

	// talkMu guards the conversations about steps. It is never held over a call of the engine, which
	// asks Talking inside its transactions.
	talkMu sync.Mutex
	// talks are the conversations about steps under way, by run; notes what the person is to be told
	// about the last one of a run.
	talks map[string]*liveTalk
	notes map[string]string
	// conversations are those about a project that this process holds, by name; talkMu guards them.
	conversations map[string]bool
	// continued are the conversations gone on from, by project and name; talkMu guards them.
	continued map[string]bool
	// folders are the places of folders being connected, true where an agent reads one; talkMu too.
	folders map[string]bool
	// releases are the runs whose merge a conversation held and lets go of.
	releases map[string]bool
	// letting is held while a merge is let go of and while a conversation begins, before talkMu.
	letting sync.Mutex
	// keeping keeps one hand at a time on the memories of conversations; adopted are the dialogs a
	// created task has taken over.
	keeping sync.Mutex
	adopted map[string]string
	// unkept is why nothing was kept of a dialog, by the memory it would have been, until the first
	// conversation about its task says so.
	unkept map[string]string
}

func (l *Leader) log() *slog.Logger {
	if l.Log != nil {
		return l.Log
	}
	return slog.Default()
}

func orElse(d, fallback time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return fallback
}

// Run first deals with what an earlier daemon left, then leads until ctx ends, and then stops
// what it runs and keeps the results.
func (l *Leader) Run(ctx context.Context) error {
	l.led, l.broken = map[string]context.CancelFunc{}, map[string]bool{}
	l.stops = map[string]context.CancelFunc{}
	l.mu.Lock()
	l.looks, l.looksClosed = map[string]*treeLook{}, false
	l.noting, l.fetches, l.life = map[string]int64{}, map[string]*fetching{}, ctx
	l.mu.Unlock()
	cursor, err := l.lastEvent(ctx)
	if err == nil {
		err = l.recover(ctx)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("lead: what an earlier daemon left cannot be dealt with: %w", err)
	}
	// A pause from before this daemon is not taken down late: what changed since it began would pass
	// for what it found.
	l.followed.Store(cursor)
	// Not before: the sweep would take a new dialog for one that was left.
	l.swept.Store(true)
	// Their own goroutines: the forge takes its time, a tree is slow to make, and no run waits for
	// either. The queue comes after recover, whose sweep removes a tree that has no run.
	l.wg.Go(func() { l.merging(ctx) })
	l.wg.Go(func() { l.watching(ctx) })
	l.wg.Go(func() { l.readingReviews(ctx) })
	l.wg.Go(func() { l.lookingForRequests(ctx) })
	l.wg.Go(func() { l.taking(ctx) })
	if l.Publisher != nil {
		l.wg.Go(func() { l.publishing(ctx) })
	}
	if l.runsAfter() {
		l.wg.Go(func() { l.afterMerges(ctx) })
	}
	if (l.Board != nil || l.Tracker != nil) && l.BoardSource != nil && l.Bases != nil {
		l.wg.Go(func() { l.movingCards(ctx) })
	}
	if l.speaks() && l.ChannelSource != nil && l.Bases != nil {
		l.wg.Go(func() { l.tellingTheTeam(ctx) })
	}
	if l.tells() {
		l.wg.Go(func() { l.noticing(ctx) })
	}
	ticker := time.NewTicker(orElse(l.Poll, 250*time.Millisecond))
	defer ticker.Stop()
	for first := true; ; first = false {
		l.look(ctx, &cursor, first)
		select {
		case <-ctx.Done():
			l.closeLooks()
			l.wg.Wait()
			return nil
		case <-ticker.C:
		}
	}
}

// lookAgain has the next look happen without anything new to see: what the store asked for was not
// done, or could not be read.
func (l *Leader) lookAgain() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.again = true
}

// look does what the store asks for, when something happened since the last look.
func (l *Leader) look(ctx context.Context, cursor *int64, first bool) {
	if ctx.Err() != nil {
		return
	}
	l.mu.Lock()
	again := l.again
	l.again = false
	l.mu.Unlock()
	var events []journal.Event
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		events, err = tx.Events(*cursor, 0)
		return err
	})
	if err != nil {
		l.log().Error("the journal cannot be read", "error", err)
		l.lookAgain()
		return
	}
	if len(events) == 0 && !first && !again {
		return
	}
	if len(events) > 0 {
		*cursor = events[len(events)-1].Seq
	}
	l.stopCancelled(ctx)
	l.stopAsked(ctx)
	for _, e := range events {
		switch e.Type {
		case "run." + string(nodes.RunWaiting):
			l.note(ctx, e.Run, e.Seq)
		// What was said is kept as long as its task goes on, and as the setting says.
		case "project.conversations", nodes.PullMerged, nodes.PullLeft:
			l.wg.Go(func() { l.forget(context.WithoutCancel(ctx)) })
		case "run." + string(nodes.RunCompleted), "run." + string(nodes.RunFailed), "run." + string(nodes.RunCancelled):
			l.wg.Go(func() {
				l.endLooks(context.WithoutCancel(ctx), e.Run)
				// A closed run is tried once more; the next attempt in its tree asks again.
				if e.Type == "run."+string(nodes.RunCancelled) {
					if gone, err := l.stopLost(ctx, e.Run); !gone || err != nil {
						l.log().Warn("a lost process of a closed run may still run", "run", e.Run, "error", err)
					}
				}
				l.tidy(ctx, e.Run)
				l.forget(context.WithoutCancel(ctx))
			})
		}
	}
	l.followed.Store(*cursor)
	l.activate(ctx)
	var running []nodes.Run
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		running, err = tx.Runs(nodes.RunFilter{Status: nodes.RunRunning})
		return err
	})
	if err != nil {
		l.log().Error("the runs cannot be read", "error", err)
		l.lookAgain()
		return
	}
	for _, r := range running {
		l.lead(ctx, r.ID)
	}
}

// stopCancelled stops the execution of every led run a person asked to cancel. The request is in
// the database, so whatever happens now, the cancel is not forgotten.
func (l *Leader) stopCancelled(ctx context.Context) {
	l.mu.Lock()
	led := make(map[string]context.CancelFunc, len(l.led))
	for run, stop := range l.led {
		led[run] = stop
	}
	l.mu.Unlock()
	for run, stop := range led {
		requested, err := l.Engine.CancelRequested(ctx, run)
		if err != nil {
			l.log().Error("a cancel request cannot be read", "run", run, "error", err)
			l.lookAgain()
			continue
		}
		if requested {
			stop()
		}
	}
}

// stopAsked stops every attempt at work that a person asked to stop. As a cancel, the request is in
// the database and is not forgotten.
func (l *Leader) stopAsked(ctx context.Context) {
	l.mu.Lock()
	stops := make(map[string]context.CancelFunc, len(l.stops))
	for attempt, stop := range l.stops {
		stops[attempt] = stop
	}
	l.mu.Unlock()
	for attempt, stop := range stops {
		l.stopIfAsked(ctx, attempt, stop)
	}
}

func (l *Leader) stopIfAsked(ctx context.Context, attempt string, stop context.CancelFunc) {
	requested, err := l.Engine.StopRequested(ctx, attempt)
	if err != nil {
		l.log().Error("a stop request cannot be read", "attempt", attempt, "error", err)
		l.lookAgain()
		return
	}
	if requested {
		stop()
	}
}

// own gives an attempt a context of its own under that of its run, so that a stop ends it and no
// other. The returned function lets it go.
func (l *Leader) own(stop context.Context, attempt string) (context.Context, func()) {
	one, cancel := context.WithCancel(stop)
	l.mu.Lock()
	l.stops[attempt] = cancel
	l.mu.Unlock()
	// Asked between the claim and here, a look may have passed it already.
	l.stopIfAsked(context.WithoutCancel(stop), attempt, cancel)
	return one, func() {
		l.mu.Lock()
		delete(l.stops, attempt)
		l.mu.Unlock()
		cancel()
	}
}

// errStore says that the database did not answer, which tells nothing of a process.
var errStore = errors.New("the database did not answer")

// stopLost proves stopped what may be left of attempts of unknown outcome in the tree of a run. gone
// is false when a process may still work there, err then says why.
func (l *Leader) stopLost(ctx context.Context, run string) (gone bool, err error) {
	lost, err := l.Engine.Lost(ctx, run)
	if err != nil {
		return false, fmt.Errorf("%w: %w", errStore, err)
	}
	if len(lost) == 0 {
		return true, nil
	}
	// A sandbox that cannot show what it finds proves nothing about what is gone.
	if err := l.Sandbox.Check(ctx); err != nil {
		return false, err
	}
	for _, a := range lost {
		if err := l.Sandbox.Stop(ctx, a.ID); err != nil {
			return false, err
		}
		if err := l.Engine.Gone(ctx, a.ID); err != nil {
			return false, fmt.Errorf("%w: %w", errStore, err)
		}
	}
	// What a lost attempt's check in a container changed is compared now that it has stopped.
	l.CompareGuards(ctx)
	return true, nil
}

// clear reports whether the next attempt of a run may be taken: nothing is started beside a process
// that may still work in the same tree, and the run waits for the person instead.
func (l *Leader) clear(ctx context.Context, run string) (clear, goOn bool) {
	l.endLooks(ctx, run)
	gone, err := l.stopLost(ctx, run)
	switch {
	case gone:
		return true, true
	case errors.Is(err, errStore):
		l.log().Error("what may be left of a lost process cannot be read", "run", run, "error", err)
		l.lookAgain()
		return false, false
	}
	l.log().Error("a lost process may still run, so nothing is started", "run", run, "error", err)
	if err := l.Engine.MayRun(ctx, run); err != nil {
		l.log().Error("that could not be written", "run", run, "error", err)
		l.lookAgain()
		return false, false
	}
	return false, true
}

// activate gives the ready runs the places their projects and the machine have: those of one
// project by the priority of their task, then the one that stopped earlier. A live hotfix lets no
// other run of its project go on. A run whose base no repository gives stays ready, for the queue's
// look to bring it back or close it (rescue), and so do the later ones of its project.
func (l *Leader) activate(ctx context.Context) {
	if l.alone == nil {
		l.alone = map[string]bool{}
	}
	var ready []nodes.Run
	stopped := map[string]int64{}
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if ready, err = tx.Runs(nodes.RunFilter{Status: nodes.RunReady}); err != nil {
			return err
		}
		for _, r := range ready {
			// One with no stop of its own goes after those that stopped.
			stopped[r.ID] = math.MaxInt64
			events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{"run." + string(nodes.RunWaiting)}, Limit: 1})
			if err != nil {
				return err
			}
			for _, e := range events {
				stopped[r.ID] = e.Seq
			}
		}
		return nil
	})
	if err != nil {
		l.log().Error("the ready runs cannot be read", "error", err)
		l.lookAgain()
		return
	}
	var projects []string
	of := map[string][]nodes.Run{}
	for _, r := range ready {
		if of[r.Project] == nil {
			projects = append(projects, r.Project)
		}
		of[r.Project] = append(of[r.Project], r)
	}
	for _, project := range projects {
		// Without a queue no run is held, and the priorities count as equal.
		queue, err := l.Engine.Queue(ctx, project)
		if err != nil && ctx.Err() == nil {
			l.log().Error("the queue cannot be read, so the answered runs go on by their stops", "project", project, "error", err)
		}
		urgency := func(r nodes.Run) int {
			for _, q := range queue.Items {
				if n, err := strconv.Atoi(q.Priority); err == nil && q.ID == r.Task {
					return n
				}
			}
			// None goes after 5.
			return 6
		}
		runs := of[project]
		slices.SortStableFunc(runs, func(a, b nodes.Run) int {
			return cmp.Or(urgency(a)-urgency(b), cmp.Compare(stopped[a.ID], stopped[b.ID]), strings.Compare(a.Task, b.Task))
		})
		p, err := l.project(ctx, project)
		free, lost := err == nil && p.Autopilot == nodes.Free, false
		for _, r := range runs {
			if len(queue.Alone) > 0 && !slices.Contains(queue.Alone, r.Task) {
				if !l.alone[r.ID] {
					l.alone[r.ID] = true
					l.log().Info("an answered run waits for a hotfix, which runs alone", "run", r.ID, "hotfix", strings.Join(queue.Alone, ", "))
				}
				l.Engine.Stuck(r.ID, nodes.StuckBehind)
				l.lookLater(ctx)
				continue
			}
			delete(l.alone, r.ID)
			// Those behind one that waits for its base wait with it, and take no place either.
			if lost {
				l.Engine.Stuck(r.ID, nodes.StuckBehind)
				continue
			}
			err := l.baseHeld(ctx, r)
			if err != nil {
				l.Engine.Stuck(r.ID, nodes.StuckBase)
				l.log().Error("the base of a ready run cannot be had", "run", r.ID, "error", err)
				// Without stops each goes on by its own base.
				lost = !free
				l.lookLater(ctx)
				continue
			}
			// Without stops it is set once it is known, or a run that fails at every look would be stuck by turns.
			if !free {
				l.Engine.Stuck(r.ID, "")
			}
			_, on, err := l.Engine.Activate(ctx, r.Project, r.ID)
			var stuck nodes.StuckWhy
			switch {
			// One without a yes was paused with the answer; only a press just before it is here.
			case err == nil, errors.Is(err, nodes.ErrNoSlot), errors.Is(err, nodes.ErrUntrusted):
			case errors.Is(err, nodes.ErrShut):
				// It waits for its place in the next build, or for a gate that opens again, which writes
				// no event.
				l.lookLater(ctx)
			default:
				l.log().Error("a ready run cannot go on", "project", r.Project, "error", err)
				l.lookAgain()
				// Only where it then holds no new task: a stuck run gives its place of the machine away.
				if free {
					stuck = nodes.StuckFault
				}
			}
			l.Engine.Stuck(r.ID, stuck)
			// The run that goes on may be a hotfix, which holds those behind it from now.
			if on {
				if now, err := l.Engine.Queue(ctx, project); err == nil {
					queue = now
				}
			}
		}
	}
}

// baseHeld fails when no repository gives the commit a run is to go on from.
func (l *Leader) baseHeld(ctx context.Context, r nodes.Run) error {
	if l.Bases == nil {
		return nil
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(r.Project)
		return err
	}); err != nil {
		return err
	}
	_, err := l.Bases.Holding(ctx, p.Path, r.BaseCommit)
	return err
}

// lookLater asks for a look after a pause, once however often it is called in it: a repository is
// asked with git, so what may last is not asked at every look.
func (l *Leader) lookLater(ctx context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.later {
		return
	}
	l.later = true
	l.wg.Go(func() {
		select {
		case <-ctx.Done():
		case <-time.After(orElse(l.Pause, 30*time.Second)):
			l.mu.Lock()
			l.later = false
			l.mu.Unlock()
			l.lookAgain()
		}
	})
}

// lead gives a running run a goroutine of its own, unless it has one.
func (l *Leader) lead(ctx context.Context, run string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, led := l.led[run]; led || l.broken[run] {
		return
	}
	stop, cancel := context.WithCancel(ctx)
	l.led[run] = cancel
	l.wg.Go(func() {
		seen := l.follow(ctx, stop, run)
		cancel()
		l.mu.Lock()
		delete(l.led, run)
		l.mu.Unlock()
		// What happened after the run was last read may have been for it, and was not acted on
		// while it was led. Asked after the run is let go, so that a later event meets a look that
		// sees it free.
		last, err := l.lastEvent(context.WithoutCancel(ctx))
		l.mu.Lock()
		defer l.mu.Unlock()
		l.again = l.again || err != nil || last > seen
	})
}

func (l *Leader) lastEvent(ctx context.Context) (last int64, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		last, err = tx.LastEvent()
		return err
	})
	return last, err
}

// follow takes one node of a run after another while it runs. It returns the number of the last
// event there was when it last read the run. stop ends with the daemon, ctx, and with a cancel.
func (l *Leader) follow(ctx, stop context.Context, run string) (seen int64) {
	for stop.Err() == nil {
		var r nodes.Run
		var node nodes.Node
		var until time.Time
		var paused bool
		err := l.Engine.Store.Read(context.WithoutCancel(ctx), func(tx nodes.Tx) (err error) {
			if seen, err = tx.LastEvent(); err != nil {
				return err
			}
			if r, err = tx.Run(run); err != nil {
				return err
			}
			if until, _, err = nodes.PostponedOf(tx, r); err != nil {
				return err
			}
			if _, paused, err = nodes.PauseOf(tx, r); err != nil {
				return err
			}
			list, err := tx.Nodes(run)
			if err == nil && len(list) > 0 {
				node = list[len(list)-1]
			}
			return err
		})
		if err != nil {
			l.log().Error("a run cannot be read", "run", run, "error", err)
			l.lookAgain()
			return seen
		}
		if r.Status != nodes.RunRunning {
			return seen
		}
		// A run that waits for the provider. The deadline is a record, so it has no monotonic clock: the time
		// this Mac slept counts, which Go's timers stand still for, and it is looked at again every 10 s. A
		// pause goes to the claim at once, which honours it.
		if left := time.Until(until); left > 0 && !paused {
			sleep(stop, min(left, waitLook))
			continue
		}
		// No stage begins while Reel waits to switch. The run keeps its goroutine and looks by itself:
		// a gate that opens writes no event. A pause goes to the claim here too.
		if !paused && l.Engine.GateState() == nodes.GateDraining {
			sleep(stop, waitLook)
			continue
		}
		kind, goOn := l.step(ctx, stop, r, node)
		if !goOn {
			return seen
		}
		// The next attempt would only meet the same network or the same limit.
		if (kind == executors.Network || kind == executors.ProviderLimit) && l.running(context.WithoutCancel(ctx), run) {
			sleep(stop, orElse(l.Pause, 30*time.Second))
		}
	}
	return seen
}

func (l *Leader) running(ctx context.Context, run string) (running bool) {
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		running = r.Status == nodes.RunRunning
		return err
	})
	return err == nil && running
}

// finishing bounds the writing of a result, which goes on when the daemon stops.
const finishing = 30 * time.Second

// step is one attempt of a node: claim, request, start, events, result. It reports why the
// attempt failed, and whether the run may be taken further.
func (l *Leader) step(ctx, stop context.Context, run nodes.Run, node nodes.Node) (executors.ErrorKind, bool) {
	// What is written stays true whether or not the daemon is stopping.
	live := context.WithoutCancel(ctx)
	stage, _ := run.Route.Stage(node.Stage)
	if clear, goOn := l.clear(live, run.ID); !clear {
		return "", goOn
	}
	a, sent, held, refused, err := l.claim(live, stop, run, node, stage)
	// A pause was honoured instead, so the run waits.
	if errors.Is(err, nodes.ErrHeld) {
		return "", true
	}
	// The gate was shut after the look above, or is closed. The run is not let go, as above.
	if errors.Is(err, nodes.ErrShut) {
		sleep(stop, waitLook)
		return "", true
	}
	if err != nil {
		// Refused means that somebody else moved the run in the meantime.
		if !errors.Is(err, nodes.ErrRefused) && stop.Err() == nil {
			l.log().Error("a node cannot be claimed", "run", run.ID, "error", err)
			l.lookAgain()
		}
		return "", false
	}
	// It waits for the person now, which the next reading of the run finds.
	if held {
		return "", true
	}
	// The node was read before the claim, which may have given it the executor chosen since.
	node.Executor = a.Requested
	// Nothing is started for it: the attempt says why, and the run waits for the person.
	if refused != nil {
		kind := executors.Configuration
		var fault interface{ Fault() executors.Failure }
		if errors.As(refused, &fault) {
			kind = fault.Fault().Kind
		}
		why := strings.ReplaceAll(strings.ReplaceAll(refused.Error(), settings.ErrInvalid.Error()+": ", ""), "ship: ", "")
		what := "nothing was sent: "
		if stage.Name != process.Ship {
			what = "nothing was started: "
		}
		return l.finish(live, run.ID, a.ID, executors.Result{Status: executors.Failed, Usage: executors.Unused(), Failure: executors.Failure{
			Kind: kind, Message: string(artifacts.Redact([]byte(what + why))),
		}})
	}
	stop, done := l.own(stop, a.ID)
	defer done()
	req, told, err := l.request(live, run, node, stage, a.ID)
	if sent.To != "" {
		req.Run.Reach, req.Run.Shown = sent.To, sent.Shown
	}
	// No agent works without the project's rules and checks, and a repeat would read the same commit.
	if errors.Is(err, knowledge.ErrInvalid) || errors.Is(err, settings.ErrInvalid) {
		return l.finish(live, run.ID, a.ID, executors.Result{Status: executors.Failed, Usage: executors.Unused(), Failure: executors.Failure{
			Kind: executors.Configuration, Message: err.Error(),
		}})
	}
	if err != nil {
		return "", l.broke(live, run.ID, a.ID, nil, fmt.Errorf("the request of the stage cannot be built: %w", err))
	}
	runtime, ok := l.Runtimes[node.Executor.Runtime]
	if !ok {
		return l.finish(live, run.ID, a.ID, executors.Result{Status: executors.Failed, Usage: executors.Unused(), Failure: executors.Failure{
			Kind: executors.Configuration, Message: "no runtime " + node.Executor.Runtime + " is set up",
		}})
	}
	agent := node.Executor.Runtime != executors.Reel
	if stage.Output == artifacts.Knowledge {
		knowledge, err := l.Engine.KnowledgeOfResolution(live, run)
		if err != nil {
			return "", l.broke(live, run.ID, a.ID, nil, fmt.Errorf("the result of the stage cannot be written: %w", err))
		}
		if knowledge != nil {
			runtime, agent = settled{runtime, knowledge}, false
		}
	}
	// Nothing of it has begun yet, so a stage that acts outside is not started either.
	if stop.Err() != nil {
		return l.finish(live, run.ID, a.ID, executors.Result{Status: executors.Stopped, Usage: executors.Unused()})
	}
	// Once begun, what acts outside is not broken off; its runtime decides what a Cancel means.
	begin := stop
	if stage.ActsOutside {
		begin = context.WithoutCancel(stop)
	}
	// Where no agent runs nobody is told anything. What one is told is recorded before it runs.
	if agent {
		if err := l.Engine.Gave(live, a.ID, told); err != nil {
			return "", l.broke(live, run.ID, a.ID, nil, fmt.Errorf("what the stage is given cannot be recorded: %w", err))
		}
	}
	execution, err := runtime.Start(begin, req)
	if err != nil {
		failure := executors.FailureOf(err)
		status := executors.Failed
		switch failure.Kind {
		case executors.Unknown:
			status = executors.Undetermined
		case executors.Cancelled:
			status = executors.Stopped
		}
		res := executors.Result{Status: status, Failure: failure}
		// Of kind unknown the agent may have started, and may still run.
		if failure.Kind != executors.Unknown {
			res.Usage = executors.Unused()
		}
		return l.finish(live, run.ID, a.ID, res)
	}
	if err := l.Engine.Started(live, a.ID); err != nil {
		return "", l.broke(live, run.ID, a.ID, execution, fmt.Errorf("the start cannot be recorded: %w", err))
	}
	res, ended, err := l.observe(ctx, stop, stage, a.ID, execution)
	switch {
	case !ended:
		// Left active: the recovery of the next start proves what still runs.
		l.log().Error("an attempt did not end in time", "run", run.ID, "attempt", a.ID)
		return "", false
	case err != nil:
		return "", l.broke(live, run.ID, a.ID, execution, fmt.Errorf("the result cannot be had: %w", err))
	}
	res.Checked = req.Checks != nil && checking(req.Checks.Profiles)
	res.Framed = req.Checks != nil
	res.Returned = res.Status == executors.Undetermined && run.Mode == nodes.AutopilotFree &&
		stage.Name == process.Ship && node.Executor.Runtime == executors.Reel
	return l.finish(live, run.ID, a.ID, res)
}

// claim claims the node, for the stage that sends by how far the run may be taken now. The team's
// rules are asked first, and then, as a yes the person gave before is good while what would be sent is
// what they saw, that. refused is why the team lets nothing be sent.
func (l *Leader) claim(live, stop context.Context, run nodes.Run, node nodes.Node, stage process.Stage) (a nodes.Attempt, sent nodes.Sent, held bool, refused, err error) {
	// A project git is held off has no run go on until a person has looked: the stage says so and
	// waits for them.
	p, err := l.project(live, run.Project)
	if err != nil {
		return a, sent, false, nil, err
	}
	if p.Tampered != "" {
		a, err = l.Engine.Claim(live, node.ID)
		return a, sent, false, workspace.ErrGitHeld, err
	}
	if stage.Name != process.Ship {
		// A choice that cannot be read starts no agent on another model than the person chose.
		_, unread := nodes.ModelsOf(p.Models)
		if unread != nil {
			unread = errors.New(strings.TrimPrefix(unread.Error(), nodes.ErrRefused.Error()+": "))
		}
		a, err = l.Engine.Claim(live, node.ID)
		return a, sent, false, unread, err
	}
	var seen nodes.Previewed
	var show bool
	if seen.To, show, seen.Yes, err = l.Engine.Sending(live, run.ID); err != nil {
		return a, sent, false, nil, err
	}
	refused = l.sendable(stop, run, seen.To)
	if stop.Err() != nil {
		return a, sent, false, nil, stop.Err()
	}
	if refused != nil {
		a, err = l.Engine.Claim(live, node.ID)
		return a, sent, false, refused, err
	}
	if show && seen.Yes != "" {
		preview, err := l.preview(stop, run, node, seen.To)
		if stop.Err() != nil {
			return a, sent, false, nil, stop.Err()
		}
		// One that cannot be made says nothing: the ship itself refuses what was not shown.
		if err == nil {
			seen.Digest = preview.Digest
		} else {
			l.log().Warn("what a run would send cannot be shown", "run", run.ID, "error", err)
		}
	}
	a, sent, held, err = l.Engine.ClaimShip(live, node.ID, seen)
	return a, sent, held, nil, err
}

// preview is what the ship stage of the node would send when it goes as far as to.
func (l *Leader) preview(ctx context.Context, run nodes.Run, node nodes.Node, to reach.Level) (forge.Preview, error) {
	stage, _ := run.Route.Stage(node.Stage)
	// There is no attempt yet; the node names whatever the preview keeps on disk.
	req, _, err := l.request(ctx, run, node, stage, node.ID)
	if err != nil {
		return forge.Preview{}, err
	}
	req.Run.Reach = to
	return l.Outbox.Preview(ctx, req)
}

// Preview is what a run that waits to be seen would send if the person said yes now.
func (l *Leader) Preview(ctx context.Context, run string) (forge.Preview, error) {
	var r nodes.Run
	var node nodes.Node
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		if r.Status != nodes.RunWaiting || r.Need != nodes.NeedSend {
			return fmt.Errorf("%w: the run does not wait to be seen", nodes.ErrRefused)
		}
		list, err := tx.Nodes(run)
		if err == nil && len(list) > 0 {
			node = list[len(list)-1]
		}
		return err
	})
	if err != nil {
		return forge.Preview{}, err
	}
	to, _, _, err := l.Engine.Sending(ctx, run)
	if err != nil {
		return forge.Preview{}, err
	}
	if err := l.sendable(ctx, r, to); err != nil {
		return forge.Preview{}, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return l.preview(ctx, r, node, to)
}

// request is everything the runtime is told about an attempt.
func (l *Leader) request(ctx context.Context, run nodes.Run, node nodes.Node, stage process.Stage, attempt string) (executors.Request, nodes.Told, error) {
	var told nodes.Told
	req := executors.Request{
		Attempt: attempt, Executor: node.Executor, Stage: node.Stage, InstructionVersion: node.InstructionVersion,
		Output: stage.Output, Tree: run.Tree, BaseCommit: run.BaseCommit,
		Run: executors.RunInfo{ID: run.ID, Task: run.Task, Branch: run.Branch, Issue: run.Issue, StartedAt: run.CreatedAt, Release: run.Release},
	}
	var inputs []artifacts.Envelope
	var access nodes.Access
	var project nodes.Project
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(run.Project)
		if err != nil {
			return err
		}
		access, project = p.Access, p
		// Of this moment too. The runtime opens them, where it runs something at all.
		if req.Tools, err = workspace.HomeTools(p.HomeTools); err != nil {
			return err
		}
		req.Run.Repository, req.Run.Account = p.Path, p.Account
		req.Run.Reach, _ = reach.Effective(run.Reach, p.Reach)
		first := run
		for first.Previous != "" {
			before, err := tx.Run(first.Previous)
			if err != nil {
				return err
			}
			if before.Tree != run.Tree {
				break
			}
			first = before
		}
		req.Run.Given = first.CreatedAt
		for _, id := range node.Inputs {
			a, err := tx.Artifact(id)
			if err != nil {
				return err
			}
			inputs = append(inputs, a)
		}
		return nil
	})
	if err != nil {
		return req, told, err
	}
	for _, in := range inputs {
		content, err := l.Engine.Content.Get(ctx, in.Digest)
		if err != nil {
			return req, told, err
		}
		req.Inputs = append(req.Inputs, executors.Input{Kind: in.Kind, Content: content})
	}
	if err = l.hooks(ctx, run, stage, &req); err != nil {
		return req, told, err
	}
	// Reel's own stage is told nothing: no model reads it. What it sends says what the route left out.
	if node.Executor.Runtime == executors.Reel {
		if req.Run.Notes, err = l.Engine.Notes(ctx, run.ID); err == nil {
			req.Run.Deferred, req.Run.Dismissed, err = l.Engine.ReviewNotes(ctx, run.ID)
		}
		if err == nil {
			req.Run.Wording, err = l.Engine.WordingOf(ctx, run.ID)
		}
		return req, told, err
	}
	if stage.Checks {
		if req.Checks, err = l.checks(ctx, run); err != nil {
			return req, told, err
		}
		if req.Checks != nil {
			req.Checks.Stacks, req.Checks.Inert, req.Checks.Covers, req.Checks.Proves = stage.Stacks, stage.Inert, stage.Covers, stage.Proves
			req.Checks.Carries, req.Checks.Compares = stage.Carries, stage.Compares
		}
		// Asked at each attempt: what a person chose meanwhile holds for this one.
		if req.Checks != nil && stage.Place {
			where, err := l.place(ctx, project, run.BaseCommit)
			if err != nil && !errors.Is(err, nodes.ErrRefused) {
				return req, told, err
			}
			req.Checks.Place = where
		}
		if req.Checks != nil && stage.Evidence {
			if req.Checks.Evidence, err = l.Engine.Evidence(ctx, run.ID); err != nil {
				return req, told, err
			}
		}
		// Reel writes its own section of the verification where the project has any script, so that
		// a change of one is named there.
		if req.Checks == nil && stage.Hooks {
			if req.Checks, err = l.scripted(ctx, run); err != nil {
				return req, told, err
			}
		}
		// Read at each attempt. Only where a pull request is opened does anybody wait for CI.
		if req.Checks != nil && stage.Access {
			if l.ChecksClosed {
				access = nodes.Closed
			}
			req.Checks.Access = string(cmp.Or(access, nodes.Closed))
			req.Checks.ToCI = req.Run.Reach == reach.PullRequest || req.Run.Reach == reach.Merge
			// Asked at each attempt. Without the names no criterion is left to CI, and nothing fails.
			if req.Checks.ToCI && stage.Grounds {
				asking, done := context.WithTimeout(ctx, namesWithin)
				req.Checks.Seen, err = l.Outbox.CheckNames(asking, project.Path, project.Account)
				done()
				if err != nil {
					req.Checks.Seen = nil
					l.log().Warn("the checks of the pull requests cannot be asked about", "run", run.ID, "error", err)
				}
			}
		}
	}
	if req.Instruction, err = l.Engine.Instruction(ctx, node.ID); err != nil {
		return req, told, err
	}
	if req.Language, err = l.stageLanguage(ctx, run, project.Path, stage); err != nil {
		return req, told, err
	}
	if told, err = l.Engine.Knowledge(ctx, run.ID, node.Stage, req.Inputs); err != nil {
		return req, told, err
	}
	req.Knowledge = told.Text
	// A reader is told of a conflict with what the change kept of both sides, counted on all of it, and
	// whoever verifies it how its criteria are read.
	if stage.Output == artifacts.Review || stage.Output == artifacts.Verification {
		if err := forReader(req.Inputs, stage.Output); err != nil {
			return req, told, err
		}
	}
	// A reader is not led by the author's story. What it is told of the project was chosen from all
	// of the change. A run begun before repairs goes on as it did.
	for i, in := range req.Inputs {
		if run.Route.HasReReview() && stage.Output == artifacts.Review && in.Kind == artifacts.Change {
			if req.Inputs[i].Content, err = artifacts.ForReader(in.Content); err != nil {
				return req, told, err
			}
		}
	}
	return req, told, nil
}

// forReader puts in place of a conflict among the inputs what whoever writes output is told of it.
func forReader(inputs []executors.Input, output artifacts.Kind) error {
	told, changed := -1, -1
	for i, in := range inputs {
		switch in.Kind {
		case artifacts.Conflict:
			told = i
		// The reader of a repair is given the change before it too, and the present one last.
		case artifacts.Change:
			changed = i
		}
	}
	if told < 0 || changed < 0 {
		return nil
	}
	conflict, err := artifacts.ParseConflict(inputs[told].Content)
	if err != nil {
		return err
	}
	if output == artifacts.Verification {
		inputs[told].Content, err = artifacts.ConflictForVerify(conflict)
		return err
	}
	change, err := artifacts.ParseChange(inputs[changed].Content)
	if err != nil {
		return err
	}
	inputs[told].Content, err = artifacts.ConflictForReader(conflict, change)
	return err
}

// checks are what the team's file says of the checks at the run's base, nil for a project whose only
// profile is generic, which checks nothing.
func (l *Leader) checks(ctx context.Context, run nodes.Run) (*executors.Checks, error) {
	team, err := l.Engine.Team(ctx, run.Project, run.BaseCommit)
	if err != nil || !checkable(team) {
		return nil, err
	}
	return &executors.Checks{Profiles: team.Profiles, FullRun: cmp.Or(team.FullRun, "local")}, nil
}

// observe records what an execution says until it has its result. It reports false when a
// stopping daemon gave up waiting for it.
func (l *Leader) observe(ctx, stop context.Context, stage process.Stage, attempt string, execution executors.Execution) (executors.Result, bool, error) {
	live := context.WithoutCancel(ctx)
	waiting, giveUp := context.WithCancel(live)
	defer giveUp()
	type end struct {
		result executors.Result
		err    error
	}
	ended := make(chan end, 1)
	go func() {
		res, err := execution.Result(waiting)
		ended <- end{res, err}
	}()
	// missed counts what could not be written: lost as what did not fit into the runtime's queue.
	missed := 0
	record := func(ev executors.Event) {
		if err := l.Engine.Record(live, attempt, ev); err != nil {
			missed++
			l.log().Error("an event could not be recorded", "attempt", attempt, "error", err)
		}
	}
	grace := orElse(l.Grace, 15*time.Second)
	if stage.ActsOutside {
		grace = orElse(l.OutsideGrace, 30*time.Second)
	}
	events, stopped, stopping := execution.Observe(), stop.Done(), ctx.Done()
	var late <-chan time.Time
	for {
		select {
		case ev, more := <-events:
			if !more {
				events = nil
				continue
			}
			record(ev)
		case <-stopped:
			stopped = nil
			go l.cancel(live, attempt, execution, grace)
		case <-stopping:
			stopping = nil
			late = time.After(grace)
		case <-late:
			return executors.Result{}, false, nil
		case e := <-ended:
			// What it had said before it ended.
			for events != nil {
				select {
				case ev, more := <-events:
					if !more {
						events = nil
						continue
					}
					record(ev)
				default:
					events = nil
				}
			}
			// Of a runtime that counted nothing, what was missed here is no whole number.
			if e.result.Lost != nil {
				lost := *e.result.Lost + missed
				e.result.Lost = &lost
			}
			return e.result, true, e.err
		}
	}
}

func (l *Leader) cancel(ctx context.Context, attempt string, execution executors.Execution, within time.Duration) {
	ctx, done := context.WithTimeout(ctx, within)
	defer done()
	if err := execution.Cancel(ctx); err != nil {
		l.log().Error("an execution did not stop", "attempt", attempt, "error", err)
	}
}

// finish writes the result of an attempt.
func (l *Leader) finish(ctx context.Context, run, attempt string, res executors.Result) (executors.ErrorKind, bool) {
	ctx, done := context.WithTimeout(ctx, finishing)
	defer done()
	if err := l.Engine.Finish(ctx, attempt, res); err != nil {
		return "", l.broke(ctx, run, attempt, nil, fmt.Errorf("the result cannot be recorded: %w", err), res)
	}
	// What was sent says how far it goes by itself; Jig's state says it beside.
	if res.Status == executors.Completed && res.Kind == artifacts.PullRequest {
		if err := l.Engine.NoteThrough(ctx, run); err != nil {
			l.log().Warn("how far the notes of a release go is not in Jig's state", "run", run, "error", err)
		}
	}
	return res.Failure.Kind, true
}

// broke ends an attempt that Reel itself failed on: its outcome is written as unknown, so that it
// waits for a person, for a repeat would spend tokens and meet the same fault. It reports whether
// the run may be taken further, which it may only when the attempt had ended after all.
func (l *Leader) broke(ctx context.Context, run, attempt string, execution executors.Execution, cause error, had ...executors.Result) bool {
	l.log().Error("an attempt broke inside Reel", "run", run, "attempt", attempt, "error", cause)
	// A time of its own: what broke may have used up the caller's.
	ctx, done := context.WithTimeout(context.WithoutCancel(ctx), finishing)
	defer done()
	if execution != nil {
		l.cancel(ctx, attempt, execution, orElse(l.Grace, 15*time.Second))
	}
	var finished bool
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		a, err := tx.Attempt(attempt)
		finished = err == nil && a.Status.Finished()
		return err
	})
	if finished {
		return true
	}
	lost := executors.Result{Status: executors.Undetermined, Failure: executors.Failure{Kind: executors.Unknown, Message: cause.Error()}}
	// What was spent and how the checks ended is known all the same.
	for _, res := range had {
		lost.Usage, lost.CheckResults, lost.Lost = res.Usage, res.CheckResults, res.Lost
	}
	// With no execution and no result, nothing was started.
	if execution == nil && len(had) == 0 {
		lost.Usage = executors.Unused()
	}
	err = l.Engine.Finish(ctx, attempt, lost)
	if err != nil {
		l.log().Error("not even that could be written, the run is left alone until a restart", "run", run, "error", err)
		l.mu.Lock()
		defer l.mu.Unlock()
		l.broken[run] = true
	}
	return false
}
