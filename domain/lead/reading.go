package lead

// The agent that reads a folder being connected and proposes its first knowledge. It is a conversation
// with fewer rights than any other: it reads in a copy, has no tool of Reel's or of the home folder,
// and nothing said is kept. What it writes is kept by Reel before the page hears of it.

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/workspace"
)

// heldFolder is why the one place of a folder is not free, in words for the person.
type heldFolder string

func (h heldFolder) Error() string        { return string(h) }
func (h heldFolder) Is(target error) bool { return target == nodes.ErrRefused }

const (
	folderRead    = heldFolder("An agent is reading this folder. Stop it first.")
	folderPressed = heldFolder("Something is being done with this folder. Try again in a moment.")
)

// How a reading ended, as the journal says it after the folder's path.
const (
	readingKept     = "documents ready"
	readingNothing  = "nothing proposed"
	readingNotTaken = "documents not kept"
	resultFile      = "knowledge.json"
	overviewFile    = "1-overview.md"
	earlierFile     = "2-earlier.json"
)

// HoldFolder takes the one place of a folder for a press on it. The error says that an agent reads it
// or that a press is under way.
func (l *Leader) HoldFolder(path string) (release func(), err error) { return l.hold(path, false) }

func (l *Leader) hold(path string, reading bool) (func(), error) {
	l.talkMu.Lock()
	defer l.talkMu.Unlock()
	for held, read := range l.folders {
		if nodes.SameFolder(held, path) {
			if read {
				return nil, folderRead
			}
			return nil, folderPressed
		}
	}
	if l.folders == nil {
		l.folders = map[string]bool{}
	}
	at := nodes.RealFolder(path)
	l.folders[at] = reading
	return sync.OnceFunc(func() {
		l.talkMu.Lock()
		defer l.talkMu.Unlock()
		delete(l.folders, at)
	}), nil
}

// ReadFolder starts the agent that reads a folder being connected, under the name its ticket gave the
// conversation. The folder's place is held until the conversation is closed. ctx bounds the start.
func (l *Leader) ReadFolder(ctx context.Context, path, name string, short bool) (executors.Conversation, error) {
	if !l.swept.Load() {
		return nil, errStarting
	}
	if l.Folder == nil {
		return nil, errors.New("This Reel reads no folders.")
	}
	path = nodes.RealFolder(path)
	// Before anything of the folder is read for an agent.
	if err := l.Engine.Trusted(ctx, "", path); err != nil {
		return nil, err
	}
	release, err := l.hold(path, true)
	if err != nil {
		return nil, err
	}
	talking := false
	defer func() {
		if !talking {
			release()
		}
	}()
	// Everything that can refuse is asked before git starts.
	if err := l.Folder.Free(ctx, path); err != nil {
		return nil, err
	}
	project, err := l.projectAt(ctx, path)
	if err != nil {
		return nil, err
	}
	if project == "" {
		if err := l.Engine.Addable(ctx, path); err != nil {
			return nil, err
		}
	}
	branch, err := l.Folder.Branch(ctx, path)
	if err != nil {
		return nil, err
	}
	if branch.State != attach.BranchNone {
		return nil, errors.New("The folder has the branch " + attach.AttachBranch + " already. Look at the folder again.")
	}
	plan, err := l.Folder.Propose(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	if !plan.Bare || len(plan.Blank) == 0 {
		return nil, errors.New("There is nothing to read for this folder: it has Jig, or all three documents. Look at the folder again.")
	}
	files := []executors.File{{Name: overviewFile, Content: plan.Overview}}
	earlier, err := l.earlier(ctx, path, plan.Blank)
	if err != nil {
		return nil, err
	}
	if earlier != nil {
		files = append(files, executors.File{Name: earlierFile, Content: earlier})
	}
	// The folder may be no project: its process is read by its path.
	proc, err := l.Engine.Source.Process(ctx, path, plan.Base)
	if err != nil {
		return nil, err
	}
	var known nodes.Project
	if project != "" {
		if known, err = l.project(ctx, project); err != nil {
			return nil, err
		}
	}
	talker, executor, err := l.talkerIn(proc, known.Models)
	if err != nil {
		return nil, err
	}
	// In the way of a stop from before its copy is made until it is closed.
	ending := &nodes.Ending{}
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkDialog, Project: project, What: path, Folder: path, Ending: ending})
	if err != nil {
		return nil, err
	}
	defer func() {
		if !talking {
			leave()
		}
	}()
	want := slices.Clone(plan.Blank)
	instruction, err := l.inLanguage(ctx, process.Reading())
	if err != nil {
		return nil, err
	}
	talk := executors.Talk{
		Attempt: name, Short: short, Executor: executor, Instruction: instruction, Files: files, ReadOnly: true, Result: resultFile,
		Check: func(_ context.Context, content []byte) error {
			_, err := attach.ParseReading(content, want)
			return err
		},
	}
	started, tree, err := l.converse(ctx, talker, talk, path, path, plan.Base)
	if err != nil {
		return nil, err
	}
	if err := l.Engine.FolderReadingStarted(context.WithoutCancel(ctx), project, path); err != nil {
		l.log().Error("a reading could not be journalled", "folder", path, "error", err)
	}
	talking = true
	open := &folderReading{Conversation: started, leader: l, path: path, project: project, commit: plan.Base, files: plan.Total,
		want: want, began: time.Now(), tree: tree, leave: leave, release: release}
	ending.With(func() { _ = open.Close(context.Background()) })
	return open, nil
}

