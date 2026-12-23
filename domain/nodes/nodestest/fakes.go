package nodestest

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Contents keeps the bytes of artifacts in memory.
type Contents struct {
	mu  sync.Mutex
	all map[string][]byte
}

func (c *Contents) Put(_ context.Context, b []byte) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.all == nil {
		c.all = map[string][]byte{}
	}
	d := artifacts.Digest(b)
	c.all[d] = slices.Clone(b)
	return d, nil
}

func (c *Contents) Get(_ context.Context, d string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.all[d]; ok {
		return slices.Clone(b), nil
	}
	return nil, nodes.ErrNotFound
}

// Tasks are task folders in memory, the same for every root.
type Tasks struct {
	// Writing is called before a state is written.
	Writing func()

	mu  sync.Mutex
	all map[string]nodes.TaskFiles
	// queue holds the queued tasks in the order they were filed, why says which are held back.
	queue    []queued
	why      map[string]string
	waits    map[string][]string
	queueErr error
	refused  map[string]error
	// unstartable is what a start of a task is refused with.
	unstartable map[string]error
	revision    int64
	asked       map[string]bool
	alter       func(string, *nodes.Queue)
}

type queued struct {
	id       string
	priority int
}

// Check refuses an id that has a task already.
func (t *Tasks) Check(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.all[n.ID]; ok {
		return nodes.ErrTaskExists
	}
	return nil
}

func (t *Tasks) Create(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.all == nil {
		t.all = map[string]nodes.TaskFiles{}
	}
	t.all[n.ID] = nodes.TaskFiles{Brief: []byte("# " + n.Title + "\n"), Class: n.Class, Status: "active"}
	return nil
}

func (t *Tasks) Read(_, id string) (nodes.TaskFiles, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.refused[id]; err != nil {
		return nodes.TaskFiles{}, err
	}
	if f, ok := t.all[id]; ok {
		return f, nil
	}
	return nodes.TaskFiles{}, nodes.ErrNotFound
}

func (t *Tasks) SetState(_, id, key, value, _ string) error {
	if t.Writing != nil {
		t.Writing()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	switch key {
	case "class":
		f.Class = process.Class(value)
	case "status":
		f.Status = value
	}
	t.all[id] = f
	return nil
}

func (t *Tasks) List(string) ([]nodes.TaskInfo, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []nodes.TaskInfo
	for id, f := range t.all {
		title, _, _ := strings.Cut(strings.TrimPrefix(string(f.Brief), "# "), "\n")
		out = append(out, nodes.TaskInfo{ID: id, Title: title, Class: f.Class, Status: f.Status})
	}
	slices.SortFunc(out, func(a, b nodes.TaskInfo) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

func (t *Tasks) Queue(root string) (nodes.Queue, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.queueErr != nil {
		return nodes.Queue{}, t.queueErr
	}
	ordered := slices.Clone(t.queue)
	// None goes after 5.
	rank := func(p int) int {
		if p == nodes.NoPriority {
			return 6
		}
		return p
	}
	slices.SortStableFunc(ordered, func(a, b queued) int { return rank(a.priority) - rank(b.priority) })
	out := nodes.Queue{Revision: t.revision}
	for n, q := range ordered {
		f := t.all[q.id]
		item := nodes.Queued{ID: q.id, Class: f.Class, Level: "-", Priority: "-", Position: strconv.Itoa(100 * (n + 1)), Rank: n + 1, Count: len(ordered)}
		if q.priority != nodes.NoPriority {
			item.Priority = strconv.Itoa(q.priority)
		}
		switch why := t.why[q.id]; {
		case why != "":
			item.Hold, item.Why = nodes.HoldPaused, why
		case t.asked[q.id]:
			item.Hold, item.Why = nodes.HoldPaused, "a pause was asked for"
		case f.Status != "active":
			item.Hold, item.Why = nodes.HoldClosed, "its status is "+f.Status
		}
		out.Items = append(out.Items, item)
	}
	if t.alter != nil {
		t.alter(root, &out)
	}
	return out, nil
}

func (t *Tasks) Enqueue(_, id string, priority int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.all[id]; !ok {
		return nodes.ErrNotFound
	}
	t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return q.id == id })
	t.queue = append(t.queue, queued{id, priority})
	t.revision++
	return nil
}

// MayStart refuses, as the adapter does, a task that is not there or not active, and what
// RefuseStart says.
func (t *Tasks) MayStart(_, id string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.unstartable[id]; err != nil {
		return err
	}
	f, ok := t.all[id]
	switch {
	case !ok:
		return nodes.ErrNotFound
	case f.Status != "active":
		return fmt.Errorf("%w: the status of %s is %q in Jig", nodes.ErrRefused, id, f.Status)
	}
	return nil
}

// MayStartNew refuses what RefuseStart says of the new task's id.
func (t *Tasks) MayStartNew(_ string, n nodes.NewTask) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.unstartable[n.ID]
}

