package tools

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

type newTask struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Goal       string  `json:"goal"`
	Scope      *string `json:"scope"`
	Acceptance *string `json:"acceptance"`
	Notes      *string `json:"notes"`
	Depth      string  `json:"depth"`
	Priority   *int    `json:"priority"`
	After      []struct {
		Task   string `json:"task"`
		Reason string `json:"reason"`
	} `json:"after"`
	Existing bool `json:"existing"`
}

// filed is the task as the batch files it: the sections of its brief follow the goal.
func (t newTask) filed() nodes.Filed {
	goal := strings.TrimSpace(t.Goal)
	for _, s := range []struct {
		name string
		body *string
	}{{"Scope", t.Scope}, {"Acceptance", t.Acceptance}, {"Notes", t.Notes}} {
		if s.body != nil && strings.TrimSpace(*s.body) != "" {
			goal += "\n\n## " + s.name + "\n\n" + strings.TrimSpace(*s.body)
		}
	}
	priority := nodes.NoPriority
	if t.Priority != nil {
		priority = *t.Priority
	}
	out := nodes.Filed{Task: nodes.NewTask{ID: t.ID, Title: strings.TrimSpace(t.Title), Goal: goal, Depth: process.Depth(t.Depth)}, Priority: priority, Existing: t.Existing}
	for _, w := range t.After {
		out.After = append(out.After, nodes.After{Task: w.Task, Reason: w.Reason})
	}
	return out
}

