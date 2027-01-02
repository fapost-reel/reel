package nodes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/tracker"
	"github.com/fapost-reel/reel/domain/verify"
)

var (
	ErrNotFound = errors.New("not found")
	// ErrRefused reports what cannot be done in the present state: by a rule here or by the
	// store's own guard.
	ErrRefused = errors.New("refused")
	// ErrNoSlot reports that the autopilot already runs as many runs as the project or the machine
	// allows.
	ErrNoSlot = errors.New("no autopilot slot is free")
	// ErrLevelMoved reports that the level of the project is another than the one a base was chosen for.
	ErrLevelMoved  = errors.New("the level of the project was changed")
	ErrTaskExists  = errors.New("the task already exists")
	ErrFileChanged = errors.New("the file changed since it was read")
	// ErrReceiptKept: a receipt that Jig signed stands in the place of the one to be written.
	ErrReceiptKept = errors.New("nodes: the receipt of the task was signed in Jig")
	ErrInvalidTask = errors.New("invalid task")
	// ErrInvalidID reports an id a new task may not have, ErrNoGoal a brief Jig would read as one
	// that says nothing. Both are an invalid task.
	ErrInvalidID = fmt.Errorf("%w: not an id for a new task", ErrInvalidTask)
	ErrNoGoal    = fmt.Errorf("%w: the goal says nothing", ErrInvalidTask)
	// ErrTaskSaved reports what went wrong after a task's folder was made: the task exists.
	ErrTaskSaved = errors.New("the task is saved")
	// ErrUnreadable reports a file of Jig that Reel may not read, which no retry mends.
	ErrUnreadable = errors.New("cannot be read by this Reel")
)

// Store keeps the records.
//
// It may keep them as it likes and serve readers in parallel. A Write happens as a whole or not at
// all, and no two Writes see each other halfway: what one reads stays true until it ends. Events
// come back in order without gaps in what was committed. A second active attempt of a node, a
// second unfinished run of a task and a second unfinished run in one tree are refused.
// A store decides no transition, changes nothing finished and never puts 0 for missing data.
type Store interface {
	Write(context.Context, func(Tx) error) error
	Read(context.Context, func(Tx) error) error
}

