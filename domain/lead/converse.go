package lead

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// conversationKept is how long what was said in a conversation about a project stays.
const conversationKept = 30 * 24 * time.Hour

// continuedAlready refuses a second going on from one conversation: what was said moved to the first.
const continuedAlready = "It was continued in a later conversation."

// beforeFile is what a continuation is told the earlier conversations did, and secretBefore the
// notice when it is left out.
const (
	beforeFile   = "before.md"
	secretBefore = "What the earlier conversation did is not given to the agent: it looks like a secret."
)

// gone says that an earlier conversation's words are not there to go on from.
const gone = "What was said before is not there any more, so this conversation starts anew."

// Why nothing of an ended conversation was kept, as the end of it says in the journal.
const (
	NotKeptSetting = "setting"
	NotKeptSecret  = "secret"
	NotKeptFailed  = "failed"
	// NotKept stands before the word, after how the conversation ended.
	NotKept = "; not kept: "
)

// How a conversation about a project ended, as the journal says it.
const (
	EndClosed     = "closed"
	EndNotCleaned = "not cleaned up"
	EndNotStarted = "not started"
	EndLimit      = "reached its limit of hours"
	EndAlone      = "no page for an hour"
	EndStopped    = "Reel stopped"
)

// ConversationClient is what the journal names the agent of a conversation on the page.
const ConversationClient = "reel-conversation"

// ToolSockets are the daemon's sockets of conversations, one for each, which serve Reel's tools
// bound to its project and its name.
type ToolSockets interface {
	Open(project nodes.Project, conversation string) (path string, close func() error, err error)
	// Sweep removes what an earlier daemon left of them.
	Sweep() error
}

func memoryOfConversation(project, name string) memorySlot {
	return memorySlot{project, "conversation", name}
}

// Converse starts a conversation about the project: an agent in a copy of it at the checkout's
// commit, with Reel's tools and none that writes a file, on the executor that judges a task's class.
// No task, run or node is made. ctx bounds the start; the conversation lasts until it is closed.
// name is the one the ticket gave it, previous that of an earlier one to go on from, "" for none.
// One conversation is gone on from once.
func (l *Leader) Converse(ctx context.Context, project, name, previous string, short bool) (executors.Conversation, error) {
	if !l.swept.Load() {
		return nil, errStarting
	}
	if l.Sockets == nil || l.Program == "" {
		return nil, errors.New("This Reel cannot give a conversation its tools.")
	}
	var p nodes.Project
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	})
	if err != nil {
		return nil, err
	}
	commit, err := l.Head(ctx, p.Path)
	if err != nil {
		return nil, err
	}
	talker, executor, err := l.talkerOf(ctx, p, commit)
	if err != nil {
		return nil, err
	}
	tools, err := l.homeTools(p)
	if err != nil {
		return nil, err
	}
	// In the way of a stop from before its copy is made until it is closed.
	ending := &nodes.Ending{}
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkDialog, Project: project, Ending: ending})
	if err != nil {
		return nil, err
	}
	talking := false
	defer func() {
		if !talking {
			leave()
		}
	}()
	if previous != "" {
		if !l.takeUp(project + "/" + previous) {
			return nil, errors.New(continuedAlready)
		}
		defer func() {
			if !talking {
				l.giveBack(project + "/" + previous)
			}
		}()
		switch done, err := l.wentOn(ctx, project, previous); {
		case err != nil:
			return nil, err
		case done:
			return nil, errors.New(continuedAlready)
		}
	}
	socket, shut, err := l.Sockets.Open(p, name)
	if err != nil {
		return nil, fmt.Errorf("Reel cannot open the socket of the conversation: %w", err)
	}
	shutOnce := sync.OnceFunc(func() {
		if err := shut(); err != nil {
			l.log().Error("the socket of a conversation could not be closed", "conversation", name, "error", err)
		}
	})
	defer func() {
		if !talking {
			shutOnce()
		}
	}()
	instruction, err := l.inLanguage(ctx, process.Conversation())
	if err != nil {
		return nil, err
	}
	talk := executors.Talk{
		Attempt: name, Executor: executor, Instruction: instruction, Keep: l.keeps(p), Tools: tools,
		ReadOnly: true, Reel: &executors.ReelTools{Socket: socket, Program: l.Program}, Short: short,
	}
	var says []string
	before := memoryOfConversation(project, previous)
	if talk.Keep && previous != "" {
		var why string
		talk.Memory, why = l.recall(before)
		switch {
		case why != "":
			says = append(says, why)
		case talk.Memory == nil:
			says = append(says, gone)
		}
	}
	if previous != "" {
		content, err := l.didBefore(ctx, p, previous)
		switch {
		case err != nil:
			return nil, err
		case len(content) == 0:
		case len(artifacts.FindSecrets(content)) > 0:
			says = append(says, secretBefore)
		default:
			talk.Files = []executors.File{{Name: beforeFile, Content: content}}
		}
	}
	// Noted as the one under way, so that a daemon that finds it lost keeps what was said.
	if talk.Keep {
		l.noteOpen(project, name, memoryOfConversation(project, name))
	}
	// Told as open before the journal has its beginning: a page that reads in between would take it
	// for one that was cut off.
	l.opened(name, true)
	started, tree, err := l.converse(ctx, talker, talk, p.Path, p.Path, commit)
	journal := context.WithoutCancel(ctx)
	if jerr := l.Engine.ConversationStarted(journal, project, name, previous); jerr != nil {
		l.log().Error("a conversation could not be journalled", "project", project, "error", jerr)
	}
	if err != nil {
		if jerr := l.Engine.ConversationEnded(journal, project, name, EndNotStarted, 0, false); jerr != nil {
			l.log().Error("a conversation could not be journalled", "project", project, "error", jerr)
		}
		l.forgetOpen(project, name)
		l.opened(name, false)
		return nil, err
	}
	if talk.Keep && previous != "" {
		l.move(before, memoryOfConversation(project, name))
	}
	talking = true
	open := &projectTalk{Conversation: started, leader: l, project: project, name: name, keep: talk.Keep,
		tree: tree, leave: leave, shut: shutOnce, says: says}
	ending.With(func() { _ = open.End(context.Background(), EndClosed) })
	return open, nil
}