// projectAt is the project the folder is, "" for none.
func (l *Leader) projectAt(ctx context.Context, path string) (id string, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		all, err := tx.Projects()
		if i := slices.IndexFunc(all, func(p nodes.Project) bool { return nodes.SameFolder(p.Path, path) }); i >= 0 {
			id = all[i].ID
		}
		return err
	})
	return id, err
}

// earlier is what an earlier reading proposed, as the next agent is given it; nil when nothing is kept.
func (l *Leader) earlier(ctx context.Context, path string, want []string) ([]byte, error) {
	kept, err := l.Engine.ReadingOf(ctx, path)
	if errors.Is(err, nodes.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := attach.StoredReading(kept.Content)
	if err != nil {
		return nil, err
	}
	return r.Earlier(want)
}

// folderReading is a runtime's conversation that reads a folder, with its tree and the folder's place.
type folderReading struct {
	executors.Conversation
	leader        *Leader
	path, project string
	commit        string
	files         int
	want          []string
	began         time.Time
	tree          workspace.Tree
	// leave counts the conversation out of the way of a stop, release gives the folder's place back.
	leave, release func()

	// once keeps the result, or settles that nothing is kept.
	once   sync.Once
	ready  []byte
	failed error

	mu     sync.Mutex
	closed bool
}

// Result is valid after Done: that the documents are ready, once they are kept, or why they are not.
// The agent's own answer does not go to the page.
func (r *folderReading) Result() ([]byte, error) {
	r.once.Do(r.keep)
	return r.ready, r.failed
}

func (r *folderReading) keep() {
	result, err := r.Conversation.Result()
	if err != nil || result == nil {
		r.failed = err
		return
	}
	reading, err := attach.ParseReading(result, r.want)
	if err != nil {
		r.failed = err
		return
	}
	reading.Commit, reading.Files, reading.At = r.commit, r.files, r.leader.Engine.Now().UTC()
	reading.Took = time.Since(r.began)
	reading.USD, reading.Priced = r.Cost()
	content, err := reading.Stored()
	if err == nil {
		err = r.leader.Engine.KeepReading(context.Background(), r.path, r.project, content)
	}
	if err != nil {
		// The page may be gone, and then nobody else hears of it.
		r.leader.log().Error("the documents proposed for a folder could not be kept", "folder", r.path, "error", err)
		r.failed = errors.New("Reel could not keep the documents: " + err.Error())
		return
	}
	r.ready = []byte(`{"ready":true}`)
}

// Close ends the conversation. What an ended agent left is kept also when the page is gone, and only
// then are the copy removed and the folder's place given back.
func (r *folderReading) Close(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	defer r.release()
	defer r.leave()
	ctx = context.WithoutCancel(ctx)
	ended := false
	select {
	case <-r.Done():
		ended = true
	default:
	}
	l := r.leader
	err := r.Conversation.Close(ctx)
	how := EndNotCleaned
	if err != nil {
		// Nothing is written once the place is given back.
		r.once.Do(func() { r.failed = err })
	} else {
		_, failed := r.Result()
		switch {
		case r.ready != nil:
			how = readingKept
		case !ended:
			how = EndClosed
		case failed != nil:
			how = readingNotTaken
		default:
			how = readingNothing
		}
	}
	if jerr := l.Engine.FolderReadingEnded(ctx, r.project, r.path, how); jerr != nil {
		l.log().Error("a reading could not be journalled", "folder", r.path, "error", jerr)
	}
	if err != nil {
		// The next start of the daemon cleans up.
		return err
	}
	r.closed = true
	l.removeDialogTree(ctx, r.tree)
	return nil
}
