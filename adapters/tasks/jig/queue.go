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
	"time"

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

// Queue is the tasks of the queue, in the order Jig advises them.
func (a Tasks) Queue(root string) ([]nodes.Queued, error) {
	q, _, err := readQueue(root)
	if err != nil {
		return nil, err
	}
	folders := map[string]bool{}
	entries, err := os.ReadDir(tasksDir(root))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		// The exact names: a case-insensitive disk would open "a" for "A".
		folders[e.Name()] = taskID.MatchString(e.Name())
	}
	// state is what a task's files say, and false when it cannot be had.
	state := func(id string) (*jigformat.Flat, bool) {
		if !folders[id] {
			return nil, false
		}
		b, err := os.ReadFile(filepath.Join(tasksDir(root), id, stateFile))
		return jigformat.ParseFlat(b), err == nil
	}
	finished := func(ref string) bool {
		id, task := strings.CutPrefix(ref, "task:")
		s, ok := state(id)
		return task && ok && value(s, "status") == "consolidated"
	}
	asked := map[string]bool{}
	for _, r := range q.Requests() {
		asked[r.Ref] = asked[r.Ref] || r.Kind == "pause"
	}
	ttl, err := busyTTL(root)
	if err != nil {
		return nil, err
	}
	var out []nodes.Queued
	for _, item := range q.Ordered() {
		id, task := strings.CutPrefix(item.Ref, "task:")
		if !task {
			continue
		}
		queued := nodes.Queued{ID: id}
		s, ok := state(id)
		brief, err := []byte(nil), error(nil)
		if ok {
			brief, err = os.ReadFile(filepath.Join(tasksDir(root), id, briefFile))
		}
		switch {
		case !ok || err != nil:
			queued.Why = "there is no task folder that can be read"
		case value(s, "status") != "active":
			queued.Why = "its status is " + value(s, "status")
		case value(s, "paused") == "true":
			queued.Why = "it is paused"
		case asked[item.Ref]:
			queued.Why = "a pause was asked for"
		case value(s, "branch") != "" || value(s, "base_commit") != "":
			queued.Why = "it was started in Jig"
		case a.held(root, id, ttl):
			queued.Why = "a session of Jig works on it"
		case !hasGoal(brief):
			queued.Why = "it has no goal yet"
		case strings.HasPrefix(id, "release-notes-") || value(s, "notes_through") != "":
			queued.Why = "it is a release"
		case item.Level != "-":
			queued.Why = "it stands on an epic"
		}
		for _, dep := range q.Deps() {
			if queued.Why == "" && dep.Ref == item.Ref && !finished(dep.On) {
				queued.Why = "it waits for " + dep.On
			}
		}
		if ok {
			queued.Class = classOf(value(s, "class"))
		}
		out = append(out, queued)
	}
	return out, nil
}

// busyTTL is how long a session's record holds a task. A person may set it in their
// .ai/config.local.yaml too, which Reel does not read: it may hold their tokens. So the project's
// own file counts, or Jig's default.
func busyTTL(root string) (time.Duration, error) {
	b, err := os.ReadFile(filepath.Join(root, ".ai", "config.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return jigformat.BusyTTL(b), err
}

// sessionName is Jig's grammar of the name a record is kept under. A temporary of a write under
// way begins with a dot, so it is none.
var sessionName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// held reports whether a session of Jig works on the task. As Jig does it: the age of a record is
// that of its file, in whole seconds, and what cannot be listed holds nothing while a record that
// cannot be read holds.
func (a Tasks) held(root, id string, ttl time.Duration) bool {
	dir := filepath.Join(root, ".ai", "runtime", "taken", id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	now := a.Now().Unix()
	for _, e := range entries {
		if !sessionName.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || now-info.ModTime().Unix() > int64(ttl/time.Second) {
			continue
		}
		if record, err := os.ReadFile(path); err != nil || !jigformat.Ended(record) {
			return true
		}
	}
	return false
}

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

// writeTries is how often a write is made again when the queue changed under it.
const writeTries = 5

// Enqueue files a task in the queue, on the level Jig's queue set would give it: a task that is
// queued elsewhere moves there.
func (a Tasks) Enqueue(root, id string, priority int) error {
	if priority < 0 || priority > 5 {
		return fmt.Errorf("%w: a priority is 0 to 5, not %d", nodes.ErrRefused, priority)
	}
	dir, err := filed(root, id)
	if err != nil {
		return err
	}
	level, err := levelOf(root, dir)
	if err != nil {
		return err
	}
	for range writeTries {
		written, err := a.enqueue(root, "task:"+id, level, strconv.Itoa(priority))
		if err != nil || written {
			return err
		}
	}
	return fmt.Errorf("%w: %s", nodes.ErrFileChanged, queuePath(root))
}

// levelOf is where a task stands in the queue: on the open epic of the specification its brief
// names, and on the top level otherwise. What Jig would refuse is refused.
func levelOf(root, dir string) (string, error) {
	brief, err := os.ReadFile(filepath.Join(dir, briefFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "-", nil
	}
	if err != nil {
		return "", err
	}
	spec, conflict := jigformat.SpecLink(brief)
	if conflict {
		return "", fmt.Errorf("%w: the task links to more than one specification; keep one Spec: line", nodes.ErrRefused)
	}
	if spec == "" {
		return "-", nil
	}
	roadmap, err := os.ReadFile(filepath.Join(root, ".ai", "specs", spec, "roadmap.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return "-", nil
	}
	if err != nil {
		return "", err
	}
	open, conflict := jigformat.OpenEpic(roadmap)
	switch {
	case conflict:
		return "", fmt.Errorf("%w: the specification %s declares more than one epic; keep one Epic: line", nodes.ErrRefused, spec)
	case open:
		return "epic:" + spec, nil
	}
	return "-", nil
}

// enqueue is one try. It reports false when somebody wrote in the meantime, and nothing was
// changed.
func (a Tasks) enqueue(root, ref, level, priority string) (written bool, err error) {
	// The revision first: a write that lands after it is seen by the claim.
	revision, _, err := revisions(root)
	if err != nil {
		return false, err
	}
	q, before, err := readQueue(root)
	if err != nil {
		return false, err
	}
	if err := q.Put(ref, level, priority); err != nil {
		return false, err
	}
	if bytes.Equal(q.Bytes(), before) {
		return true, nil
	}
	if err := os.MkdirAll(revisionDir(root), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(queuePath(root)), "queue.tmp.*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(q.Bytes())
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Sync(), tmp.Close()); err != nil {
		return false, err
	}
	if a.beforeClaim != nil {
		a.beforeClaim()
	}
	if claimed, err := a.claim(root, revision); err != nil || !claimed {
		return false, err
	}
	if err := os.Rename(tmp.Name(), queuePath(root)); err != nil {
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
		next = a.Now().Unix()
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
			next = a.Now().Unix()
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