// takeUp takes a conversation as gone on from, and giveBack gives it back when nothing came of it.
func (l *Leader) takeUp(previous string) bool {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	if l.continued[previous] {
		return false
	}
	if l.continued == nil {
		l.continued = map[string]bool{}
	}
	l.continued[previous] = true
	return true
}

func (l *Leader) giveBack(previous string) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	delete(l.continued, previous)
}

// wentOn says that the journal has a conversation that went on from previous and did start.
func (l *Leader) wentOn(ctx context.Context, project, previous string) (bool, error) {
	later := map[string]bool{}
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.ProjectEvents(project, []string{nodes.ConversationStartedEvent, nodes.ConversationEndedEvent})
		for _, e := range events {
			switch {
			case e.Type == nodes.ConversationStartedEvent && e.Reason == previous:
				later[e.Attempt] = true
			case e.Type == nodes.ConversationEndedEvent && e.Reason == EndNotStarted:
				delete(later, e.Attempt)
			}
		}
		return err
	})
	return len(later) > 0, err
}

// didBefore is what the journal says the conversation previous and those it went on from did, by
// kind, id and state now: nothing of their titles or words. "" when they did nothing.
func (l *Leader) didBefore(ctx context.Context, p nodes.Project, previous string) ([]byte, error) {
	listed, err := l.Engine.Tasks.List(p.Path)
	if err != nil {
		l.log().Warn("the states of the tasks cannot be read for a continuation", "project", p.ID, "error", err)
	}
	tasks := map[string]string{}
	for _, t := range listed {
		tasks[t.ID] = t.Status
	}
	state := func(s string) string {
		if s == "" {
			return "not known"
		}
		return s
	}
	var lines []string
	add := func(line string) {
		if !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.ProjectEvents(p.ID, []string{nodes.ConversationStartedEvent})
		if err != nil {
			return err
		}
		from := map[string]string{}
		for _, e := range events {
			from[e.Attempt] = e.Reason
		}
		chain := map[string]bool{}
		for name := previous; name != "" && !chain[name]; name = from[name] {
			chain[name] = true
		}
		acted, err := tx.ClientEvents(p.ID, ConversationClient)
		if err != nil {
			return err
		}
		for _, e := range acted {
			switch {
			case !chain[e.Conversation], strings.HasPrefix(e.Type, "proposal."):
			case e.Run != "":
				r, err := tx.Run(e.Run)
				if err != nil && !errors.Is(err, nodes.ErrNotFound) {
					return err
				}
				add(fmt.Sprintf("- %s: run %s of task %s, now %s", e.Type, e.Run, e.Task, state(string(r.Status))))
			case e.Task != "":
				add(fmt.Sprintf("- %s: task %s, now %s", e.Type, e.Task, state(tasks[e.Task])))
			}
		}
		proposals, err := tx.Proposals(nodes.ProposalFilter{Project: p.ID})
		if err != nil {
			return err
		}
		for _, one := range proposals {
			if !chain[one.Conversation] {
				continue
			}
			of := ""
			if one.Run != "" {
				of = " of run " + one.Run
			} else if one.Task != "" {
				of = " of task " + one.Task
			}
			add(fmt.Sprintf("- proposal %d, %s%s, now %s", one.ID, one.Kind, of, one.State))
		}
		return nil
	})
	if err != nil || len(lines) == 0 {
		return nil, err
	}
	return []byte("# What the earlier conversation did\n\nThis was done: do not do it again.\n\n" + strings.Join(lines, "\n") + "\n"), nil
}

