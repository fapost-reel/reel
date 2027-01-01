package lead

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// What was said in a conversation is kept only where the project's setting is one session for the
// whole task, in the data directory, which no agent of a stage can read:
//
//	talks/<project>/task/<task>     the memory of a task, gone on with by every conversation about it
//	talks/<project>/dialog/<name>   of a dialog about a new task, until a created task takes it over
//	talks/<project>/conversation/<name>  of a conversation about the project, for 30 days
//	talks/<project>/open/<name>     which of the two a conversation under way writes, for a daemon that dies
//
// A file of a memory begins with when it was kept; the rest means something to the runtime alone.

const (
	// memoryLimit is more than any runtime keeps of a session.
	memoryLimit = 64 << 20
	// dialogKept is how long the memory of a dialog that made no task stays.
	dialogKept = 24 * time.Hour
	memoryHead = "reel-talk "
)

// memoryName is what a part of the path of a memory may be: it cannot leave its folder.
var memoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// memorySlot is where one memory is kept.
type memorySlot struct{ project, kind, id string }

func memoryOfTask(project, task string) memorySlot   { return memorySlot{project, "task", task} }
func memoryOfDialog(project, talk string) memorySlot { return memorySlot{project, "dialog", talk} }

// file is the path of a memory under talks, "" for names that are none.
func (m memorySlot) file() string {
	for _, part := range []string{m.project, m.id} {
		if !memoryName.MatchString(part) || strings.Contains(part, "..") {
			return ""
		}
	}
	return path.Join(m.project, m.kind, m.id)
}

// shelf is the folder of the memories, made for its owner alone. Whoever opens it holds keeping.
func (l *Leader) shelf() (*os.Root, error) {
	if l.Data == "" {
		return nil, fs.ErrNotExist
	}
	dir := filepath.Join(l.Data, "talks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// keeps says whether what is said in a conversation of the project is kept.
func (l *Leader) keeps(p nodes.Project) bool {
	return l.Data != "" && p.Conversations != nodes.NewConversation
}

func put(shelf *os.Root, file string, content []byte) error {
	if err := shelf.MkdirAll(path.Dir(file), 0o700); err != nil {
		return err
	}
	// Whole or not at all.
	temporary := file + ".new"
	_ = shelf.Remove(temporary)
	err := shelf.WriteFile(temporary, content, 0o600)
	if err == nil {
		err = shelf.Rename(temporary, file)
	}
	if err != nil {
		_ = shelf.Remove(temporary)
	}
	return err
}

// stored reads a memory and when it was kept.
func stored(shelf *os.Root, file string) (memory []byte, at time.Time, err error) {
	f, err := shelf.Open(file)
	if err != nil {
		return nil, at, err
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, memoryLimit+1))
	if err != nil {
		return nil, at, err
	}
	head, memory, _ := bytes.Cut(content, []byte("\n"))
	stamp, ok := strings.CutPrefix(string(head), memoryHead)
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if !ok || err != nil || len(content) > memoryLimit {
		return nil, at, errors.New("lead: a file is no memory of a conversation")
	}
	return memory, time.Unix(seconds, 0), nil
}

// recall is what a conversation goes on from, nil for none. why is told to the person when there is
// something that cannot be read: the conversation then starts anew.
func (l *Leader) recall(m memorySlot) (memory []byte, why string) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	shelf, err := l.shelf()
	if err == nil && m.file() != "" {
		defer shelf.Close()
		memory, _, err = stored(shelf, m.file())
	}
	if missed := l.unkept[m.file()]; missed != "" {
		delete(l.unkept, m.file())
		return memory, "Of the dialog that made this task: " + missed
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.log().Warn("what was said before cannot be read", "error", err)
		return nil, "What was said before cannot be read, so this conversation starts anew from the files."
	}
	return memory, ""
}

