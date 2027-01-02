package nodes

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// Engine carries out every change of a run. Its fields are all required.
type Engine struct {
	// Version is which Reel this is; every event carries it.
	Version string
	Store   Store
	Content Content
	Tasks   Tasks
	Source  Source
	Now     func() time.Time
	// Forge says which branch names are taken on the forge; nil asks nothing of it.
	Forge Branches
	// Reader reads what a review read; nil signs no receipt.
	Reader ChangeReader
	// Files reads what a release's report is held to; nil refuses every one.
	Files Files
	// Branch is the commit the forge gives as the default branch of the checkout at root in this very
	// call; nil sends no release.
	Branch func(ctx context.Context, root, account string) (string, error)
	// Keeper judges the knowledge a stage wrote; nil judges nothing.
	Keeper KnowledgeKeeper
	// Talking says whether a conversation about the run is alive in this process; nil is "none".
	// It is true only once TalkStarted returned, and it is asked inside a transaction, so it must
	// not read the store.
	Talking func(run string) bool
	// Way is the way in to all work that begins, see Enter. nil is one of the engine's own.
	Way *WorkGate
	// MayAdd and MayDrive say why the Reel of the other line on this Mac keeps the repository in a
	// folder from this one, with Elsewhere: at adding it, and at the autopilot's work on it. nil is no
	// other line. They are asked outside any transaction: they may wait for another program.
	MayAdd, MayDrive func(ctx context.Context, path string) error

	// stuck are the ready runs that cannot go on, see Stuck.
	stuck map[string]StuckWhy
}

func newID() string { return uuid.NewV7().String() }

// change is one transaction that writes each of its moves into the journal.
type change struct {
	Tx
	now     time.Time
	by      journal.Actor
	version string
	// ctx and content are for the few moves that read what a document said. Contents never change.
	ctx     context.Context
	content Content
	// repeats is what a repair is told repeated itself.
	repeats []string
	// unreadKnowledge is what a change sent back is told to check itself against.
	unreadKnowledge []string
	// gated are the runs whose task files are brought to their gate once this is committed.
	gated []string
	// moved are the runs whose findings or nodes this transaction moved.
	moved map[string]bool
	// way is asked before a run begins to run, and ran are the runs that ran before this
	// transaction moved them, see gatekeeper.go.
	way *WorkGate
	ran map[string]bool
	// taken is the highest number the task's ledger holds, which a new finding goes above.
	taken int
	// resets is when the provider said the limit of the attempt that ended is lifted.
	resets time.Time
}

// touch notes that the review files of a run's task may be behind once the transaction is in.
func (c *change) touch(run string) {
	if c.moved == nil {
		c.moved = map[string]bool{}
	}
	c.moved[run] = true
}

// AppendEvent is the one way an event is written, so that each says which Reel wrote it, and an
// agent's in which conversation.
func (c *change) AppendEvent(ev journal.Event) error {
	// Every move of a project is written here, so none is made in one that was disconnected, whatever
	// it began with: a run, a change, a page left open.
	if ev.Project != "" {
		if _, err := c.Project(ev.Project); err != nil {
			return err
		}
	}
	ev.Version = c.version
	if ev.Actor == journal.Agent {
		who := whoOf(c.ctx)
		ev.Conversation, ev.Client = who.Conversation, who.Client
	}
	return c.Tx.AppendEvent(ev)
}