// Tx is one transaction. Lists come in the order of insertion.
type Tx interface {
	// FileChanges are those of the kind of a project, of every project with "", in the order of
	// insertion. A second change of a kind under way of a project is refused.
	FileChange(id string) (FileChange, error)
	FileChanges(project string, kind ChangeKind) ([]FileChange, error)
	InsertFileChange(FileChange) error
	UpdateFileChange(FileChange) error

	// Connections are the folders being connected, in the order they were first kept. PutConnection
	// writes the one of its path, anew or over; dropping one that is not there does nothing.
	Connections() ([]Connection, error)
	PutConnection(Connection) error
	DropConnection(path string) error

	// FolderReadings are what agents proposed for folders being connected. PutFolderReading writes the one of its
	// path, anew or over; dropping one that is not there does nothing.
	FolderReadings() ([]FolderReading, error)
	PutFolderReading(FolderReading) error
	DropFolderReading(path string) error

	// FolderPlaces are what Reel made in trackers for the cards of folders, or asked for. PutFolderPlace writes the
	// one of its path, anew or over; dropping one that is not there does nothing.
	FolderPlaces() ([]FolderPlace, error)
	PutFolderPlace(FolderPlace) error
	DropFolderPlace(path string) error

	// Silence is what the key names while it does not answer, ErrNotFound else. PutSilence writes it, anew or
	// over; dropping one that is not there does nothing.
	Silence(what string) (Silence, error)
	PutSilence(Silence) error
	DropSilence(what string) error

	// Project and Projects know the connected ones alone; Disconnected are the others.
	Project(id string) (Project, error)
	Projects() ([]Project, error)
	Disconnected() ([]Project, error)
	InsertProject(Project) error
	UpdateProject(Project) error

	// Machine gives the defaults where nothing was set.
	Machine() (Machine, error)
	UpdateMachine(Machine) error

	// InsertNotice does nothing when the event already has a message on the channel. UpdateNotice
	// moves its state, never back and never a message that ended.
	InsertNotice(Notice) error
	UpdateNotice(Notice) error
	Notices(NoticeFilter) ([]Notice, error)

	Task(project, id string) (Task, error)
	InsertTask(Task) error

	Run(id string) (Run, error)
	Runs(RunFilter) ([]Run, error)
	InsertRun(Run) error
	// LastStarted places the project's newest autopilot run among all runs in the order of their
	// start, 0 when it has none: the lower, the longer ago.
	LastStarted(project string) (int64, error)
	UpdateRun(Run) error

	Node(id string) (Node, error)
	Nodes(run string) ([]Node, error)
	InsertNode(Node) error
	UpdateNode(Node) error

	Attempt(id string) (Attempt, error)
	Attempts(node string) ([]Attempt, error)
	// ActiveAttempts are those scheduled or running, of every project.
	ActiveAttempts() ([]Attempt, error)
	// UnknownAttempts are those of unknown outcome of every run that works or worked in a tree of a project.
	UnknownAttempts(project, tree string) ([]Attempt, error)
	InsertAttempt(Attempt) error
	UpdateAttempt(Attempt) error

	Artifact(id string) (artifacts.Envelope, error)
	Artifacts(project, task string) ([]artifacts.Envelope, error)
	InsertArtifact(artifacts.Envelope) error

	AppendEvent(journal.Event) error
	// Events returns those after the cursor, at most limit of them; 0 means all.
	Events(after int64, limit int) ([]journal.Event, error)
	// TaskEvents are the events of one task of a project, with and without a run, oldest first.
	TaskEvents(project, task string) ([]journal.Event, error)
	RunEvents(EventFilter) ([]journal.Event, error)
	// ProjectEvents are the events of a project that are of no task and no run, of the types named as
	// EventFilter.Types names them, oldest first.
	ProjectEvents(project string, types []string) ([]journal.Event, error)
	// ClientEvents are the events of a project that an agent of the client made, oldest first.
	ClientEvents(project, client string) ([]journal.Event, error)
	// LastEvent is the number of the newest event, 0 when there is none.
	LastEvent() (int64, error)
	AppendObservation(journal.Observation) error
	Observations(run string) ([]journal.Observation, error)
	// ProjectObservations are the observations of a project that are of no run, oldest first.
	ProjectObservations(project string) ([]journal.Observation, error)
	// AppendCheckResult adds how one check of an attempt ended; CheckResults are those of a run in the
	// order they were added. No rows means "not recorded" (a run from before, an attempt without
	// checks, one broken off before they ended) and never "all passed".
	AppendCheckResult(journal.CheckResult) error
	CheckResults(run string) ([]journal.CheckResult, error)
	AppendDecision(Decision) error
	Decisions(run string) ([]Decision, error)

	// AppendFinding adds one state of a finding; Findings are every row of a task. A row is never
	// changed. What Finding.Validate refuses is refused. Findings of the task "" are those of every
	// task of the project.
	AppendFinding(Finding) error
	Findings(project, task string) ([]Finding, error)

	// AddProposal keeps a new proposal and gives its number. Of one that exists, only the state, its
	// outcome, who settled it and when are written, once, by SettleProposal, which refuses
	// (ErrRefused) one that is not open.
	AddProposal(Proposal) (int64, error)
	Proposal(id int64) (Proposal, error)
	Proposals(ProposalFilter) ([]Proposal, error)
	SettleProposal(id int64, state ProposalState, outcome string, by journal.Actor, at time.Time) error

	Accept(run string, a Acceptance) error
	// Acceptance is Pending while nobody has decided.
	Acceptance(run string) (Acceptance, error)
}

// RunFilter selects runs; an empty field selects all.
type RunFilter struct {
	Project, Task string
	Status        RunStatus
	Reach         reach.Level
	// Unsettled leaves out every run whose last of pull.merged, pull.left and pull.again is one of the
	// first two.
	Unsettled bool
}

// EventFilter selects the newest Limit events of a run with After < seq < Before; they come oldest
// first. An empty Types selects all, an entry that ends in "." selects every type it starts. Before
// 0 and Limit 0 mean no bound.
type EventFilter struct {
	Run string
	// Every selects the events of every run instead, and leaves out those of none.
	Every         bool
	Types         []string
	After, Before int64
	Limit         int
}

