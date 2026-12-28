package jig

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The queue file and the revision that guards it are Jig's, and Reel writes them as `jig queue`
// does, so that neither loses what the other wrote.
func queuePath(root string) string   { return filepath.Join(root, ".ai", "runtime", "queue") }
func revisionDir(root string) string { return filepath.Join(root, ".ai", "runtime", "revision") }

// readQueue reads the queue and returns it with the bytes it was read from; a project without
// the file has an empty one.
func readQueue(root string) (*jigformat.Queue, []byte, error) {
	b, err := os.ReadFile(queuePath(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	q, err := jigformat.ParseQueue(b)
	if errors.Is(err, jigformat.ErrUnsupportedQueueFormat) {
		return nil, nil, fmt.Errorf("%w: %s is of another version of Jig's queue", nodes.ErrUnreadable, queuePath(root))
	}
	return q, b, err
}

// readConfig is the project's config file, empty where there is none. A person may set keys in
// their .ai/config.local.yaml too, which Reel does not read: it may hold their tokens.
func readConfig(root string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(root, ".ai", "config.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return b, err
}

// sessionName is Jig's grammar of the name a record is kept under. A temporary of a write under
// way begins with a dot, so it is none.
var sessionName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

func value(f *jigformat.Flat, key string) string {
	v, _ := f.Get(key)
	return v
}

var (
	goalHeading = regexp.MustCompile(`^##[ \t\v\f\r]+Goal[ \t\v\f\r]*$`)
	comment     = regexp.MustCompile(`(?s)<!--.*?(-->|$)`)
)

// hasGoal reports whether a brief says what it is for. As Jig reads it: a brief with a
// "## Goal" heading and nothing but blanks and comments under it is a stub.
func hasGoal(brief []byte) bool {
	heading, under := false, false
	for _, line := range strings.Split(comment.ReplaceAllString(string(brief), ""), "\n") {
		switch {
		case goalHeading.MatchString(line):
			heading, under = true, true
		case strings.HasPrefix(line, "#"):
			under = false
		case under && strings.TrimSpace(line) != "":
			return true
		}
	}
	return !heading
}

// goalOf is what a brief says under "## Goal", up to the next heading of its level, comments out.
func goalOf(brief []byte) string {
	var goal []string
	under := false
	for _, line := range strings.Split(comment.ReplaceAllString(string(brief), ""), "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case goalHeading.MatchString(line):
			under = true
		case strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## "):
			under = false
		case under:
			goal = append(goal, line)
		}
	}
	return strings.TrimSpace(strings.Join(goal, "\n"))
}

// writeTries is how often a write is made again when the queue changed under it.
const writeTries = 5

// priorityWord is a priority as the queue writes it.
func priorityWord(priority int) string {
	if priority == nodes.NoPriority {
		return "-"
	}
	return strconv.Itoa(priority)
}

// Enqueue files a task in the queue, on the level Jig's queue set would give it: a task that is
// queued elsewhere moves there.
func (a Tasks) Enqueue(root, id string, priority int) error {
	word := priorityWord(priority)
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(dir, briefFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	level, err := levelOf(root, text)
	if err != nil {
		return err
	}
	return a.write(root, nil, func(q *jigformat.Queue) error { return q.Put("task:"+id, level, word) })
}

// CheckAll says what EnqueueAll would refuse, on a copy of the queue, and writes nothing.
func (a Tasks) CheckAll(root string, batch []nodes.Queueing) error {
	q, _, err := readQueue(root)
	if err != nil {
		return err
	}
	levels, err := levelsOf(root, batch)
	if err != nil {
		return err
	}
	if err := enqueueAll(q, batch, levels); err != nil {
		return refusedQueue(err)
	}
	return nil
}

// EnqueueAll files a batch in one change of the queue, so that whoever takes from it sees every task
// with what it waits for, or none. What it waits for is checked against the queue as it is written.
func (a Tasks) EnqueueAll(root string, batch []nodes.Queueing) error {
	for _, e := range batch {
		if _, err := filed(root, e.ID); err != nil {
			return err
		}
	}
	levels, err := levelsOf(root, batch)
	if err != nil {
		return err
	}
	return a.write(root, nil, func(q *jigformat.Queue) error { return enqueueAll(q, batch, levels) })
}

// levelsOf is the level of each task of a batch, from the brief it has or will have.
func levelsOf(root string, batch []nodes.Queueing) ([]string, error) {
	levels := make([]string, len(batch))
	for i, e := range batch {
		var text []byte
		if e.New != nil {
			text = brief(*e.New)
		} else {
			dir, err := filed(root, e.ID)
			if err != nil {
				return nil, err
			}
			if text, err = os.ReadFile(filepath.Join(dir, briefFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		level, err := levelOf(root, text)
		if err != nil {
			return nil, err
		}
		levels[i] = level
	}
	return levels, nil
}

// enqueueAll puts every task of a batch into q, then what each waits for: a task of the batch, or one
// that stands in q already.
func enqueueAll(q *jigformat.Queue, batch []nodes.Queueing, levels []string) error {
	for i, e := range batch {
		if err := q.Put("task:"+e.ID, levels[i], priorityWord(e.Priority)); err != nil {
			return err
		}
	}
	for i, e := range batch {
		for _, w := range e.After {
			on := "task:" + w.Task
			if !slices.ContainsFunc(q.Items(), func(item jigformat.QueueItem) bool { return item.Ref == on }) {
				return fmt.Errorf("%w: %s waits for %s, which is not in the queue", nodes.ErrRefused, e.ID, w.Task)
			}
			reason := strings.Join(strings.Fields(w.Reason), " ")
			if err := q.Depend("task:"+e.ID, levels[i], on, reason); err != nil {
				return fmt.Errorf("%s after %s: %w", e.ID, w.Task, err)
			}
		}
	}
	return nil
}

// levelOf is where a task stands in the queue: on the open epic of the specification its brief
// names, and on the top level otherwise. What Jig would refuse is refused.
func levelOf(root string, brief []byte) (string, error) {
	spec, conflict := jigformat.SpecLink(brief)
	if conflict {
		return "", fmt.Errorf("%w: the task links to more than one specification; keep one Spec: line", nodes.ErrRefused)
	}
	if spec == "" {
		return "-", nil
	}
	roadmap, err := os.ReadFile(roadmapPath(root, spec))
	if errors.Is(err, fs.ErrNotExist) {
		return "-", nil
	}
	if err != nil {
		return "", err
	}
	state, conflict := jigformat.Epic(roadmap)
	switch {
	case conflict:
		return "", fmt.Errorf("%w: the specification %s declares more than one epic; keep one Epic: line", nodes.ErrRefused, spec)
	case state == "open":
		return "epic:" + spec, nil
	}
	return "-", nil
}

// land puts content in place of the queue, or of another file of Jig's, under the claim of the
// revision that was read. It reports false when somebody wrote in the meantime, and nothing was
// changed. still, when given, is what the file has to hold right before it is replaced: Jig's plain
// writes claim nothing.
func (a Tasks) land(root, path string, revision int64, content, still []byte) (written bool, err error) {
	if err := os.MkdirAll(revisionDir(root), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp.*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(content)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return false, err
	}
	if a.beforeClaim != nil {
		a.beforeClaim()
	}
	if claimed, err := a.claim(root, revision); err != nil || !claimed {
		return false, err
	}
	if still != nil {
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, still) {
			return false, err
		}
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return false, err
	}
	a.bump(root)
	return true, nil
}

// revisions gives the clone's revision, the highest numeric name in its folder, 0 when there is
// none, and the other numeric names.
func revisions(root string) (highest int64, others []int64, err error) {
	entries, err := os.ReadDir(revisionDir(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, nil, err
	}
	var all []int64
	for _, e := range entries {
		if n, err := strconv.ParseInt(e.Name(), 10, 64); err == nil && n >= 0 {
			all = append(all, n)
		}
	}
	if len(all) == 0 {
		return 0, nil, nil
	}
	slices.Sort(all)
	return all[len(all)-1], all[:len(all)-1], nil
}

func revisionName(root string, n int64) string {
	return filepath.Join(revisionDir(root), strconv.FormatInt(n, 10))
}

// create makes the name of a revision if nobody has it.
func create(root string, n int64) (bool, error) {
	f, err := os.OpenFile(revisionName(root, n), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

// claim takes the revision right above the one that was read, so that of two writers that read it
// one lands. A first revision is the time in seconds and has to stand alone.
func (a Tasks) claim(root string, read int64) (bool, error) {
	highest, _, err := revisions(root)
	if err != nil || highest != read {
		return false, err
	}
	next := read + 1
	if read == 0 {
		next = a.now().Unix()
	}
	if made, err := create(root, next); err != nil || !made {
		return false, err
	}
	highest, others, err := revisions(root)
	if err != nil {
		return false, err
	}
	if highest != next {
		return false, os.Remove(revisionName(root, next))
	}
	return read != 0 || len(others) == 0, nil
}

// How many names below a claim Jig leaves, and how many claims it tries.
const (
	revisionsKept = 16
	bumpTries     = 64
)

// bump raises the revision once more after the write has landed, for a reader that came between
// the claim and the write, and clears old names. The write stands whether or not it can.
func (a Tasks) bump(root string) {
	for range bumpTries {
		highest, others, err := revisions(root)
		if err != nil {
			return
		}
		next := highest + 1
		if highest == 0 {
			next = a.now().Unix()
		} else {
			others = append(others, highest)
		}
		made, err := create(root, next)
		if err != nil {
			return
		}
		if !made {
			continue
		}
		if now, _, err := revisions(root); err == nil && now > next+revisionsKept {
			// This name had been claimed and cleared before.
			_ = os.Remove(revisionName(root, next))
			continue
		}
		cleared := 0
		for _, n := range others {
			if n < next-revisionsKept && cleared < revisionsKept {
				_ = os.Remove(revisionName(root, n))
				cleared++
			}
		}
		return
	}
}
