package jig

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The writes of the queue: what `jig queue` refuses is refused, and every write goes under Jig's
// claim of a revision.

// write makes one change of the queue. A change that leaves the bytes alone claims nothing. With a
// revision, one that is no longer the queue's is refused at once; without one the change is made
// again when somebody wrote in the meantime.
func (a Tasks) write(root string, revision *int64, change func(*jigformat.Queue) error) error {
	for range writeTries {
		// The revision first: a write that lands after it is seen by the claim.
		read, _, err := revisions(root)
		if err != nil {
			return err
		}
		if revision != nil && *revision != read {
			break
		}
		q, before, err := readQueue(root)
		if err != nil {
			return err
		}
		if err := change(q); err != nil {
			// A file that would not be read is no refusal of the change.
			if failed := (*fs.PathError)(nil); errors.As(err, &failed) {
				return err
			}
			return refusedQueue(err)
		}
		if bytes.Equal(q.Bytes(), before) {
			return nil
		}
		if written, err := a.land(root, queuePath(root), read, q.Bytes(), nil); err != nil || written {
			return err
		}
		if revision != nil {
			break
		}
	}
	return fmt.Errorf("%w: %s", nodes.ErrFileChanged, queuePath(root))
}

// refusedQueue says of a refused change of the queue whether it names what is not there.
func refusedQueue(err error) error {
	if errors.Is(err, jigformat.ErrNotQueued) || errors.Is(err, jigformat.ErrNotThere) {
		return fmt.Errorf("%w: %w", nodes.ErrNotFound, err)
	}
	return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
}

// queueRef is a reference as `jig queue` takes one: "task:<id>", "epic:<spec>" or a task id. It
// says nothing of what is behind it.
func queueRef(text string) (kind, id, ref string, err error) {
	kind, id, found := strings.Cut(text, ":")
	if !found {
		kind, id = "task", text
	}
	if kind != "task" && kind != "epic" || !taskID.MatchString(id) {
		return "", "", "", fmt.Errorf("%w: %q is not task:<id>, epic:<id> or <id>", nodes.ErrRefused, text)
	}
	return kind, id, kind + ":" + id, nil
}

