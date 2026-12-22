package nodestest

import (
	"context"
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