// talkerOf is who holds a conversation that is about no stage.
func (l *Leader) talkerOf(ctx context.Context, p nodes.Project, commit string) (executors.Talker, executors.Executor, error) {
	proc, err := l.Engine.Source.Process(ctx, p.Path, commit)
	if err != nil {
		return nil, executors.Executor{}, err
	}
	return l.talkerIn(proc, p.Models)
}

// talkerIn is that executor in a process as its source gives it, with the person's record of
// choices: the model of conversations, else that of the classify stage.
func (l *Leader) talkerIn(proc process.Process, record string) (executors.Talker, executors.Executor, error) {
	var none executors.Executor
	if len(proc.Unclassed.Stages) == 0 {
		return nil, none, errors.New("the process has no classify stage to take the agent from")
	}
	models, err := nodes.ModelsOf(record)
	if err != nil {
		return nil, none, err
	}
	executor := models.Conversation(proc.Unclassed.Stages[0].Executor)
	talker, ok := l.Runtimes[executor.Runtime].(executors.Talker)
	if !ok {
		return nil, none, fmt.Errorf("the runtime %s of the classify stage cannot hold a conversation: choose another model on the page Flow", executor.Runtime)
	}
	return talker, executor, nil
}

// projectTalk is a runtime's conversation about a project, with its socket and its tree.
type projectTalk struct {
	executors.Conversation
	leader        *Leader
	project, name string
	keep          bool
	tree          workspace.Tree
	// leave counts the conversation out of the way of a stop, shut closes its socket, once.
	leave, shut func()
	says        []string

	mu                 sync.Mutex
	closed, journalled bool
}

// Opening is what the person is told as the terminal opens.
func (d *projectTalk) Opening() []string { return d.says }

// Close ends the conversation as closed, see End.
func (d *projectTalk) Close(ctx context.Context) error { return d.End(ctx, EndClosed) }

// End takes the agent's tools first, then ends the conversation, and only after its processes are
// proved gone removes the tree. how is why it ends, as the journal says it. The cleaning does not end
// with ctx: a person who closed the page waits for none of it. An ended one is left as it is.
func (d *projectTalk) End(ctx context.Context, how string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	defer d.leave()
	ctx = context.WithoutCancel(ctx)
	l := d.leader
	// An agent that could not be stopped is left with no tools.
	d.shut()
	if err := d.Conversation.Close(ctx); err != nil {
		// The next start of the daemon cleans up.
		d.ended(ctx, EndNotCleaned, 0, false)
		return err
	}
	d.closed = true
	if why := d.kept(ctx); why != "" {
		how += NotKept + why
		l.drop(memoryOfConversation(d.project, d.name))
	}
	usd, known := d.Cost()
	d.ended(ctx, how, usd, known)
	l.forgetOpen(d.project, d.name)
	l.removeDialogTree(ctx, d.tree)
	l.forget(ctx)
	return nil
}

func (d *projectTalk) ended(ctx context.Context, how string, usd float64, known bool) {
	defer d.leader.opened(d.name, false)
	if d.journalled {
		return
	}
	d.journalled = true
	if err := d.leader.Engine.ConversationEnded(ctx, d.project, d.name, how, usd, known); err != nil {
		d.leader.log().Error("a conversation could not be journalled", "project", d.project, "error", err)
	}
}

// kept stores what was said and says in a word why none of it was, "" when there is nothing to say.
func (d *projectTalk) kept(ctx context.Context) string {
	if !d.keep {
		return NotKeptSetting
	}
	l := d.leader
	memory, failed := d.Memory()
	why := l.store(ctx, d.project, memoryOfConversation(d.project, d.name), memory, failed)
	var secret executors.SecretSaid
	switch {
	case errors.As(failed, &secret), why != "" && len(artifacts.FindSecrets(memory)) > 0:
		return NotKeptSecret
	case why != "":
		l.log().Warn("what was said in a conversation is not kept", "project", d.project, "reason", why)
		return NotKeptFailed
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(d.project)
		return err
	}); err == nil && !l.keeps(p) {
		return NotKeptSetting
	}
	return ""
}

// drop removes one memory.
func (l *Leader) drop(m memorySlot) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	shelf, err := l.shelf()
	if err != nil || m.file() == "" {
		return
	}
	defer shelf.Close()
	if err := shelf.RemoveAll(m.file()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.log().Error("what was said could not be removed", "error", err)
	}
}

// Kept says whether what was said in a conversation about the project is there to go on from.
func (l *Leader) Kept(_ context.Context, project, name string) bool {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	file := memoryOfConversation(project, name).file()
	shelf, err := l.shelf()
	if err != nil || file == "" {
		return false
	}
	defer shelf.Close()
	_, at, err := stored(shelf, file)
	return err == nil && l.Engine.Now().Sub(at) < conversationKept
}

func (l *Leader) opened(name string, open bool) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	if !open {
		delete(l.conversations, name)
		return
	}
	if l.conversations == nil {
		l.conversations = map[string]bool{}
	}
	l.conversations[name] = true
}

// Open says whether a conversation of this name is held by this process.
func (l *Leader) Open(name string) bool {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	return l.conversations[name]
}
