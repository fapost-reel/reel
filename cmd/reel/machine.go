package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"sync/atomic"
	"time"

	knowing "github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/knowledge"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/settings"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/terminal"
	"github.com/fapost-reel/reel/adapters/project/git"
	claudecode "github.com/fapost-reel/reel/adapters/runtime/claude-code"
	"github.com/fapost-reel/reel/adapters/runtime/ship"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
	rules "github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/workspace"
)

// machine is what carries runs out on this computer: the agents, where they work and the way to the
// forge. newMachine makes it (wire_darwin.go, wire_other.go); a test puts its own there.
type machine struct {
	runtimes map[string]executors.Runtime
	sandbox  workspace.Sandbox
	// containers finds the container a project lives in; nil where no check runs in one.
	containers workspace.Containers
	// scripts starts a project's scripts after a merge, without limits; nil runs none.
	scripts workspace.Scripts
	// homeTools finds the tools of the home folder a person may allow.
	homeTools workspace.HomeShelf
	// board moves the cards of the teams' boards through servers of the projects, tracker over HTTP with the tokens
	// keeper keeps; nil leaves those boards alone.
	board   external.Board
	tracker external.Tracker
	// boardSetup are the trackers such a board is set up in, from what a person chooses on the page; none sets none up.
	boardSetup []external.Connector
	// ports are told what the daemon listens on; nil where no check runs.
	ports *ownPorts
	trees workspace.Trees
	forge forge.Forge
	// secrets is what the nodes take their token from; the page asks it only when it was saved.
	secrets secrets.Store
	// telegram, desktop and keeper carry the messages to the person and keep their bot's token; with
	// neither of the first two none is sent.
	telegram notices.Telegram
	desktop  notices.Desktop
	keeper   secrets.Keeper
	// channel speaks to the channels of the teams with a token keeper keeps; nil sends nothing there.
	channel external.Channel
	// issues reads an issue of a project's tracker; nil leaves that out.
	issues issueReader
	// poll, grace and outsideGrace are the leader's; zero takes its own.
	poll, grace, outsideGrace time.Duration
	// mergeNoChecks is how long no check is waited for; zero takes the leader's.
	mergeNoChecks time.Duration
	// mergePoll is how often a pull request to be merged is looked at; zero takes the leader's.
	mergePoll time.Duration
	// watchPoll is how often one pull request Reel does not merge is looked at; zero takes the leader's.
	watchPoll time.Duration
	// queuePoll is how often the queue is looked at; zero takes the leader's.
	queuePoll time.Duration
	// now is the clock the engine reads, for tests; nil takes the computer's.
	now func() time.Time
}

// issueReader is the reader with what the daemon asks of it when it starts and stops.
type issueReader interface {
	tracker.Reader
	SweepIssues(context.Context) error
	CloseIssues()
}

// starter is the leader as the interface asks it.
type starter struct {
	leader *lead.Leader
	// shipping knows which forge the origin of a project is on.
	shipping *ship.Runtime
	// lost says that the leader gave up, so that a new run would be led by nobody.
	lost atomic.Bool
}

var (
	_ runs.Machine      = (*starter)(nil)
	_ settings.Changes  = (*starter)(nil)
	_ knowing.Decisions = (*starter)(nil)
)

// startAgain is how a Reel that cannot take up its work is started anew.
const startAgain = "stop it and run `reel serve` again; a Reel started at login stops with `reel login stop`"

// copies are where Reel keeps its copies of the projects' default branches, in the data directory.
func copies(data string) git.Copies { return git.Copies{Dir: filepath.Join(data, "bases")} }