// known is a reference to what is there: a task with its folder, or a specification with an epic.
func known(root, text string) (kind, id, ref string, err error) {
	kind, id, ref, err = queueRef(text)
	if err != nil {
		return
	}
	if kind == "task" {
		dir, err := filed(root, id)
		if err == nil {
			// A state that cannot be read is there all the same: its line is moved like any other.
			if _, err = os.Stat(filepath.Join(dir, stateFile)); !errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		return kind, id, ref, notFound(err)
	}
	roadmap, err := os.ReadFile(roadmapPath(root, id))
	if err != nil {
		return kind, id, ref, notFound(err)
	}
	if state, conflict := jigformat.Epic(roadmap); conflict || state == "" {
		err = fmt.Errorf("%w: the specification %s declares no epic", nodes.ErrNotFound, id)
	}
	return kind, id, ref, err
}

// taskLevel is levelOf of a task's brief; an epic stands on the top level.
func taskLevel(root, kind, id string) (string, error) {
	if kind != "task" {
		return "-", nil
	}
	brief, err := os.ReadFile(filepath.Join(tasksDir(root), id, briefFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return levelOf(root, brief)
}

// ChangeQueue makes one edit of the queue, as `jig queue` does.
func (a Tasks) ChangeQueue(root string, c nodes.QueueChange) error {
	// Taking something out needs nothing behind the reference: the task may be gone, and the line
	// must still go.
	find := known
	switch c.Op {
	case "remove", "undepend", "cancel":
		find = func(_, text string) (string, string, string, error) { return queueRef(text) }
	case "move", "depend", "request":
	default:
		return fmt.Errorf("%w: %q is no change of the queue", nodes.ErrRefused, c.Op)
	}
	if p := c.Priority; p != nil && (c.Op != "move" || *p < nodes.NoPriority || *p > 5) {
		return fmt.Errorf("%w: a move alone takes a priority, 0 to 5 or none", nodes.ErrRefused)
	}
	kind, id, ref, err := find(root, c.Ref)
	if err != nil {
		return err
	}
	// One line in the file; a reason of blanks is none.
	reason := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(c.Reason)
	if strings.TrimSpace(reason) == "" {
		reason = ""
	}
	var level, other string
	switch {
	case c.Op == "move" || c.Op == "depend":
		if level, err = taskLevel(root, kind, id); err != nil {
			return err
		}
		if c.Op == "depend" {
			_, _, other, err = known(root, c.On)
		} else if c.Place == "before" || c.Place == "after" {
			_, _, other, err = known(root, c.Anchor)
		}
	case c.Op == "undepend":
		_, _, other, err = queueRef(c.On)
	case (c.Op == "request" || c.Op == "cancel") && kind != "task":
		return fmt.Errorf("%w: a pause is asked of a task, not of %s", nodes.ErrRefused, ref)
	}
	if err != nil {
		return err
	}
	if c.Op == "request" {
		if err := pausable(root, id); err != nil {
			return err
		}
	}
	return a.write(root, c.Revision, func(q *jigformat.Queue) error {
		switch c.Op {
		case "move":
			// As `queue set` and then `queue move`, in one write.
			if c.Priority != nil {
				if err := q.Put(ref, level, priorityWord(*c.Priority)); err != nil {
					return err
				}
			}
			return q.Move(ref, level, c.Place, other)
		case "depend":
			return q.Depend(ref, level, other, reason)
		case "undepend":
			return q.Undepend(ref, other)
		case "remove":
			return q.Remove(ref)
		case "request":
			return q.Ask(ref, "pause", a.now().UTC().Format("2006-01-02T15:04:05Z"), reason)
		}
		return q.Cancel(ref, "pause")
	})
}

// pausable refuses a pause of a task whose state leaves nothing to pause.
func pausable(root, id string) error {
	b, err := os.ReadFile(filepath.Join(tasksDir(root), id, stateFile))
	if err != nil {
		return notFound(err)
	}
	state := jigformat.ParseFlat(b)
	switch status := value(state, "status"); {
	case status == "consolidated" || status == "abandoned" || status == "archived":
		return fmt.Errorf("%w: task %s is %s", nodes.ErrRefused, id, status)
	case value(state, "paused") == "true":
		return fmt.Errorf("%w: task %s is already paused", nodes.ErrRefused, id)
	}
	return nil
}

// Prune takes the finished tasks out of the queue, with the waits that are met, as `jig queue
// prune` does, but for the lines of the working tasks and the waits on them. With dry it only says
// what would go.
func (a Tasks) Prune(root string, dry bool, revision *int64, working []string) (nodes.Pruned, error) {
	var out nodes.Pruned
	prune := func(q *jigformat.Queue) error {
		f, err := readFacts(root)
		if err != nil {
			return err
		}
		// What cannot be read may say anything, so nothing goes.
		if f.unread != nil {
			return f.unread
		}
		// Where the folder of the tasks cannot be seen, no task is known to be gone.
		_, err = os.Stat(tasksDir(root))
		seen := err == nil
		out = nodes.Pruned{}
		var drop, met []string
		queued := map[string]bool{}
		for _, item := range q.Items() {
			queued[item.Ref] = true
			id, task := strings.CutPrefix(item.Ref, "task:")
			if !task || !taskID.MatchString(id) || slices.Contains(working, id) {
				continue
			}
			if status, leaves := f.leaves(id, seen); leaves {
				drop = append(drop, item.Ref)
				out.Removed = append(out.Removed, nodes.PrunedItem{Ref: item.Ref, Status: status})
			}
		}
		for _, d := range q.Deps() {
			id, task := strings.CutPrefix(d.On, "task:")
			if queued[d.Ref] && task && !slices.Contains(working, id) && !slices.Contains(met, d.On) && f.dependency(d.On) == nodes.DepFinished {
				met = append(met, d.On)
			}
		}
		for _, d := range q.Deps() {
			w := nodes.PrunedDependency{Ref: d.Ref, On: d.On}
			if queued[d.Ref] && !slices.Contains(drop, d.Ref) && slices.Contains(met, d.On) && !slices.Contains(out.Met, w) {
				out.Met = append(out.Met, w)
			}
		}
		q.Prune(drop, met)
		return nil
	}
	if dry {
		q, _, err := readQueue(root)
		if err == nil {
			err = prune(q)
		}
		return out, err
	}
	err := a.write(root, revision, prune)
	if err != nil {
		out = nodes.Pruned{}
	}
	return out, err
}