// Queueing is one task of a batch that goes into the queue.
type Queueing struct {
	ID       string
	Priority int
	After    []After
	// New is what the task will be made from, nil for one that is there.
	New *NewTask
}

// After says that a task waits for another one, and why.
type After struct{ Task, Reason string }

// BriefEdit is a change of a brief: a nil field stays as it is, an empty section is emptied.
type BriefEdit struct{ Title, Goal, Scope, Acceptance, Notes *string }

// Content keeps the bytes of artifacts under their digest. Put returns once they would survive a
// crash, so it comes before the transaction that names them: bytes nobody names do no harm, a
// name without bytes would. Get refuses bytes that no longer match the digest.
type Content interface {
	Put(context.Context, []byte) (digest string, err error)
	Get(ctx context.Context, digest string) ([]byte, error)
}

// Source gives a project's process, knowledge and team settings as they are at a commit, and says
// which branch names its repository has.
//
// It may cache by commit. It must take the content from the commit alone, refuse (ErrRefused) a
// name that may come to mean another commit, say when there is no such commit (ErrNotFound),
// refuse unknown and repeated fields, and name the file and the field in an error. It must not
// read the working tree, reach the network, run hooks or filters, or lay layers over each other
// and decide which process is allowed: that is domain/process. An error about the content of a
// process wraps process.ErrInvalid. Knowledge the commit holds in a form that is not read, such as a
// link in place of a folder, wraps knowledge.ErrInvalid.
//
// Team is read from the commit alone too: a commit without the file sets nothing, a link or another
// thing than a file in its place is refused, and what cannot be read names its key and wraps
// settings.ErrInvalid. What is allowed is domain/settings'. BranchTaken reads the names of the
// repository's own branches and of those fetched from origin, nothing else; it wraps
// settings.ErrInvalid for a name git takes for no branch. BranchTips are those branches with the
// commits at their tips, under the same rules.
//
// Contains reports whether the history of a commit holds tip, asked in the repository that holds
// the commit: a tip that is not there is not in it, and what cannot be told is an error.
//
// Derived is what the profiles named in the team's settings ask a tree to be given, read from the
// commit alone: a link in place of a folder or of a profile.yaml gives nothing.
//
// Signs are the reasons to believe that the project lives in a container Reel cannot run checks in,
// "" for none, read from the commit's files; of the .env in root's folder it takes DB_HOST alone and
// keeps it nowhere.
//
// Tracker is tracker.File at the commit, found false where there is none, under the rules of Team; what
// cannot be read wraps tracker.ErrInvalid.
//
// Programs are verify.Programs of the commit: the versions of programs the project's files ask for.
type Source interface {
	Process(ctx context.Context, root, commit string) (process.Process, error)
	Knowledge(ctx context.Context, root, commit string) (knowledge.Base, error)
	Team(ctx context.Context, root, commit string) (settings.Team, error)
	BranchTaken(ctx context.Context, root, name string) (bool, error)
	BranchTips(ctx context.Context, root, name string) ([]Tip, error)
	Contains(ctx context.Context, root, commit, tip string) (bool, error)
	Tracker(ctx context.Context, root, commit string) (c tracker.Config, found bool, err error)
	Derived(ctx context.Context, root, commit string, profiles []string) (settings.Derived, error)
	Signs(ctx context.Context, root, commit string) (string, error)
	Programs(ctx context.Context, root, commit string, profiles []string) ([]verify.Asked, error)
	// Specs are the specifications of a commit; what is wrong with one is said on it.
	Specs(ctx context.Context, root, commit string) ([]jigformat.SpecFiles, error)
}

// Branches asks the forge about the branches of the repository a checkout's work goes to.
// BranchOnForge reports whether that repository has a branch of the name, or branches below it,
// whether or not one was ever fetched; account "" is the only one known. BranchTipsOnForge are
// those branches with the commits at their tips. It writes nothing.
type Branches interface {
	BranchOnForge(ctx context.Context, root, account, name string) (bool, error)
	BranchTipsOnForge(ctx context.Context, root, account, name string) ([]Tip, error)
}