// newStarter makes the leader of this daemon's runs. Reel's own stage, which sends the work, is set
// up here beside the agents: it is told where Reel keeps its data.
func newStarter(engine *nodes.Engine, data string, m *machine, log *slog.Logger) *starter {
	if real, err := filepath.EvalSymlinks(data); err == nil {
		data = real
	}
	shipping := &ship.Runtime{Forge: m.forge, Data: data, Copies: copies(data), Sending: engine.Shipping, Knows: git.KnowledgeOf}
	engine.Forge, engine.Reader, engine.Keeper = shipping, shipping, shipping
	// A yes to a release is taken only against the branch as the forge gives it then.
	engine.Branch = shipping.Fresh
	runtimes := map[string]executors.Runtime{executors.Reel: shipping}
	maps.Copy(runtimes, m.runtimes)
	// The scripts before a send run in the sandbox of an agent's attempt, with no agent.
	shipping.Gates, _ = m.runtimes["claude-code"].(executors.Gates)
	// What a check in a container changed holds git off the project.
	if claude, ok := m.runtimes["claude-code"].(*claudecode.Runtime); ok {
		claude.Tampered = engine.HoldGit
	}
	programs, _ := m.runtimes["claude-code"].(workspace.Programs)
	leader := &lead.Leader{
		Data:      data,
		Publisher: shipping,
		Releases:  shipping,
		Scripts:   m.scripts, HookFiles: git.Source{Copies: copies(data)},
		Board: m.board, Tracker: m.tracker, BoardSetup: m.boardSetup, BoardSource: git.Source{Copies: copies(data)},
		Channel: m.channel, ChannelSource: git.Source{Copies: copies(data)},
		Engine: engine, Runtimes: runtimes, Sandbox: m.sandbox, Trees: m.trees, Containers: m.containers, Programs: programs, HomeTools: m.homeTools, Outbox: shipping,
		Head: git.Head, Base: git.Base, Bases: shipping, Parting: shipping, Log: log,
		Branch:   git.Branch,
		Telegram: m.telegram, Desktop: m.desktop, Keys: m.secrets, Keeper: m.keeper,
		Poll: m.poll, Grace: m.grace, OutsideGrace: m.outsideGrace,
		MergePoll: m.mergePoll, WatchPoll: m.watchPoll, QueuePoll: m.queuePoll, MergeNoChecks: m.mergeNoChecks,
	}
	// A run waits while somebody talks about it in this process.
	engine.Talking = leader.Talking
	return &starter{shipping: shipping, leader: leader}
}

// run leads until ctx ends, and then returns once what it ran has stopped and its results are kept.
func (s *starter) run(ctx context.Context) {
	if err := s.leader.Run(ctx); err != nil {
		s.lost.Store(true)
		s.leader.Log.Error("no run is led", "error", err)
	}
}

func (s *starter) StartManual(ctx context.Context, project, task string) (nodes.Run, error) {
	return s.starting(func() (nodes.Run, error) { return s.leader.StartManual(ctx, project, task) })
}

func (s *starter) StartFix(ctx context.Context, project string, task nodes.NewTask, existing bool, hold func() func()) (nodes.Run, error) {
	run, err := s.starting(func() (nodes.Run, error) { return s.leader.StartFix(ctx, project, task, existing, hold) })
	var choose *runs.ChooseAccount
	if errors.As(err, &choose) {
		err = fmt.Errorf("%w: the person chooses the account on the page, then try again: %w", nodes.ErrRefused, err)
	}
	return run, err
}

func (s *starter) ContinueOnFresh(ctx context.Context, run string, hold func() func()) (nodes.Run, error) {
	return s.starting(func() (nodes.Run, error) { return s.leader.ContinueOnFresh(ctx, run, hold) })
}

func (s *starter) StartNew(ctx context.Context, project string, task nodes.NewTask) (nodes.Run, error) {
	return s.starting(func() (nodes.Run, error) { return s.leader.StartNew(ctx, project, task) })
}

func (s *starter) StartAside(ctx context.Context, project string, a lead.Aside) (nodes.Run, error) {
	return s.starting(func() (nodes.Run, error) { return s.leader.StartAside(ctx, project, a) })
}

func (s *starter) TaskStarts(ctx context.Context, project string, tasks []string) ([]lead.TaskStart, error) {
	if s.lost.Load() {
		// Every press would meet this, so it is said of each task.
		out := make([]lead.TaskStart, len(tasks))
		for i, task := range tasks {
			out[i] = lead.TaskStart{Task: task, Err: errLost, Now: errLost}
		}
		return out, nil
	}
	starts, err := s.leader.TaskStarts(ctx, project, tasks)
	return choosingEach(starts), err
}