func (e *Engine) write(ctx context.Context, by journal.Actor, fn func(*change) error) error {
	if e.Version == "" {
		return fmt.Errorf("%w: the engine has no version to write into the journal", ErrRefused)
	}
	// Every method a person calls names them; only that name gives way to whoever acts for them.
	if who := whoOf(ctx); by == journal.Person && who.Actor != "" {
		by = who.Actor
	}
	var gated []string
	var moved map[string]bool
	err := e.Store.Write(ctx, func(tx Tx) error {
		c := &change{Tx: tx, now: e.Now().UTC(), by: by, version: e.Version, ctx: ctx, content: e.Content, way: e.way()}
		err := fn(c)
		gated, moved = c.gated, c.moved
		return err
	})
	if err != nil {
		return err
	}
	slices.Sort(gated)
	var unwritten error
	for _, run := range slices.Compact(gated) {
		// What was decided stands, also when the page that asked for it is gone.
		unwritten = errors.Join(unwritten, e.writeGate(context.WithoutCancel(ctx), run))
	}
	// Here, after every transaction, so that no way of moving a run leaves the task's files behind,
	// and after the gate, whose design.md a receipt pins. A gate that was not written holds none back.
	for _, run := range slices.Sorted(maps.Keys(moved)) {
		// The move is in, so a request that has ended since does not keep it from the files.
		e.writeReview(context.WithoutCancel(ctx), run, false)
	}
	return unwritten
}

func (c *change) event(scope journal.Scope, kind, reason string) error {
	return c.AppendEvent(journal.Event{Scope: scope, Type: kind, Actor: c.by, Reason: reason, OccurredAt: c.now, RecordedAt: c.now})
}

func runScope(r *Run) journal.Scope {
	return journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}
}

func nodeScope(r *Run, n *Node) journal.Scope {
	s := runScope(r)
	s.Node = n.ID
	return s
}

func attemptScope(r *Run, n *Node, a *Attempt) journal.Scope {
	s := nodeScope(r, n)
	s.Attempt = a.ID
	return s
}

func (c *change) moveRun(r *Run, to RunStatus, reason string) error {
	if !r.Status.may(to) {
		return fmt.Errorf("%w: a run cannot go from %s to %s", ErrRefused, r.Status, to)
	}
	r.Status, r.Reason = to, reason
	if to != RunWaiting {
		r.Need = NeedNothing
	}
	if err := c.UpdateRun(*r); err != nil {
		return err
	}
	return c.event(runScope(r), "run."+string(to), reason)
}

func (c *change) moveNode(r *Run, n *Node, to NodeStatus, reason string) error {
	if !n.Status.may(to) {
		return fmt.Errorf("%w: a node cannot go from %s to %s", ErrRefused, n.Status, to)
	}
	n.Status = to
	if err := c.UpdateNode(*n); err != nil {
		return err
	}
	return c.event(nodeScope(r, n), "node."+string(to), reason)
}

func (c *change) moveAttempt(r *Run, n *Node, a *Attempt, to AttemptStatus, reason string) error {
	if !a.Status.may(to) {
		return fmt.Errorf("%w: an attempt cannot go from %s to %s", ErrRefused, a.Status, to)
	}
	a.Status = to
	if err := c.UpdateAttempt(*a); err != nil {
		return err
	}
	return c.event(attemptScope(r, n, a), "attempt."+string(to), reason)
}

func (c *change) decide(d Decision) error {
	d.By, d.At = c.by, c.now
	if d.By == journal.Agent {
		who := whoOf(c.ctx)
		d.Conversation, d.Client = who.Conversation, who.Client
	}
	if err := c.AppendDecision(d); err != nil {
		return err
	}
	return c.event(d.Scope, "decision."+d.Kind, d.Choice)
}

// publish writes the envelope of an artifact whose content is already kept.
func (c *change) publish(scope journal.Scope, kind artifacts.Kind, producer artifacts.Producer, inputs []string, digest string, size int) (string, error) {
	// A name of a content that names none would be published for good.
	if !artifacts.IsDigest(digest) {
		return "", fmt.Errorf("%w: the %s has no digest", ErrRefused, kind)
	}
	a := artifacts.Envelope{
		ID: newID(), Project: scope.Project, Task: scope.Task, Kind: kind, SchemaVersion: artifacts.SchemaVersion,
		Producer: producer, Inputs: inputs, Digest: digest, Size: int64(size), CreatedAt: c.now,
	}
	if err := c.InsertArtifact(a); err != nil {
		return "", err
	}
	return a.ID, c.event(scope, "artifact.published", string(kind))
}