// Tip is a branch and the commit at its end. Name is the branch's, without "refs/heads/"; Fetched
// says that it is what was last fetched of origin, not a branch of the repository's own.
type Tip struct {
	Name, Commit string
	Fetched      bool
	CheckedOut   bool // a working folder stands on this branch of the repository's own
}

// NewTask is what a task is created from.
type NewTask struct {
	ID, Title, Goal string
	// Class is "" for a task the first step of its run judges.
	Class process.Class
	// Depth is the task's own, "" for the person's setting.
	Depth process.Depth
	// Spec is what the brief's "Spec:" line says, "" for a task that names no specification.
	Spec string
	// Card is what was read of the task's issue for the form, kept beside the brief; nil without one.
	Card *tracker.Card
}

// TaskFiles is what a task's files said when they were read.
type TaskFiles struct {
	Brief  []byte
	Class  process.Class
	Status string
	// Domains are the areas of the project the task names.
	Domains []string
	// Depth is the task's own word on the depth of its route, "" when it has none.
	Depth process.Depth
	// Issue is the tracker's issue the task carries, "" when it names none.
	Issue string
	// StateDigest names the state file as read, for a later write.
	StateDigest string
}

// TaskInfo is a task folder as a list shows it.
type TaskInfo struct {
	ID, Title string
	Class     process.Class
	Status    string
	// Issue is the tracker's issue the task carries, "" when it names none.
	Issue string
	// NoGoal says that the brief says nothing of what the task is for.
	NoGoal bool
}

// GateRecord is what Jig's files of a task say about what stands at its gate. Texts are under
// Jig's names of the files: design.md, and spec.md and alternatives.md where they are shown.
type GateRecord struct {
	// Texts are the documents as they are shown.
	Texts map[string][]byte
	// Shown are, by file, the digests of the texts Reel showed in any run of the task: a file that
	// holds one of them is Reel's own.
	Shown map[string][]string
	// Answers are the answers of the run, oldest first.
	Answers []GateAnswer
	// Decision is the last one of the run, nil while there is none.
	Decision *GateDecision
	// StateDigest names the state file as Read gave it.
	StateDigest string
}

// GateAnswer is an answer at the gate, on the text it was given on.
type GateAnswer struct {
	At    time.Time
	Texts map[string][]byte
	Words string
}

// GateDecision is a yes or an answer to what was shown. State is "approved" or "answered",
// By is "human" or "agent".
type GateDecision struct {
	State, By string
	Texts     map[string][]byte
}