// store writes what a conversation left to go on with, unless the setting or the task no longer asks
// for it, and returns why nothing new was kept, "" when there is nothing to tell. failed is what the
// runtime said instead of a memory.
func (l *Leader) store(ctx context.Context, project string, m memorySlot, memory []byte, failed error) (why string) {
	if failed != nil {
		return "What was said was not kept: " + string(artifacts.Redact([]byte(short(failed))))
	}
	if len(memory) == 0 {
		return ""
	}
	if kinds := artifacts.FindSecrets(memory); len(kinds) > 0 {
		return fmt.Sprintf("What was said was not kept: it holds what looks like a secret (%s).", strings.Join(kinds, ", "))
	}
	l.keeping.Lock()
	defer l.keeping.Unlock()
	if m.kind == "dialog" {
		if task := l.adopted[project+"/"+m.id]; task != "" {
			m = memoryOfTask(project, task)
		}
	}
	var over bool
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		over = !l.keeps(p)
		if !over && m.kind == "task" {
			over, err = taskOver(tx, project, m.id)
		}
		return err
	}); err != nil {
		l.log().Error("whether what was said is to be kept cannot be read", "error", err)
		return "What was said was not kept: Reel's database did not answer."
	}
	shelf, err := l.shelf()
	if err == nil {
		defer shelf.Close()
		switch {
		case m.file() == "":
		case over:
			err = shelf.RemoveAll(m.file())
		default:
			err = put(shelf, m.file(), fmt.Appendf(nil, "%s%d\n%s", memoryHead, l.Engine.Now().Unix(), memory))
		}
	}
	if err != nil {
		l.log().Error("what was said could not be kept", "error", err)
		return "What was said was not kept: it could not be written to Reel's data folder."
	}
	return ""
}

// move gives a memory another name; with none under the first it does nothing.
func (l *Leader) move(from, to memorySlot) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	l.moveHeld(from, to)
}

func (l *Leader) moveHeld(from, to memorySlot) {
	if from.file() == "" || to.file() == "" {
		return
	}
	shelf, err := l.shelf()
	if err != nil {
		return
	}
	defer shelf.Close()
	if _, err := shelf.Lstat(from.file()); err != nil {
		return
	}
	err = shelf.MkdirAll(path.Dir(to.file()), 0o700)
	if err == nil {
		err = shelf.Rename(from.file(), to.file())
	}
	if err != nil {
		l.log().Error("what was said could not be handed on", "error", err)
	}
}

// Adopt gives a created task what was said in the dialog that made it. A dialog that is still open
// hands it over as it ends.
func (l *Leader) Adopt(_ context.Context, project, task, talk string) {
	from, to := memoryOfDialog(project, talk), memoryOfTask(project, task)
	if from.file() == "" || to.file() == "" {
		return
	}
	l.keeping.Lock()
	defer l.keeping.Unlock()
	if l.adopted[project+"/"+talk] != "" {
		return
	}
	if l.adopted == nil {
		l.adopted = map[string]string{}
	}
	l.adopted[project+"/"+talk] = task
	l.moveHeld(from, to)
	if why := l.unkept[from.file()]; why != "" {
		delete(l.unkept, from.file())
		l.unkept[to.file()] = why
	}
}

// missed notes why nothing was kept of a dialog, for the task that takes it over: by then the page
// of the dialog is gone.
func (l *Leader) missed(project, talk, why string) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	m := memoryOfDialog(project, talk)
	if task := l.adopted[project+"/"+talk]; task != "" {
		m = memoryOfTask(project, task)
	}
	if l.unkept == nil {
		l.unkept = map[string]string{}
	}
	l.unkept[m.file()] = why
}

// Continues says whether a conversation about the task goes on from what was said.
func (l *Leader) Continues(ctx context.Context, project, task string) bool {
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil || !l.keeps(p) {
		return false
	}
	l.keeping.Lock()
	defer l.keeping.Unlock()
	shelf, err := l.shelf()
	file := memoryOfTask(project, task).file()
	if err != nil || file == "" {
		return false
	}
	defer shelf.Close()
	_, err = shelf.Lstat(file)
	return err == nil
}

// noteOpen writes down which memory a conversation under way writes, so that a daemon that finds it
// lost knows where its session goes.
func (l *Leader) noteOpen(project, talk string, m memorySlot) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	note := memorySlot{project, "open", talk}.file()
	shelf, err := l.shelf()
	if err != nil || note == "" || m.file() == "" {
		return
	}
	defer shelf.Close()
	if err := put(shelf, note, []byte(m.kind+" "+m.id)); err != nil {
		l.log().Error("a conversation could not be noted", "error", err)
	}
}

func (l *Leader) forgetOpen(project, talk string) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	note := memorySlot{project, "open", talk}.file()
	shelf, err := l.shelf()
	if err != nil || note == "" {
		return
	}
	defer shelf.Close()
	_ = shelf.Remove(note)
}