func (c *change) newNode(r *Run, stage process.Stage, inputs []string, from string) error {
	// The one guard of a gated route: every way to a change makes its node here.
	if r.Route.Gated() && stage.Output == artifacts.Change {
		yes, err := c.approved(r)
		if err != nil {
			return err
		}
		if !yes {
			return fmt.Errorf("%w: nobody said yes to the design as it is now, so the stage %s does not start", ErrRefused, stage.Name)
		}
	}
	inputs, err := c.agreed(r, stage, inputs)
	if err != nil {
		return err
	}
	if r.Route.HasReReview() {
		if inputs, err = c.inform(r, stage, inputs); err != nil {
			return err
		}
	}
	if r.Release {
		if inputs, err = c.releaseInput(r, inputs); err != nil {
			return err
		}
	}
	n := Node{
		ID: newID(), Run: r.ID, Stage: stage.Name, Inputs: inputs, Executor: stage.Executor,
		InstructionVersion: stage.InstructionVersion, MaxAttempts: stage.MaxAttempts, From: from,
		Status: NodePending, CreatedAt: c.now,
	}
	if err := c.InsertNode(n); err != nil {
		return err
	}
	c.touch(r.ID)
	return c.event(nodeScope(r, &n), "node.created", stage.Name)
}

// lastNode is the node a run is at.
func (c *change) lastNode(run string) (Node, error) {
	list, err := c.Nodes(run)
	if err != nil {
		return Node{}, err
	}
	if len(list) == 0 {
		return Node{}, fmt.Errorf("%w: the run %s has no node", ErrNotFound, run)
	}
	return list[len(list)-1], nil
}

// AddProject registers a repository, or connects again the one that was disconnected. Its autopilot is off.
func (e *Engine) AddProject(ctx context.Context, path string) (Project, error) {
	if !filepath.IsAbs(path) {
		return Project{}, fmt.Errorf("%w: the project path %q is not absolute", ErrRefused, path)
	}
	p := Project{ID: newID(), Path: filepath.Clean(path), Autopilot: Off, Reach: reach.Default,
		Parallel: settings.DefaultParallel, ChecksWait: settings.DefaultChecksWait, Depth: process.Full, Access: Closed,
		Conversations: OneConversation}
	if err := notTaken(ctx, e.MayAdd, p.Path); err != nil {
		return Project{}, err
	}
	err := e.write(ctx, journal.Person, func(c *change) error {
		// A folder that was being connected is a project now, and takes the account chosen for it.
		kept, there, err := connection(c, p.Path)
		if err != nil {
			return err
		}
		if there {
			if err := c.DropConnection(kept.Path); err != nil {
				return err
			}
		}
		if err := dropReading(c, p.Path); err != nil {
			return err
		}
		known, back, err := c.connect(p.Path, kept.Account, kept.Trust)
		if err != nil || back {
			p = known
			return err
		}
		p.Account, p.Trust = kept.Account, kept.Trust
		if err := c.InsertProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, "project.added", p.Path)
	})
	return p, err
}

// SetAutopilot moves a project's switch. Runs that have started keep their own mode.
func (e *Engine) SetAutopilot(ctx context.Context, project string, to Switch) error {
	if to != Off && to != Stops && to != Free {
		return fmt.Errorf("%w: the autopilot switch has no position %q", ErrRefused, to)
	}
	if to != Off {
		p, err := e.project(ctx, project)
		if err != nil {
			return err
		}
		if err := p.Trust.Allows(); err != nil {
			return err
		}
		if err := e.Drivable(ctx, p.Path); err != nil {
			return err
		}
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		if p.Autopilot == to {
			return nil
		}
		// Asked again here: a no may have come since.
		if to != Off {
			if err := p.Trust.Allows(); err != nil {
				return err
			}
		}
		p.Autopilot = to
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, autopilotSwitched, string(to))
	})
}