// Tasks are the task folders of a project at root and the queue they stand in.
//
// It may create a folder and change the fields it knows. It lists the folders sorted by id, leaves
// out one it cannot read and gives an empty list where there is no folder at all. It keeps everything it does not know,
// refuses to write a file that changed after it was read, and puts nothing of Reel's own into
// Jig's files.
//
// Queue may give an empty queue where there is no queue file. It must give the tasks in the order
// Jig advises them, say of each that may not be taken why, count as unfinished a dependency of
// which nothing is known, and refuse (ErrUnreadable) a queue of another version. Reading changes
// nothing. Check must say what Create of the task would refuse now, and write nothing: an id a new
// task may not have (ErrInvalidID), one that is taken (ErrTaskExists), a brief without a goal
// (ErrNoGoal), and whatever else; several of these come joined. Enqueue, ChangeQueue and Prune
// must write the queue only under Jig's revision claim, so that neither writer loses what the other
// wrote, and refuse (ErrFileChanged) a revision that is no longer the queue's. A change that is
// refused leaves the file as it was: what is not there is ErrNotFound, the rest ErrRefused. A move
// with a priority writes both or neither. Prune
// with dry writes nothing. It takes out neither the line of a task in working, those Reel has an
// unfinished run of, nor a wait on one, whatever the files say of it.
//
// SetGate brings a task's documents of the gate (spec.md, alternatives.md, design.md), gate-answers
// and the gate keys of state to what the record says, in that order, and may be repeated. It writes
// the texts as they were shown and hashes each answer and decision by its own texts. It adds no
// answer line that is there, leaves state alone without a decision, refuses (ErrFileChanged) a
// state that changed since it was read, and writes nothing at all (ErrFileChanged) over a document
// that Reel did not show.
//
// MayStart and MayStartNew say why a person may not start a manual run of a task, of one that is
// there or of one about to be made: what `jig task start` would refuse, and what a live session of
// Jig holds. They wrap ErrRefused, say what to do and write nothing. The autopilot asks neither:
// Queue says what it may take.
//
// MayFix says what they hold against a small fix, which works in a tree of Reel's own: the epic of a
// task's specification alone.
//
// IssuePattern is the project's task.issue_pattern as `jig task new` in the checkout reads it, the
// zero value where none is set, and an error where it cannot be read. Create writes the issue the
// pattern reads off the id, none where it cannot be read, and Check refuses what Jig refuses of the
// "Issue:" line of the task's specification.
type Tasks interface {
	IssuePattern(root string) (jigformat.IssuePattern, error)
	Check(root string, task NewTask) error
	Create(root string, task NewTask) error
	Read(root, id string) (TaskFiles, error)
	List(root string) ([]TaskInfo, error)
	// SetClass writes a task's class as `jig task set <id> class` does, a lower one with its reason,
	// in one replacement of the file, and refuses (ErrFileChanged) a file that changed since it was
	// read.
	SetClass(root, id string, class process.Class, reason, expectedDigest string) error
	// Close marks a task whose change was merged as consolidated, as `jig task set <id> status
	// consolidated` does after the knowledge decision: one replacement of the state file that keeps
	// every other line. Closing a closed task writes nothing. It refuses a task a person
	// has to close (ErrRefused) and says when the task is not there (ErrNotFound); any other error says
	// to try again.
	Close(root, id string) error
	// Ready marks an active task ready, as Jig does for work that is proven, and Reopen takes a ready one
	// back to active: each in one replacement of the state file that keeps every other line, and nothing
	// is written for a task that is so already. Ready refuses (ErrRefused) what Close refuses and any
	// status but active, Reopen any status but ready. ErrNotFound and the rest are as for Close.
	Ready(root, id string) error
	Reopen(root, id string) error
	Queue(root string) (Queue, error)
	// Standing is what Jig's files say of each task a roadmap may name.
	Standing(root string) (map[string]TaskStanding, error)
	// Enqueue files a task in the queue at a priority, 0 to 5 or NoPriority.
	Enqueue(root, id string, priority int) error
	// CheckAll says what EnqueueAll of the batch would refuse, tasks that are not made yet among it, and
	// writes nothing. EnqueueAll writes every line of the batch in one change of the queue, or none:
	// each task at its priority, with what it waits for. A task waits only for one of the batch or one
	// that is queued.
	CheckAll(root string, batch []Queueing) error
	EnqueueAll(root string, batch []Queueing) error
	// SetNotesThrough writes notes_through into the task's state, as "jig task set" does: the commit
	// a release's notes describe the default branch up to. The same value again writes nothing.
	SetNotesThrough(root, id, commit string) error
	// Unstarted refuses (ErrRefused) a task that Jig has started, holds or does not call active.
	Unstarted(root, id string) error
	// Abandon gives up a release's task as "jig task abandon" does, with the reason. One that is
	// abandoned already is left as it is; ErrRefused where it is under way or not for Reel to give up.
	Abandon(root, id, reason string) error
	// MayAbandon is what Abandon would refuse, asked before anything else is changed for it.
	MayAbandon(root, id string) error
	// EditBrief changes the title and sections of task.md and keeps the rest of it, and gives the file
	// as it was and as it is now. It refuses (ErrFileChanged) a file whose digest is not the expected
	// one, and what Unstarted refuses. ReplaceBrief puts content in place of a brief with that digest.
	EditBrief(root, id string, edit BriefEdit, expected string) (before, after []byte, err error)
	ReplaceBrief(root, id string, content []byte, expected string) error
	// LinkSpec links a task that is there to a specification; spec is what the line says.
	//
	//	MAY:      add one "Spec:" line under the title of task.md.
	//	MUST:     keep every other byte; write nothing when the same line is there.
	//	MUST NOT: touch a task Jig started or holds, or a file whose digest is not expected
	//	          (ErrFileChanged); replace another Spec: line; move the task to another level of the
	//	          queue; link a task whose id lacks the issue the specification's items share.
	//
	// A run reads its brief once, and Jig reads the line.
	LinkSpec(root, id, spec, expected string) error
	MayStart(root, id string) error
	MayStartNew(root string, task NewTask) error
	// MayStartAside is MayStart of a run in a tree of Reel's own, which nothing in the checkout holds.
	MayStartAside(root, id string) error
	MayFix(root string, task NewTask) error
	ChangeQueue(root string, change QueueChange) error
	Prune(root string, dry bool, revision *int64, working []string) (Pruned, error)
	SetGate(root, id string, gate GateRecord) error

	// WriteReview mirrors the findings into the task's ledger, as jigformat.MergeLedger does, and with
	// a receipt signs the task's, the receipt first: its Findings is taken from the folder, not from
	// the argument, and its Design from the approved text where the receipt has one, else from the
	// folder. A file is replaced only while it holds what was read
	// (ErrFileChanged after three tries), no task folder is made (ErrNotFound), and nothing to write
	// leaves the bytes as they are. It returns the findings edited through Jig, which it left, and
	// ErrReceiptKept, with all else written, when the receipt left there is not of this reading.
	WriteReview(root, id string, findings []jigformat.LedgerFinding, receipt *jigformat.Receipt) (kept []string, err error)
	// LastFinding is the highest number the task's ledger holds, 0 without one. Ledgers are the rows
	// of every task's ledger; a folder that cannot be read is left out.
	LastFinding(root, id string) (int, error)
	Ledgers(root string) (map[string][]jigformat.LedgerRow, error)
}

