// Package nodes holds projects, tasks, runs, nodes and attempts, and every rule about how they
// move. A store keeps them and refuses only what is structurally impossible.
package nodes

import (
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// Switch is the position of a project's autopilot.
type Switch string

const (
	Off   Switch = "off"
	Stops Switch = "stops"
	Free  Switch = "free"
)

// Access is what the checks of a project reach on this machine, a person's setting.
type Access string

const (
	// Closed reaches no port, which is what every check did before there was a setting.
	Closed Access = "closed"
	// Open reaches every port of this machine but Reel's own.
	Open Access = "open"
)

// Conversations is what the person a project talks with remembers, a person's setting.
type Conversations string

const (
	// OneConversation is one session for the whole task, gone on with at every talk.
	OneConversation Conversations = "one"
	// NewConversation starts each talk anew and keeps nothing of what was said.
	NewConversation Conversations = "new"
)

// Project is a repository on this machine.
type Project struct {
	ID, Path string
	// Disconnected says that a person took it out of Reel: Tx.Project and Tx.Projects leave it out.
	Disconnected bool
	// Trust is the person's answer whether they trust the project.
	Trust     Trust
	Autopilot Switch
	// Account is the login on the forge the project's work is sent as, "" while none is chosen.
	Account string
	// Reach is how far Reel takes the work of the project's runs.
	Reach reach.Level
	// Suspended is why the autopilot takes no new task, or "". Without stops Reel may lift it itself.
	Suspended string
	// Failures counts the autopilot runs that failed in a row.
	Failures int
	// Parallel is how many autopilot runs of the project run at a time, ChecksWait how many minutes
	// its pull request is waited on before a merge.
	Parallel, ChecksWait int
	// Depth is how much of a route the person's tasks take unless one says so itself, full or lean.
	Depth process.Depth
	// Access is what the project's checks reach on this machine beside their tree.
	Access Access
	// Conversations is what the agent a person talks with remembers.
	Conversations Conversations
	// TrackerConsent is the digest of what the person allowed of the project's tracker.File, "" for
	// nothing.
	TrackerConsent string
	// ScriptsDigest names the scripts that the person allowed, "" for none, and
	// ScriptsSince numbers the event after which merges run them.
	ScriptsDigest string
	ScriptsSince  int64
	// BoardDigest names the board that the person lets Reel move cards on, "" for none, and BoardSince
	// numbers the event after which runs move them.
	BoardDigest string
	BoardSince  int64
	// BoardLeads are the external.Leads of that board, as JSON with its form (keptBoard): where the cards belong
	// is known also while the default branch cannot be read.
	BoardLeads string
	// CheckPlace is where the person set the checks to run, PlaceDigest the container they allowed
	// and PlaceConsent what they saw of it, as JSON.
	CheckPlace   CheckPlace
	PlaceDigest  string
	PlaceConsent string
	// Tampered are the files a check in a container changed that the person has not looked at, one
	// to a line. While there is one, git is held off the project.
	Tampered string
	// HomeTools are the versions in the person's home folder that they let the project's runs read, as
	// workspace.HomeTools reads them; "" for none.
	HomeTools string
	// Models is the person's choice of executors, as ModelsOf reads it; "" for none.
	Models string
}

// Machine is what holds for every project of the machine.
type Machine struct {
	// Parallel is how many autopilot runs run at a time on the whole machine.
	Parallel int
	// NotifyMac turns notifications of macOS on, NotifyAutopilot and NotifyManual the Telegram messages
	// about the runs of the autopilot and about those a person started.
	NotifyMac, NotifyAutopilot, NotifyManual bool
	// Chat is where Telegram messages go, "" for nowhere, ChatName what the page calls it.
	Chat, ChatName string
	// NoticesAfter is the last event of the journal the selection of messages has read.
	NoticesAfter int64
	// SharedFolder is the folder of this Mac that Devilbox was last seen to share, "" when none was.
	SharedFolder string
	// DesktopShown is when macOS last took a test notification, zero when it never did.
	DesktopShown time.Time
	// Spoken is the code of the language agents speak to the person in, Documents of the one they write
	// documents in where the project names none; "" for neither chosen (settings.Languages).
	Spoken, Documents string
	// Trackers are the trackers whose tokens Reel put into the Keychain, which is never searched. An address may
	// stand here without a token, never the other way round.
	Trackers []TrackerToken
}

// TrackerToken is a tracker the person gave a token for, and whose it was then, "" for not known.
type TrackerToken struct{ Address, As string }

// Task is a task folder of Jig and Reel's record of it. Its text and class are the file's.
type Task struct {
	Project, ID string
	CreatedAt   time.Time
}

// Mode is how a run is led. A manual run works in the main checkout and a person decides; an
// autopilot run works in a tree of its own.
type Mode string

const (
	Manual        Mode = "manual"
	AutopilotStop Mode = "stops"
	AutopilotFree Mode = "free"
)

// Autopilot reports whether the run takes one of the autopilot's slots when it runs.
func (m Mode) Autopilot() bool { return m == AutopilotStop || m == AutopilotFree }

// RunStatus, NodeStatus and AttemptStatus say how far execution got. They say nothing about
// whether the result is good: that is evaluation, and whether a person took it is acceptance.
type RunStatus string

const (
	RunRunning    RunStatus = "running"
	RunWaiting    RunStatus = "waiting"
	RunReady      RunStatus = "ready"
	RunCompleted  RunStatus = "completed"
	RunFailed     RunStatus = "failed"
	RunCancelled  RunStatus = "cancelled"
	RunSuperseded RunStatus = "superseded"
)

type NodeStatus string

const (
	NodePending   NodeStatus = "pending"
	NodeRunning   NodeStatus = "running"
	NodeWaiting   NodeStatus = "waiting"
	NodeCompleted NodeStatus = "completed"
	NodeFailed    NodeStatus = "failed"
	NodeCancelled NodeStatus = "cancelled"
)

type AttemptStatus string

const (
	AttemptScheduled AttemptStatus = "scheduled"
	AttemptRunning   AttemptStatus = "running"
	AttemptCompleted AttemptStatus = "completed"
	AttemptFailed    AttemptStatus = "failed"
	AttemptCancelled AttemptStatus = "cancelled"
	AttemptUnknown   AttemptStatus = "unknown"
)

// The moves a status may make. A status with no entry is final.
var (
	runMoves = map[RunStatus][]RunStatus{
		RunRunning: {RunWaiting, RunCompleted, RunFailed, RunCancelled, RunSuperseded},
		RunWaiting: {RunRunning, RunReady, RunCompleted, RunFailed, RunCancelled, RunSuperseded},
		RunReady:   {RunRunning, RunWaiting, RunCancelled},
	}
	nodeMoves = map[NodeStatus][]NodeStatus{
		NodePending: {NodeRunning, NodeFailed, NodeCancelled},
		NodeRunning: {NodeWaiting, NodeCompleted, NodeFailed, NodeCancelled},
		NodeWaiting: {NodeRunning, NodeFailed, NodeCancelled},
	}
	attemptMoves = map[AttemptStatus][]AttemptStatus{
		AttemptScheduled: {AttemptRunning, AttemptCompleted, AttemptFailed, AttemptCancelled, AttemptUnknown},
		AttemptRunning:   {AttemptCompleted, AttemptFailed, AttemptCancelled, AttemptUnknown},
	}
)

// Finished reports whether the status is the last one.
func (s RunStatus) Finished() bool     { return len(runMoves[s]) == 0 }
func (s NodeStatus) Finished() bool    { return len(nodeMoves[s]) == 0 }
func (s AttemptStatus) Finished() bool { return len(attemptMoves[s]) == 0 }

func (s RunStatus) may(next RunStatus) bool         { return slices.Contains(runMoves[s], next) }
func (s NodeStatus) may(next NodeStatus) bool       { return slices.Contains(nodeMoves[s], next) }
func (s AttemptStatus) may(next AttemptStatus) bool { return slices.Contains(attemptMoves[s], next) }

// Evaluation is what a checker said. There is no checker yet, so every run reads NotVerified.
type Evaluation string

const NotVerified Evaluation = "not_verified"

// Evaluation of a run is NotVerified until there are checkers to say otherwise.
func (r Run) Evaluation() Evaluation { return NotVerified }

// Acceptance is what a person said about a completed run.
type Acceptance string

const (
	Pending  Acceptance = "pending"
	Accepted Acceptance = "accepted"
	Rejected Acceptance = "rejected"
)

// Need is why a run stopped at a point where somebody has to decide.
type Need string

const (
	NeedNothing  Need = ""
	NeedAnswer   Need = "question"
	NeedCircling Need = "circling" // a stage asks questions for the third time
	NeedClass    Need = "class"    // another class was named, or the first one needs a person's word
	NeedAttempts Need = "attempts" // no attempt is left
	NeedUnknown  Need = "unknown"  // nobody knows how an attempt ended
	NeedAccess   Need = "access"   // the executor cannot be reached as it is set up
	// NeedVerification: the verification did not pass, so the run goes no further by itself.
	NeedVerification Need = "verification"
	// NeedReview: a review found a P0 or a P1.
	NeedReview Need = "review"
	// NeedSend: what would be sent has to be seen, and the person has not said yes to it.
	NeedSend Need = "send"
	// NeedGate: the design waits for a person's yes to the text that is shown.
	NeedGate Need = "gate"
	// NeedHooks: a script of the project refused the knowledge or the sending of the work.
	NeedHooks Need = "hooks"
	// NeedPaused: a person asked for a pause, so nothing begins until they resume the run.
	NeedPaused Need = "paused"
	// NeedStopped: a person stopped the stage, so it is theirs to run again.
	NeedStopped Need = "stopped"
	// NeedDiscussed: a person talks about a step, or did and has not said what comes of it.
	NeedDiscussed Need = "discussed"
)

// Run is one passage of a task through a route.
type Run struct {
	ID, Project, Task string
	Mode              Mode
	Status            RunStatus
	// Need says what a waiting run waits for.
	Need   Need
	Reason string
	Class  process.Class
	// Reach is the project's level when the run started. A level lowered since holds for it too.
	Reach reach.Level
	// Route, Brief and BaseCommit are pinned when the run starts.
	Route            process.Route
	Brief            string
	BaseCommit, Tree string
	// Branch is the name the run's work is sent under, chosen when the run starts; "" for a run
	// that started before Reel chose one.
	Branch string
	// Issue is the tracker's issue the run's work is sent with, written when the run starts so that a
	// repeated send gives the same commit; "" where the task's id begins with none.
	Issue string
	// Fix is a small fix: a manual run, so a person decides for it, that works in a tree of Reel's own
	// and not in the checkout.
	Fix bool
	// Release is the preparation of a release: a manual run in a tree of Reel's own, whose stages are
	// told so.
	Release bool
	// OwnTree is a run that continues another on a newer commit, or mends what holds one: it works in
	// a tree of Reel's own, whatever its mode.
	OwnTree bool
	// Previous is the superseded run this one replaced.
	Previous  string
	CreatedAt time.Time
}

// InCheckout reports whether the run works in the person's checkout. Who decides for it is its Mode.
func (r Run) InCheckout() bool { return r.Mode == Manual && !r.Fix && !r.Release && !r.OwnTree }

// Node is one logical run of a stage. Its inputs and parameters are written once.
type Node struct {
	ID, Run, Stage     string
	Inputs             []string
	Executor           executors.Executor
	InstructionVersion string
	MaxAttempts        int
	// From is the node this one grew out of, by an answer or a repeat.
	From   string
	Status NodeStatus
	// Output is the artifact the node ended with.
	Output    string
	CreatedAt time.Time
}

// Attempt is one physical execution inside a node: what was asked for, what actually ran and how
// it ended.
type Attempt struct {
	ID, Node                        string
	Number                          int
	Status                          AttemptStatus
	Requested                       executors.Executor
	Model, RuntimeVersion, TreeHash string
	Failure                         executors.Failure
	CreatedAt                       time.Time
}

// Decision is something that was chosen: by whom, from what, and why.
type Decision struct {
	Seq int64
	journal.Scope
	Kind, Question string
	Options        []string
	Choice, Reason string
	By             journal.Actor
	// Conversation and Client say where an agent decided; empty for every other actor.
	Conversation, Client string
	At                   time.Time
}

// outputOf is the last artifact of a kind among the given ones.
func outputOf(list []artifacts.Envelope, kind artifacts.Kind) (artifacts.Envelope, bool) {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Kind == kind {
			return list[i], true
		}
	}
	return artifacts.Envelope{}, false
}