// choosingEach is choosing for what holds each start, where an account to choose holds none.
func choosingEach(starts []lead.TaskStart) []lead.TaskStart {
	for i := range starts {
		starts[i].Err = choosing(starts[i].Err)
	}
	return starts
}

func (s *starter) StartBreakage(ctx context.Context, project string, task nodes.NewTask, at nodes.BreakageAt, hold func() func()) (nodes.Run, error) {
	return s.starting(func() (nodes.Run, error) { return s.leader.StartBreakage(ctx, project, task, at, hold) })
}

// errLost is why a Reel that leads no runs starts none.
var errLost = errors.New("Reel could not take up its runs when it started: " + startAgain)

// starting starts a run while there is a leader to lead it, and says in the interface's words that
// an account has to be chosen.
func (s *starter) starting(start func() (nodes.Run, error)) (nodes.Run, error) {
	if s.lost.Load() {
		return nodes.Run{}, errLost
	}
	run, err := start()
	return run, choosing(err)
}

// choosing says in the interface's words that an account has to be chosen.
func choosing(err error) error {
	var choose *ship.ChooseAccount
	if errors.As(err, &choose) {
		return &runs.ChooseAccount{Logins: choose.Logins, Service: choose.Service, Err: err}
	}
	return err
}

// boards are the leader's, with the choice of an account as the page takes it.
type boards struct{ *lead.Leader }

func (b boards) StartBoard(ctx context.Context, at lead.BoardAt) (lead.BoardStart, error) {
	start, err := b.Leader.StartBoard(ctx, at)
	return start, choosing(err)
}

// ConnectionBarred is the leader's too.
func (s *starter) ConnectionBarred(ctx context.Context, path string) error {
	return s.leader.ConnectionBarred(ctx, path)
}

// SendConnection, TakeBackConnection and ConnectionRequest are the leader's, for the page that connects a folder.
func (s *starter) SendConnection(ctx context.Context, path, account, commit string) (lead.ConnectionSent, error) {
	sent, err := s.leader.SendConnection(ctx, path, account, commit)
	return sent, choosing(err)
}

func (s *starter) TakeBackConnection(ctx context.Context, path, account string, taken forge.Taken) error {
	return choosing(s.leader.TakeBackConnection(ctx, path, account, taken))
}

func (s *starter) ConnectionRequest(ctx context.Context, path, account string) (forge.Sent, error) {
	sent, err := s.leader.ConnectionRequest(ctx, path, account)
	return sent, choosing(err)
}

// ConnectionLimits are the leader's too: it says itself that an account has to be chosen.
func (s *starter) ConnectionLimits(ctx context.Context, path, account string, connecting bool) ([]attach.Limit, error) {
	return s.leader.ConnectionLimits(ctx, path, account, connecting)
}

// HoldFolder is the leader's one place of a folder, against the agent that reads it.
func (s *starter) HoldFolder(path string) (func(), error) { return s.leader.HoldFolder(path) }