func (c call) fileTasks() (any, error) {
	var in struct {
		Tasks []newTask `json:"tasks"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	batch, ids := []nodes.Filed{}, []string{}
	for _, t := range in.Tasks {
		batch, ids = append(batch, t.filed()), append(ids, t.ID)
	}
	if err := c.h.Acts.File(c.ctx, c.own.ID, batch); err != nil {
		return nil, err
	}
	return map[string]any{"queued": ids}, nil
}

func (c call) editTask() (any, error) {
	var in struct {
		Task       string  `json:"task"`
		Digest     string  `json:"digest"`
		Title      *string `json:"title"`
		Goal       *string `json:"goal"`
		Scope      *string `json:"scope"`
		Acceptance *string `json:"acceptance"`
		Notes      *string `json:"notes"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	edit := nodes.BriefEdit{Title: in.Title, Goal: in.Goal, Scope: in.Scope, Acceptance: in.Acceptance, Notes: in.Notes}
	if err := c.h.Acts.Edit(c.ctx, c.own.ID, in.Task, edit, in.Digest); err != nil {
		return nil, err
	}
	return map[string]any{"edited": in.Task}, nil
}

// queueOps are the changes of the queue an agent makes. A pause of Jig and taking a task out are the
// person's.
var queueOps = []string{"move", "depend", "undepend"}

func (c call) changeQueue() (any, error) {
	var in struct {
		Op       string `json:"op"`
		Task     string `json:"task"`
		Revision *int64 `json:"revision"`
		Priority *int   `json:"priority"`
		Place    string `json:"place"`
		Anchor   string `json:"anchor"`
		On       string `json:"on"`
		Reason   string `json:"reason"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	if !slices.Contains(queueOps, in.Op) {
		return nil, fmt.Errorf("%w: an agent changes the queue by %s alone", nodes.ErrRefused, strings.Join(queueOps, ", "))
	}
	if in.Revision == nil {
		return nil, fmt.Errorf("%w: give the revision that `queue` gave", nodes.ErrRefused)
	}
	q, err := c.h.Acts.Engine.Queue(c.ctx, c.own.ID)
	if err != nil {
		return nil, err
	}
	// A move or a wait of a task that is not queued would put it in: what a person keeps out of the
	// queue stays out. The revision holds what is seen here until the write.
	named := []string{in.Task}
	if in.Op == "move" && (in.Place == "before" || in.Place == "after") {
		named = append(named, in.Anchor)
	}
	if in.Op == "depend" {
		named = append(named, in.On)
	}
	for _, id := range named {
		if !slices.ContainsFunc(q.Items, func(i nodes.Queued) bool { return i.ID == id }) {
			return nil, fmt.Errorf("%w: %q is not a task in the queue", nodes.ErrRefused, id)
		}
	}
	edit := nodes.QueueChange{Op: in.Op, Ref: "task:" + in.Task, Place: in.Place, Priority: in.Priority, Reason: in.Reason, Revision: in.Revision}
	if in.Anchor != "" {
		edit.Anchor = "task:" + in.Anchor
	}
	if in.On != "" {
		edit.On = "task:" + in.On
	}
	if in.Op == "move" && in.Place == "" {
		return nil, fmt.Errorf("%w: a move names its place: top, bottom, before or after", nodes.ErrRefused)
	}
	if err := c.h.Acts.ChangeQueue(c.ctx, c.own.ID, edit); errors.Is(err, nodes.ErrFileChanged) {
		return nil, fmt.Errorf("%w: the queue changed since revision %s: call `queue` again", nodes.ErrRefused, strconv.FormatInt(*in.Revision, 10))
	} else if err != nil {
		return nil, err
	}
	return map[string]any{"changed": in.Task}, nil
}

func (c call) startTask() (any, error) {
	var in struct {
		Task string `json:"task"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	if in.Task == "next" {
		q, err := c.h.Acts.Engine.Queue(c.ctx, c.own.ID)
		if err != nil {
			return nil, err
		}
		advice := q.Next()
		if advice.Next == nil {
			return nil, fmt.Errorf("%w: there is no next task: %s", nodes.ErrRefused, advice.Reason)
		}
		in.Task = advice.Next.ID
	}
	run, err := c.h.Acts.Start(c.ctx, c.own.ID, in.Task, acts.Way{})
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": in.Task, "run": run.ID, "page": c.page(run.ID)}, nil
}

func (c call) smallFix() (any, error) {
	var in struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Goal     string `json:"goal"`
		Notes    string `json:"notes"`
		Existing bool   `json:"existing"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	if !in.Existing && strings.TrimSpace(in.Goal) == "" {
		return nil, fmt.Errorf("%w: say in goal what to change and where", nodes.ErrRefused)
	}
	title := cmp.Or(strings.TrimSpace(in.Title), in.ID)
	task := newTask{ID: in.ID, Title: title, Goal: in.Goal, Notes: &in.Notes}.filed().Task
	task.Class = process.T0
	run, err := c.h.Acts.Fix(c.ctx, c.own.ID, task, in.Existing)
	if errors.Is(err, nodes.ErrTaskSaved) {
		return nil, fmt.Errorf("the task %s was made and not started or queued: tell the person why and ask what to do (small_fix with existing starts it): %w", in.ID, err)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": in.ID, "run": run.ID, "page": c.page(run.ID)}, nil
}

// acted answers an action on a run, with its page where only the person goes on.
func (c call) acted(run string, err error) (any, error) {
	if errors.Is(err, nodes.ErrPersonsPause) {
		return nil, fmt.Errorf("%w: %s", err, c.page(run))
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"run": run, "page": c.page(run)}, nil
}

type runAction struct {
	Run    string `json:"run"`
	Reason string `json:"reason"`
}

func (c call) pauseRun() (any, error) {
	var in runAction
	if err := c.read(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, fmt.Errorf("%w: say why the run is paused", nodes.ErrRefused)
	}
	return c.acted(in.Run, c.h.Acts.Pause(c.ctx, c.own.ID, in.Run, in.Reason))
}

func (c call) resumeRun() (any, error) {
	var in struct {
		runAction
		Node string `json:"node"`
		Stop int64  `json:"stop"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	var at *acts.Named
	if in.Node != "" || in.Stop != 0 {
		at = &acts.Named{Node: in.Node, Stop: in.Stop}
	}
	return c.acted(in.Run, c.h.Acts.Resume(c.ctx, c.own.ID, in.Run, in.Reason, at))
}

func (c call) stopStage() (any, error) {
	var in struct {
		runAction
		Attempt string `json:"attempt"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	return c.acted(in.Run, c.h.Acts.Stop(c.ctx, c.own.ID, in.Run, in.Attempt, in.Reason))
}
