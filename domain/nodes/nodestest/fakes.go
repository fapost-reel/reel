package nodestest

import (
	"context"
	"fmt"
	"slices"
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
	queueErr error
	refused  map[string]error
	// unstartable is what a start of a task is refused with.
	unstartable map[string]error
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
	if key == "class" {
		f.Class = process.Class(value)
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

func (t *Tasks) Queue(string) ([]nodes.Queued, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.queueErr != nil {
		return nil, t.queueErr
	}
	ordered := slices.Clone(t.queue)
	slices.SortStableFunc(ordered, func(a, b queued) int { return a.priority - b.priority })
	var out []nodes.Queued
	for _, q := range ordered {
		f := t.all[q.id]
		why := t.why[q.id]
		if why == "" && f.Status != "active" {
			why = "its status is " + f.Status
		}
		out = append(out, nodes.Queued{ID: q.id, Class: f.Class, Why: why})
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