// ResumeAutopilot is a person's word to try now: it lifts a suspension and ends the wait of the runs
// that wait for the provider.
func (e *Engine) ResumeAutopilot(ctx context.Context, project string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		if p.Suspended == "" && p.Failures == 0 {
			if until, _, err := Postponed(c, project); err != nil || until.IsZero() {
				return err
			}
		}
		p.Suspended, p.Failures = "", 0
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, resumedEvent, "")
	})
}

// SetAccount chooses the forge login a project's work is sent as. Only a person does; "" takes the
// choice back.
func (e *Engine) SetAccount(ctx context.Context, project, login string) error {
	if strings.ContainsFunc(login, unicode.IsSpace) || strings.ContainsFunc(login, unicode.IsControl) {
		return fmt.Errorf("%w: %q is not a login", ErrRefused, login)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Account == login {
			return err
		}
		p.Account = login
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, "project.account", login)
	})
}

// SetReach moves how far Reel takes the work of a project's runs. Only a person does. The level
// says how far and not who is asked, which the mode of a run says. A run that has started goes no
// further than it was, and no further than the new level.
func (e *Engine) SetReach(ctx context.Context, project string, level reach.Level) error {
	if !level.Valid() {
		return fmt.Errorf("%w: %q is no level Reel knows", ErrRefused, level)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Reach == level {
			return err
		}
		p.Reach = level
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, reachChanged, string(level))
	})
}

// CheckTask says why the task cannot be created now, and writes nothing. Several reasons come
// joined.
func (e *Engine) CheckTask(ctx context.Context, project string, task NewTask) error {
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	refused := []error{e.Tasks.Check(p.Path, task)}
	// Reel keeps the runs of a task whose folder is gone, and the autopilot would not take its id
	// again. A disk that tells no letter case apart would give "A" the folder of "a".
	err = e.Store.Read(ctx, func(tx Tx) error {
		_, err := tx.Task(project, task.ID)
		if !errors.Is(err, ErrNotFound) {
			if err == nil {
				refused = append(refused, fmt.Errorf("%w: %s", ErrTaskExists, task.ID))
			}
			return err
		}
		runs, err := tx.Runs(RunFilter{Project: project})
		if slices.ContainsFunc(runs, func(r Run) bool { return strings.EqualFold(r.Task, task.ID) }) {
			refused = append(refused, fmt.Errorf("%w: %s", ErrTaskExists, task.ID))
		}
		return err
	})
	if err != nil {
		return err
	}
	// No key goes into a file, and the refusal names its kind only.
	text := strings.Join([]string{task.ID, task.Title, task.Goal}, "\n")
	if kinds := artifacts.FindSecrets([]byte(text)); len(kinds) > 0 {
		refused = append(refused, fmt.Errorf("%w: the task holds what looks like a secret (%s): take it out, then try again",
			ErrRefused, strings.Join(kinds, ", ")))
	}
	return errors.Join(refused...)
}