// names are the entries of a folder of the shelf.
func names(shelf *os.Root, dir string) (out []string) {
	f, err := shelf.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	entries, _ := f.ReadDir(-1)
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// leftOpen are the conversations that were under way, by name, with the memory each writes.
func (l *Leader) leftOpen() map[string]memorySlot {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	shelf, err := l.shelf()
	if err != nil {
		return nil
	}
	defer shelf.Close()
	out := map[string]memorySlot{}
	for _, project := range names(shelf, ".") {
		for _, talk := range names(shelf, path.Join(project, "open")) {
			note, err := shelf.ReadFile(path.Join(project, "open", talk))
			kind, id, ok := strings.Cut(string(note), " ")
			if err == nil && ok && (kind == "task" || kind == "dialog" || kind == "conversation") {
				out[talk] = memorySlot{project, kind, id}
			}
		}
	}
	return out
}

// forget removes the memories that have nobody to go on with them: of a project that keeps none, of a
// task whose run is merged or ended without a merge, and of a dialog that made no task in a day. It is
// done again at each call, so that nothing is lost by a removal that failed.
func (l *Leader) forget(ctx context.Context) {
	l.keeping.Lock()
	defer l.keeping.Unlock()
	shelf, err := l.shelf()
	if err != nil {
		return
	}
	defer shelf.Close()
	projects := names(shelf, ".")
	if len(projects) == 0 {
		return
	}
	var gone []string
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		all, err := tx.Projects()
		if err != nil {
			return err
		}
		// What was said in a disconnected project waits for it as its records do.
		away, err := tx.Disconnected()
		if err != nil {
			return err
		}
		for _, id := range projects {
			if slices.ContainsFunc(away, func(p nodes.Project) bool { return p.ID == id }) {
				continue
			}
			i := -1
			for n, p := range all {
				if p.ID == id {
					i = n
				}
			}
			if i < 0 || !l.keeps(all[i]) {
				gone = append(gone, id)
				continue
			}
			for _, task := range names(shelf, path.Join(id, "task")) {
				over, err := taskOver(tx, id, task)
				if err != nil {
					return err
				}
				if over {
					gone = append(gone, path.Join(id, "task", task))
				}
			}
			for kind, kept := range map[string]time.Duration{"dialog": dialogKept, "conversation": conversationKept} {
				for _, talk := range names(shelf, path.Join(id, kind)) {
					file := path.Join(id, kind, talk)
					if _, at, err := stored(shelf, file); err != nil || l.Engine.Now().Sub(at) >= kept {
						gone = append(gone, file)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		if ctx.Err() == nil {
			l.log().Error("which conversations are still to be kept cannot be read", "error", err)
		}
		return
	}
	for _, file := range gone {
		if err := shelf.RemoveAll(file); err != nil {
			l.log().Error("what was said could not be removed", "error", err)
		}
	}
}

// taskOver reports whether the last run of a task has nothing more to come: it was merged, ended
// without a merge or cancelled. A run that was replaced goes on in the one that replaced it, a merge
// that is waited for is still to come, and so is one that a conversation that broke off held.
func taskOver(tx nodes.Tx, project, task string) (bool, error) {
	runs, err := tx.Runs(nodes.RunFilter{Project: project, Task: task})
	if err != nil || len(runs) == 0 {
		return false, err
	}
	// A run that took up a conflict and sent nothing leaves the pull request to the one before.
	r, err := nodes.LastCounted(tx, runs)
	if err != nil {
		return false, err
	}
	if !r.Status.Finished() || r.Status == nodes.RunSuperseded {
		return false, nil
	}
	if r.Status != nodes.RunCompleted || r.Reach != reach.Merge {
		return true, nil
	}
	made, err := tx.Nodes(r.ID)
	if err != nil {
		return false, err
	}
	// One that sent no pull request waits for no merge.
	if at, _, err := sentBy(tx, made); err != nil || at < 0 {
		return err == nil, err
	}
	p, err := nodes.PullOf(tx, r.ID)
	if err != nil || !p.Ended {
		return false, err
	}
	if p.Left && !p.Unwatched {
		held, err := nodes.HeldByTalk(tx, r.ID)
		return !held, err
	}
	return true, nil
}