// RefuseStart makes a start of the task fail with err, until it is nil again.
func (t *Tasks) RefuseStart(id string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.unstartable == nil {
		t.unstartable = map[string]error{}
	}
	t.unstartable[id] = err
}

// ChangeQueue refuses what the adapter refuses of an edit, an unknown task, a stale revision, a
// wait and a pause. It keeps no order, and Queue shows no waits.
func (t *Tasks) ChangeQueue(_ string, c nodes.QueueChange) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c.Revision != nil && *c.Revision != t.revision {
		return nodes.ErrFileChanged
	}
	id, on := strings.TrimPrefix(c.Ref, "task:"), strings.TrimPrefix(c.On, "task:")
	switch c.Op {
	case "move", "depend", "request":
		if _, ok := t.all[id]; !ok {
			return nodes.ErrNotFound
		}
	}
	switch c.Op {
	case "move":
	case "depend":
		// Itself, or a cycle.
		if t.reaches(on, id) {
			return nodes.ErrRefused
		}
		if t.waits == nil {
			t.waits = map[string][]string{}
		}
		t.waits[id] = append(t.waits[id], on)
	case "undepend":
		n := slices.Index(t.waits[id], on)
		if n < 0 {
			return nodes.ErrNotFound
		}
		t.waits[id] = slices.Delete(t.waits[id], n, n+1)
	case "request":
		if t.asked[id] {
			return nodes.ErrRefused
		}
		if t.asked == nil {
			t.asked = map[string]bool{}
		}
		t.asked[id] = true
	case "cancel":
		if !t.asked[id] {
			return nodes.ErrNotFound
		}
		delete(t.asked, id)
	case "remove":
		if !slices.ContainsFunc(t.queue, func(q queued) bool { return q.id == id }) {
			return nodes.ErrNotFound
		}
		t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return q.id == id })
	default:
		return nodes.ErrRefused
	}
	t.revision++
	return nil
}

// reaches reports whether to is from itself or something from waits for. The lock is held.
func (t *Tasks) reaches(from, to string) bool {
	return from == to || slices.ContainsFunc(t.waits[from], func(on string) bool { return t.reaches(on, to) })
}

// Prune takes out the queued tasks that are consolidated.
func (t *Tasks) Prune(_ string, dry bool, revision *int64) (nodes.Pruned, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if revision != nil && *revision != t.revision {
		return nodes.Pruned{}, nodes.ErrFileChanged
	}
	var out nodes.Pruned
	for _, q := range t.queue {
		if t.all[q.id].Status == "consolidated" {
			out.Removed = append(out.Removed, nodes.PrunedItem{Ref: "task:" + q.id, Status: "consolidated"})
		}
	}
	if !dry && len(out.Removed) > 0 {
		t.queue = slices.DeleteFunc(t.queue, func(q queued) bool { return t.all[q.id].Status == "consolidated" })
		t.revision++
	}
	return out, nil
}

// Alter changes every answer of Queue from now on, for what the fake does not keep: levels, waits,
// hotfixes. It is given the root of the project asked about.
func (t *Tasks) Alter(alter func(root string, q *nodes.Queue)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.alter = alter
}

// MarkHotfix says that Jig runs a task on its hotfix route.
func (t *Tasks) MarkHotfix(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.all[id]
	f.Hotfix = true
	t.all[id] = f
}

// Hold says why a queued task is not to be taken; "" lets it be taken again.
func (t *Tasks) Hold(id, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.why == nil {
		t.why = map[string]string{}
	}
	t.why[id] = why
}

// FailQueue makes every read of the queue fail with err, until it is nil again.
func (t *Tasks) FailQueue(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.queueErr = err
}

// FailRead makes every read of a task fail with err, until it is nil again.
func (t *Tasks) FailRead(id string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.refused == nil {
		t.refused = map[string]error{}
	}
	t.refused[id] = err
}