// FileTask creates a task and files it in the queue at a priority, 0 to 5. A person does. What
// fails once the task is made is ErrTaskSaved.
func (e *Engine) FileTask(ctx context.Context, project string, task NewTask, priority int) error {
	if priority < 0 || priority > 5 {
		return fmt.Errorf("%w: a priority is 0 to 5, not %d", ErrRefused, priority)
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	// As Jig files it: an urgent fix goes first.
	if task.Depth == process.Hotfix {
		priority = 0
	}
	// A queue that cannot be read takes nothing, and a task made and not filed would be forgotten.
	if _, err := e.Tasks.Queue(p.Path); err != nil {
		return fmt.Errorf("the queue cannot be read: %w", err)
	}
	if err := e.CreateTask(ctx, project, task); err != nil {
		return err
	}
	if err := e.Enqueue(ctx, project, task.ID, priority); err != nil {
		return fmt.Errorf("%w: %w", ErrTaskSaved, err)
	}
	return nil
}

// CreateTask creates a task folder and Reel's record of it, and keeps the card of its issue beside
// the brief. An error after the folder is made is ErrTaskSaved.
func (e *Engine) CreateTask(ctx context.Context, project string, task NewTask) error {
	if err := e.CheckTask(ctx, project, task); err != nil {
		return err
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	// The content goes first: a disk that fails then leaves no folder. A card with a key is not
	// kept, which the reading has told the person.
	var card []byte
	digest := ""
	if task.Card != nil {
		if card = task.Card.Encode(); len(artifacts.FindSecrets(card)) > 0 {
			card = nil
		} else if digest, err = e.Content.Put(ctx, card); err != nil {
			return err
		}
	}
	if err := e.Tasks.Create(p.Path, task); err != nil {
		return err
	}
	writer := journal.Person
	// The brief an agent filed is not a person's.
	if byAgent(ctx) {
		writer = journal.Agent
	}
	if _, _, err := e.syncTask(ctx, project, task.ID, writer); err != nil {
		return fmt.Errorf("%w: %w", ErrTaskSaved, err)
	}
	if card == nil {
		return nil
	}
	err = e.write(ctx, journal.Reel, func(c *change) error {
		scope := journal.Scope{Project: project, Task: task.ID}
		_, err := c.publish(scope, artifacts.Issue, artifacts.Producer{Actor: journal.Reel}, nil, digest, len(card))
		return err
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTaskSaved, err)
	}
	return nil
}

func (e *Engine) project(ctx context.Context, id string) (p Project, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		p, err = tx.Project(id)
		return err
	})
	return p, err
}

// SyncTask reads a task's files and records what Reel does not know yet: the task itself, and a
// new version of its brief when the text differs from the last one. A change from outside is kept
// as a version of its own with a warning; a run that has started stays on the version it pinned.
// It returns the files and the id of the current brief.
func (e *Engine) SyncTask(ctx context.Context, project, task string) (TaskFiles, string, error) {
	return e.syncTask(ctx, project, task, journal.Person)
}

// syncTask is SyncTask for a brief Reel sees for the first time and whose writer is known. Who reads
// a brief first says nothing of who wrote it: only CreateTask, which writes one, names another.
func (e *Engine) syncTask(ctx context.Context, project, task string, writer journal.Actor) (TaskFiles, string, error) {
	var files TaskFiles
	p, err := e.project(ctx, project)
	if err != nil {
		return files, "", err
	}
	if files, err = e.Tasks.Read(p.Path, task); err != nil {
		return files, "", err
	}
	if err := artifacts.Check(artifacts.Brief, files.Brief); err != nil {
		return files, "", err
	}
	digest, err := e.Content.Put(ctx, files.Brief)
	if err != nil {
		return files, "", err
	}
	brief := ""
	err = e.write(ctx, journal.Reel, func(c *change) error {
		scope := journal.Scope{Project: project, Task: task}
		if _, err := c.Task(project, task); errors.Is(err, ErrNotFound) {
			if err := c.InsertTask(Task{Project: project, ID: task, CreatedAt: c.now}); err != nil {
				return err
			}
			if err := c.event(scope, "task.added", ""); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		list, err := c.Artifacts(project, task)
		if err != nil {
			return err
		}
		last, known := outputOf(list, artifacts.Brief)
		if known && last.Digest == digest {
			brief = last.ID
			return nil
		}
		producer, inputs := artifacts.Producer{Actor: writer}, []string(nil)
		if known {
			producer.Actor, inputs = journal.ExternalEdit, []string{last.ID}
			warning := journal.Event{Scope: scope, Type: "brief.changed_outside", Actor: journal.ExternalEdit, OccurredAt: c.now, RecordedAt: c.now,
				Reason: "task.md was edited outside Reel; runs that have started keep their version"}
			if err := c.AppendEvent(warning); err != nil {
				return err
			}
		}
		brief, err = c.publish(scope, artifacts.Brief, producer, inputs, digest, len(files.Brief))
		return err
	})
	return files, brief, err
}

// Begun is what was found out before the start of a run.
type Begun struct {
	// Level, when set, is the level of the project the base was chosen for: under another one the start
	// is refused.
	Level reach.Level
	// Seen is how the autopilot went when it was shown to whoever pressed "Run now" (Project.Goes).
	Seen string
	// Programs says which version of a program the project asks for and the sandbox does not find, ""
	// for none. The journal has it from the run's first event on.
	Programs string
}

// otherPrograms is the event that holds Begun.Programs.
const otherPrograms = "run.programs"

// StartManual starts a run of any task in the project's main checkout. It takes no slot.
func (e *Engine) StartManual(ctx context.Context, project, task, baseCommit string, begun ...Begun) (Run, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return Run{}, err
	}
	return e.start(ctx, project, task, baseCommit, p.Path, begun, nil, func(*change, Project) (Mode, error) { return Manual, nil })
}