// Reading is what a review of a change read, as Jig's receipt pins it.
type Reading struct {
	// Tree is the change's own tree, without the knowledge and the specifications, and Diff the hash
	// of what it changed of the base.
	Tree, Diff string
	// Files are the paths of that difference, Objects what each holds now, "" for a removed one.
	Files   []string
	Objects map[string]string
	// Gone are the knowledge documents the change removed, and Edited the new content of those it
	// edited.
	Gone   []string
	Edited map[string][]byte
}

// ChangeReader reads a change from its patch.
type ChangeReader interface {
	Reading(ctx context.Context, root, base, tree, patch string) (Reading, error)
}

// KnowledgeKeeper reads and writes the knowledge of what a stage left, in a repository of Reel's own.
//
// An implementation MAY refuse, with a reason, a patch or a tree it cannot put together. It MUST take
// the change and the knowledge from their patches alone and leave nothing behind, give judge the tree
// that would be sent and the files outside the knowledge changed or removed after the change, give a
// patch from the base that gives its tree, and give back what it was given when there are no edits,
// and judge's error as it is. In the run's tree it MUST write the edited documents alone, none where one differs,
// only over the bytes that were judged, through no link and with no git. It MUST NOT write anything
// else in the project or a node's tree, or decide what may be written.
type KnowledgeKeeper interface {
	// Left is the knowledge and the tree as the change left them.
	Left(ctx context.Context, root string, change artifacts.ChangeContent) (knowledge.Base, error)
	// Settle returns written with the edits judge asks for in its tree and patch, and writes them
	// into the run's tree; inTree is false when a file there was not the judged one.
	Settle(ctx context.Context, root, tree string, change, written artifacts.ChangeContent,
		judge func(after knowledge.Base, outside []string) (knowledge.Edits, error)) (finished artifacts.ChangeContent, inTree bool, err error)
	// LeaveOut returns written without what it did to the documents: each is as the base has it, in its
	// tree and patch and then in the run's tree. The report stays as it is.
	// It refuses with ErrRefused, and writes nothing, a document that is none of the knowledge, one that
	// written did not change or change did, and one whose file in the run's tree is not what written
	// left; and it gives back judge's error on what remains as it is. Called again after it was cut off
	// it finishes what it began.
	LeaveOut(ctx context.Context, root, tree string, change, written artifacts.ChangeContent, documents []string,
		judge func(after knowledge.Base) error) (finished artifacts.ChangeContent, err error)
}