// Talk starts a conversation, about a new task or a step of a run, or the reading of a folder, while
// there is a leader that swept what was left.
func (s *starter) Talk(ctx context.Context, what terminal.What) (executors.Conversation, error) {
	if s.lost.Load() {
		return nil, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	if what.Folder != "" {
		return s.leader.ReadFolder(ctx, what.Folder, what.Name, what.Short)
	}
	if what.Conversation {
		return s.leader.Converse(ctx, what.Project, what.Name, what.Previous, what.Short)
	}
	if what.Run != "" {
		return s.leader.Discuss(ctx, what.Run, what.Node, what.Name, what.Short)
	}
	return s.leader.Talk(ctx, what.Project, what.Name, what.Previous, what.Opening, what.Short)
}

// The team's file is changed through the same leader, which carries out what a person said yes to.
func (s *starter) PreviewTeam(ctx context.Context, project string, want rules.Values) (lead.TeamPreview, error) {
	return s.leader.PreviewTeam(ctx, project, want)
}

func (s *starter) SendTeam(ctx context.Context, project string, want rules.Values, base, digest string) (nodes.FileChange, error) {
	if s.lost.Load() {
		return nodes.FileChange{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.SendTeam(ctx, project, want, base, digest)
}

func (s *starter) ReadKnowledge(ctx context.Context, project string) (lead.Knowledge, error) {
	return s.leader.ReadKnowledge(ctx, project)
}

func (s *starter) ReadSpecs(ctx context.Context, project string) (lead.Specs, error) {
	return s.leader.ReadSpecs(ctx, project)
}

func (s *starter) ReadRelease(ctx context.Context, project string, known *lead.Release, prefix *string) (lead.Release, error) {
	return s.leader.ReadRelease(ctx, project, known, prefix)
}

func (s *starter) PlanRelease(ctx context.Context, project string, chosen []string) error {
	if s.lost.Load() {
		return errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.PlanRelease(ctx, project, chosen)
}

func (s *starter) ChangeRelease(ctx context.Context, project, task string, wait bool, revision int64) error {
	if s.lost.Load() {
		return errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.ChangeRelease(ctx, project, task, wait, revision)
}

func (s *starter) DropRelease(ctx context.Context, project, task string, revision int64) error {
	if s.lost.Load() {
		return errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.DropRelease(ctx, project, task, revision)
}

func (s *starter) PrepareRelease(ctx context.Context, project string, ask lead.ReleaseAsk, hold func() func()) (nodes.Run, error) {
	if s.lost.Load() {
		return nodes.Run{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.PrepareRelease(ctx, project, ask, hold)
}

func (s *starter) AddToNotes(ctx context.Context, project, run string, hold func() func()) (nodes.Run, error) {
	if s.lost.Load() {
		return nodes.Run{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.AddToNotes(ctx, project, run, hold)
}

func (s *starter) RulesToCorrect(ctx context.Context, project, run string) ([]lead.ReleaseChoice, error) {
	if s.lost.Load() {
		return nil, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.RulesToCorrect(ctx, project, run)
}

func (s *starter) CorrectRules(ctx context.Context, project, run string, answers map[string]string, hold func() func()) (nodes.Run, error) {
	if s.lost.Load() {
		return nodes.Run{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.CorrectRules(ctx, project, run, answers, hold)
}

func (s *starter) ReleaseStart(ctx context.Context, project string, prefix *string, from string) (lead.ReleaseStart, error) {
	if s.lost.Load() {
		return lead.ReleaseStart{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.ReleaseStart(ctx, project, prefix, from)
}

func (s *starter) SendRoadmap(ctx context.Context, project string, set lead.RoadmapSet) (nodes.FileChange, error) {
	if s.lost.Load() {
		return nodes.FileChange{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.SendRoadmap(ctx, project, set)
}

func (s *starter) SendDecisions(ctx context.Context, project string, decisions []knowledge.Decision) (nodes.FileChange, error) {
	if s.lost.Load() {
		return nodes.FileChange{}, errors.New("Reel could not take up its work when it started: " + startAgain)
	}
	return s.leader.SendDecisions(ctx, project, decisions)
}

func (s *starter) ApprovedSource(ctx context.Context, project, commit, path string) ([]byte, bool, error) {
	return s.leader.ApprovedSource(ctx, project, commit, path)
}

func (s *starter) TeamCommit(ctx context.Context, project, known string) string {
	return s.leader.TeamCommit(ctx, project, known)
}

func (s *starter) FoundCarried(ctx context.Context, project, commit string) ([]string, error) {
	return s.leader.FoundCarried(ctx, project, commit)
}

func (s *starter) Head(ctx context.Context, root string) (string, error) {
	return s.leader.Head(ctx, root)
}

func (s *starter) Outcome(ctx context.Context, run string) (lead.Outcome, error) {
	return s.leader.Outcome(ctx, run)
}

func (s *starter) Changes(ctx context.Context, run string) (lead.Changes, error) {
	return s.leader.Changes(ctx, run)
}

func (s *starter) Preview(ctx context.Context, run string) (forge.Preview, error) {
	return s.leader.Preview(ctx, run)
}

func (s *starter) Stands(ctx context.Context, run string) error {
	return s.leader.Stands(ctx, run)
}

func (s *starter) Accounts(ctx context.Context, root string) ([]string, forge.Words, error) {
	return s.shipping.Accounts(ctx, root)
}