// StartAutopilot starts the run the autopilot takes a task into, in a tree of its own, when the
// project and the machine have a place for it.
func (e *Engine) StartAutopilot(ctx context.Context, project, task, baseCommit, tree string, begun ...Begun) (Run, error) {
	if e.MayDrive != nil {
		p, err := e.project(ctx, project)
		if err != nil {
			return Run{}, err
		}
		if err := e.Drivable(ctx, p.Path); err != nil {
			return Run{}, err
		}
	}
	return e.start(ctx, project, task, baseCommit, tree, begun, nil, func(c *change, p Project) (Mode, error) {
		mode := Mode(p.Autopilot)
		due := false
		if p.Suspended != "" {
			var err error
			if due, err = TryDue(c, p, c.now); err != nil {
				return "", err
			}
		}
		switch {
		case p.Autopilot == Off:
			return "", fmt.Errorf("%w: the autopilot of the project is off", ErrRefused)
		case p.Suspended != "" && !due:
			return "", fmt.Errorf("%w: the autopilot is suspended: %s", ErrRefused, p.Suspended)
		case !filepath.IsAbs(tree) || filepath.Clean(tree) == p.Path:
			return "", fmt.Errorf("%w: an autopilot run needs a tree of its own", ErrRefused)
		case len(begun) > 0 && begun[0].Level != "" && p.Reach != begun[0].Level:
			return "", ErrLevelMoved
		}
		ready, err := c.Runs(RunFilter{Project: project, Status: RunReady})
		if err != nil {
			return "", err
		}
		if e.GoesFirst(p, ready) {
			return "", fmt.Errorf("%w: a run that is ready goes before a new task", ErrRefused)
		}
		runs, err := c.Runs(RunFilter{Project: project, Task: task})
		if err != nil {
			return "", err
		}
		returned, err := c.returned(runs)
		if err != nil {
			return "", err
		}
		if !MayTake(runs, returned) {
			return "", fmt.Errorf("%w: the autopilot does not take %s again by itself", ErrRefused, task)
		}
		room, err := e.roomForNew(c, project)
		if err == nil && !room {
			err = ErrNoSlot
		}
		if err == nil && due {
			err = c.tryStart(p, task)
		}
		return mode, err
	})
}

// TaskRoute is the route a run of the task would follow in proc, or why none can start on one.
// depth is the person's setting. A start asks it, and whoever says beforehand what would hold one.
func TaskRoute(proc process.Process, files TaskFiles, depth process.Depth, task string) (process.Route, error) {
	route, ok := proc.Route(files.Class, process.DepthFor(files.Depth, depth, files.Class))
	if !ok {
		return route, fmt.Errorf("%w: there is no route for the class %q of %s", ErrRefused, files.Class, task)
	}
	return route, runnable(route)
}

// runnable refuses a route no run starts along.
func runnable(route process.Route) error {
	if err := route.Validate(); err != nil {
		return err
	}
	if err := route.Startable(); err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return nil
}

// start writes a run and its first node. own, when given, is what was chosen for a run in a tree of
// Reel's own before anything was made: the run is marked as what its kind says, and nothing of the
// forge is asked here.
func (e *Engine) start(ctx context.Context, project, task, baseCommit, tree string, begun []Begun, own *Prepared, admit func(*change, Project) (Mode, error)) (Run, error) {
	files, brief, err := e.SyncTask(ctx, project, task)
	if err != nil {
		return Run{}, err
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return Run{}, err
	}
	proc, err := e.Source.Process(ctx, p.Path, baseCommit)
	if errors.Is(err, process.ErrInvalid) {
		return Run{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	if err != nil {
		return Run{}, err
	}
	var told []byte
	var previous, asked string
	if own != nil {
		told, previous, asked = own.release, own.previous, own.asked
	}
	var route process.Route
	class := files.Class
	// A release has one route, whatever the task says of its class and depth.
	if told != nil {
		route = proc.Release
		if previous != "" && asked == "" {
			route = proc.ReleaseAgain
		}
		if len(route.Stages) == 0 {
			return Run{}, fmt.Errorf("%w: a release cannot be run with the process of this project: %s", ErrRefused, proc.ReleaseWhy)
		}
		class, err = route.Class, runnable(route)
	} else {
		route, err = TaskRoute(proc, files, p.Depth, task)
	}
	if err != nil {
		return Run{}, err
	}
	if err := e.keepInstructions(ctx, proc, route); errors.Is(err, process.ErrInvalid) {
		return Run{}, fmt.Errorf("%w: %w", ErrRefused, err)
	} else if err != nil {
		return Run{}, err
	}
	var id string
	var branches names
	if own != nil {
		id, branches = own.id, own.names
	} else if id, branches, err = e.naming(ctx, p, proc, files.Class, task, baseCommit); err != nil {
		return Run{}, err
	}
	var input string
	if told != nil {
		if input, err = e.Content.Put(ctx, told); err != nil {
			return Run{}, err
		}
	}
	var run Run
	by := journal.Person
	err = e.write(ctx, by, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		mode, err := admit(c, p)
		if err != nil {
			return err
		}
		// Who pressed "Run now" started the run.
		if mode.Autopilot() && (own == nil || own.kind != kindNow) {
			c.by = journal.Autopilot
		}
		branch, err := c.branch(branches, project, task)
		if err != nil {
			return err
		}
		run = Run{
			Reach: p.Reach, Branch: branch, Issue: issueOf(task, files.Issue),
			ID: id, Project: project, Task: task, Mode: mode, Status: RunRunning, Class: class,
			Route: route, Brief: brief, BaseCommit: baseCommit, Tree: filepath.Clean(tree), Fix: own != nil && own.kind == kindFix, OwnTree: own != nil && (own.kind == kindBreakage || own.kind == kindCopy), Release: told != nil, Previous: previous, CreatedAt: c.now,
		}
		if previous != "" {
			// A run is not replaced under a conversation or a draft that waits.
			if err := e.classFree(c, previous); err != nil {
				return err
			}
			if err := c.replaceRelease(previous, asked, project, task); err != nil {
				return err
			}
		}
		if err := c.InsertRun(run); err != nil {
			return err
		}
		if err := c.event(runScope(&run), "run.started", string(mode)); err != nil {
			return err
		}
		for _, b := range begun {
			if b.Programs == "" {
				continue
			}
			if err := c.event(runScope(&run), otherPrograms, b.Programs); err != nil {
				return err
			}
		}
		inputs := []string{brief}
		if told != nil {
			id, err := c.publish(runScope(&run), artifacts.Release, artifacts.Producer{Actor: journal.Reel}, nil, input, len(told))
			if err != nil {
				return err
			}
			inputs = append(inputs, id)
		}
		return c.newNode(&run, route.Stages[0], inputs, "")
	})
	return run, err
}

// naming chooses the id of a new run of the task and the branch names it may be given.
func (e *Engine) naming(ctx context.Context, p Project, proc process.Process, class process.Class, task, base string) (string, names, error) {
	id := newID()
	// Beyond the level Commit the forge is asked before anything is spent, so it is asked here too: a
	// branch nobody fetched would refuse the push at the end.
	var forge *Project
	// Without a class any of the routes may be the one that sends.
	if proc.Ships(class) {
		if level, _ := reach.Effective(p.Reach, p.Reach); level != reach.Commit {
			forge = &p
		}
	}
	branches, err := e.namesFor(ctx, p.Path, base, task, id, forge)
	if err != nil {
		return "", names{}, refusedSettings(err)
	}
	return id, branches, nil
}

// Enqueue files a task in the project's queue at a priority, 0 to 5 or NoPriority. A person does.
func (e *Engine) Enqueue(ctx context.Context, project, task string, priority int) error {
	if priority < NoPriority || priority > 5 {
		return fmt.Errorf("%w: a priority is 0 to 5, not %d", ErrRefused, priority)
	}
	if _, _, err := e.SyncTask(ctx, project, task); err != nil {
		return err
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return err
	}
	if err := e.Tasks.Enqueue(p.Path, task, priority); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		return c.event(journal.Scope{Project: project, Task: task}, taskQueued, strconv.Itoa(priority))
	})
}

// SuspendAutopilot stops an autopilot that is on from taking tasks, for a reason that the next task would meet too.
// One that is suspended already is told so only where this was its try: the reason is then the new one.
func (e *Engine) SuspendAutopilot(ctx context.Context, project, reason string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Autopilot == Off {
			return err
		}
		if p.Suspended == "" {
			return c.suspend(project, reason)
		}
		due, err := TryDue(c, p, c.now)
		if err != nil || !due {
			return err
		}
		p.Suspended = reason
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, triedEvent, reason)
	})
}

// Activate gives a ready run of a project a free slot: the one named, or else the oldest. It
// reports false when there is no such run.
func (e *Engine) Activate(ctx context.Context, project string, which ...string) (run Run, ok bool, err error) {
	err = e.write(ctx, journal.Autopilot, func(c *change) error {
		ready, err := c.Runs(RunFilter{Project: project, Status: RunReady})
		if len(which) > 0 {
			ready = slices.DeleteFunc(ready, func(r Run) bool { return r.ID != which[0] })
		}
		if err != nil || len(ready) == 0 {
			return err
		}
		if err := c.takeSlot(project); err != nil {
			return err
		}
		run, ok = ready[0], true
		return c.moveRun(&run, RunRunning, "")
	})
	return run, ok && err == nil, err
}

// CancelRequested reports whether a person asked to cancel a run. Whoever runs its attempt stops
// it then.
func (e *Engine) CancelRequested(ctx context.Context, run string) (requested bool, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		_, requested, err = (&change{Tx: tx}).cancelRequest(run)
		return err
	})
	return requested, err
}

// The two ways a manual run leaves the main checkout.
const (
	CheckoutRestored = "checkout.restored"
	CheckoutLeft     = "checkout.left"
)

// Checkout records how the main checkout was left after a manual run: restored, when nothing of
// the run is in it, or left, with the reason and what differs. The first word stands.
func (e *Engine) Checkout(ctx context.Context, run string, restored bool, reason string) error {
	kind := CheckoutLeft
	if restored {
		kind = CheckoutRestored
	}
	return e.once(ctx, run, kind, reason, CheckoutRestored, CheckoutLeft)
}

// once writes an event of a run unless the run has one of the types already.
func (e *Engine) once(ctx context.Context, run, kind, reason string, types ...string) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		return c.once(&r, kind, reason, types...)
	})
}

func (c *change) once(r *Run, kind, reason string, types ...string) error {
	said, err := c.RunEvents(EventFilter{Run: r.ID, Types: types, Limit: 1})
	if err != nil || len(said) > 0 {
		return err
	}
	return c.event(runScope(r), kind, reason)
}
