package tools

import (
	"fmt"
	"maps"
	"slices"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// finishedShown is how many finished runs `runs` gives beside the unfinished ones.
const finishedShown = 20

type target struct {
	Project string `json:"project"`
}

// errOwnOnly refuses a reading of another project from a conversation.
var errOwnOnly = fmt.Errorf("%w: A conversation reads its own project only", nodes.ErrRefused)

// of is the project a reading is of: the one named, or the session's. A conversation is of one
// project, found by its id.
func (c call) of(named string) (nodes.Project, error) {
	if c.only != "" && named != "" && named != c.only {
		return nodes.Project{}, errOwnOnly
	}
	if c.only != "" && c.own.ID == "" {
		named = c.only
	}
	if named == "" {
		return c.own, nil
	}
	all, err := c.h.all(c.ctx)
	if err != nil {
		return nodes.Project{}, err
	}
	i := slices.IndexFunc(all, func(p nodes.Project) bool { return p.ID == named })
	if i < 0 {
		return nodes.Project{}, fmt.Errorf("%w: there is no project %s", nodes.ErrNotFound, named)
	}
	return all[i], nil
}

type projectLine struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Autopilot string `json:"autopilot"`
	Suspended string `json:"suspended,omitempty"`
	// Unfinished are its runs that have not ended, Waiting how many things wait for the person, as
	// the list of `waiting` counts them: it may be more than Unfinished.
	Unfinished int `json:"unfinished"`
	Waiting    int `json:"waiting"`
}

func (c call) projects() (any, error) {
	if err := c.read(&struct{}{}); err != nil {
		return nil, err
	}
	out := []projectLine{}
	err := c.h.Acts.Engine.Store.Read(c.ctx, func(tx nodes.Tx) error {
		list, err := tx.Projects()
		if err != nil {
			return err
		}
		for _, p := range list {
			if c.only != "" && p.ID != c.only {
				continue
			}
			line := projectLine{ID: p.ID, Path: p.Path, Autopilot: string(p.Autopilot), Suspended: p.Suspended}
			runs, err := tx.Runs(nodes.RunFilter{Project: p.ID})
			if err != nil {
				return err
			}
			for _, r := range runs {
				if !r.Status.Finished() {
					line.Unfinished++
				}
			}
			waits, err := acts.ForPerson(tx, p.ID)
			if err != nil {
				return err
			}
			line.Waiting = waits.Count()
			out = append(out, line)
		}
		return nil
	})
	return map[string]any{"projects": out}, err
}

type queueLine struct {
	Task     string   `json:"task"`
	Title    string   `json:"title"`
	Priority string   `json:"priority"`
	Level    string   `json:"level,omitempty"`
	Waits    []string `json:"waits,omitempty"`
	Hold     string   `json:"hold,omitempty"`
	Why      string   `json:"why,omitempty"`
	Run      string   `json:"run,omitempty"`
	// URL, Do and LeftRun are of the task's pull request that Reel stopped leading: its address, what the
	// person can do where they are waited for, and the run it is of.
	URL     string `json:"url,omitempty"`
	Do      string `json:"do,omitempty"`
	LeftRun string `json:"leftRun,omitempty"`
}

// left writes on a line the pull request of its task that Reel stopped leading. A paused task keeps
// its hold, and says that first.
func (l *queueLine) left(p acts.LeftBy) {
	l.URL, l.LeftRun = urlOf(p.URL), p.Run
	if p.Waits || p.Looks {
		l.Do = p.Do
	}
	if l.Hold != string(nodes.HoldPaused) {
		l.Hold, l.Why = string(nodes.HoldInProgress), p.Says()
	} else if l.Why == "" {
		l.Why = p.Says()
	} else {
		l.Why += "; " + p.Says()
	}
}

// urlOf is the address of a left pull request, which is never left out.
func urlOf(url string) string {
	if url == "" {
		return "no data"
	}
	return url
}

// told is the reason as a tool gives it: of an unknown outcome whose record holds no cause, the bare word
// says nothing.
func told(need, reason string) string {
	if need == string(nodes.NeedUnknown) && reason == need {
		return "no data: the record does not say why"
	}
	return reason
}

func (c call) queue() (any, error) {
	var in target
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.of(in.Project)
	if err != nil {
		return nil, err
	}
	q, err := c.h.Acts.Engine.Queue(c.ctx, p.ID)
	if err != nil {
		return nil, err
	}
	var left map[string]acts.LeftBy
	if err := c.h.Acts.Engine.Store.Read(c.ctx, func(tx nodes.Tx) (err error) {
		left, err = acts.LeftPulls(tx, p.ID)
		return err
	}); err != nil {
		return nil, err
	}
	items, beside := []queueLine{}, []queueLine{}
	for _, i := range q.Items {
		line := queueLine{Task: i.ID, Title: i.Title, Priority: i.Priority, Hold: string(i.Hold), Why: i.Why, Run: i.Run}
		if i.Level != "-" {
			line.Level = i.Level
		}
		for _, w := range i.Waits {
			line.Waits = append(line.Waits, w.On+" ("+w.State+"): "+w.Reason)
		}
		// As the queue page: a task that runs says nothing of an earlier pull request, and of one that
		// is over it stands beside the queue.
		if pull, ok := left[i.ID]; ok && !i.Finished {
			if i.Run == "" {
				line.left(pull)
			}
			delete(left, i.ID)
		}
		items = append(items, line)
	}
	for _, task := range slices.Sorted(maps.Keys(left)) {
		line := queueLine{Task: task, Priority: "-"}
		line.left(left[task])
		beside = append(beside, line)
	}
	next, none := "", ""
	if advice := q.Next(); advice.Next != nil {
		next = advice.Next.ID
	} else {
		none = advice.Reason
	}
	return map[string]any{"project": p.ID, "revision": q.Revision, "items": items, "next": next, "noNextBecause": none, "activeNotQueued": q.NotQueued, "leftNotQueued": beside}, nil
}

type runLine struct {
	ID     string `json:"id"`
	Task   string `json:"task"`
	Status string `json:"status"`
	Mode   string `json:"mode"`
	// Fix says that the run is a small fix: by hand, in a tree of Reel's own.
	Fix bool `json:"fix,omitempty"`
	// Stage is the one an unfinished run stands at.
	Stage  string `json:"stage,omitempty"`
	Need   string `json:"need,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func (c call) runs() (any, error) {
	var in target
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.of(in.Project)
	if err != nil {
		return nil, err
	}
	out, finished := []runLine{}, 0
	err = c.h.Acts.Engine.Store.Read(c.ctx, func(tx nodes.Tx) error {
		all, err := tx.Runs(nodes.RunFilter{Project: p.ID})
		if err != nil {
			return err
		}
		// Newest first.
		for _, r := range slices.Backward(all) {
			line := runLine{ID: r.ID, Task: r.Task, Status: string(r.Status), Mode: string(r.Mode), Fix: r.Fix, Need: string(r.Need)}
			reason, err := acts.ReasonOf(tx, r)
			if err != nil {
				return err
			}
			line.Reason = told(line.Need, reason)
			if r.Status.Finished() {
				if finished == finishedShown {
					continue
				}
				finished++
			} else {
				made, err := tx.Nodes(r.ID)
				if err != nil {
					return err
				}
				if len(made) > 0 {
					line.Stage = made[len(made)-1].Stage
				}
			}
			out = append(out, line)
		}
		return nil
	})
	return map[string]any{"project": p.ID, "runs": out}, err
}

func (c call) viewRun() (any, error) {
	var in struct {
		target
		Run string `json:"run"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.of(in.Project)
	if err != nil {
		return nil, err
	}
	view, err := acts.Read(c.ctx, c.h.Acts.Engine.Store, c.h.Acts.Engine.Content, p.ID, in.Run)
	if err != nil {
		return nil, err
	}
	if w := view.Waiting; w != nil {
		w.Reason = told(w.Need, w.Reason)
	}
	c.own = p
	return struct {
		acts.View
		Page string `json:"page"`
	}{view, c.page(view.ID)}, nil
}

func (c call) task() (any, error) {
	var in struct {
		target
		Task string `json:"task"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.of(in.Project)
	if err != nil {
		return nil, err
	}
	files, err := c.h.Acts.Engine.Tasks.Read(p.Path, in.Task)
	if err != nil {
		return nil, err
	}
	// A brief can hold what a person pasted: a key in it goes to no model.
	if kinds := artifacts.FindSecrets(files.Brief); len(kinds) > 0 {
		return nil, fmt.Errorf("%w: the brief holds what looks like a secret, so it is not given to an agent", nodes.ErrRefused)
	}
	q, err := c.h.Acts.Engine.Queue(c.ctx, p.ID)
	if err != nil {
		return nil, err
	}
	var priority *string
	if i := slices.IndexFunc(q.Items, func(i nodes.Queued) bool { return i.ID == in.Task }); i >= 0 {
		priority = &q.Items[i].Priority
	}
	var runs []nodes.Run
	if err := c.h.Acts.Engine.Store.Read(c.ctx, func(tx nodes.Tx) (err error) {
		runs, err = tx.Runs(nodes.RunFilter{Project: p.ID, Task: in.Task})
		return err
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"task": in.Task, "class": files.Class, "status": files.Status, "queued": priority != nil, "priority": priority,
		"hadRun": len(runs) > 0, "brief": string(files.Brief), "digest": artifacts.Digest(files.Brief),
	}, nil
}

// specsOf are the specifications of a project's default branch with what stands of each.
func (c call) specsOf(named string) (lead.Specs, []nodes.Spec, map[string]any, error) {
	var read lead.Specs
	p, err := c.of(named)
	if err != nil {
		return read, nil, nil, err
	}
	if c.h.Specs == nil {
		return read, nil, nil, fmt.Errorf("%w: this Reel cannot read the specifications here", nodes.ErrRefused)
	}
	if read, err = c.h.Specs(c.ctx, p.ID); err != nil {
		return read, nil, nil, err
	}
	specs, err := c.h.Acts.Engine.Specs(c.ctx, p.ID, read.Files)
	at := map[string]any{"commit": read.Commit}
	if read.Stale {
		at["stale"] = read.Why
	}
	return read, specs, at, err
}

type specLine struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	// Epic says that an open epic holds the progress, so nothing here counts it.
	Epic bool `json:"epic,omitempty"`
}

func (c call) specs() (any, error) {
	var in target
	if err := c.read(&in); err != nil {
		return nil, err
	}
	_, specs, out, err := c.specsOf(in.Project)
	if err != nil {
		return nil, err
	}
	lines := []specLine{}
	for _, s := range specs {
		line := specLine{ID: s.ID, Title: s.Title, Epic: s.Epic}
		for _, phase := range s.Phases {
			line.Done, line.Total = line.Done+phase.Done, line.Total+phase.Total
		}
		lines = append(lines, line)
	}
	out["specs"] = lines
	return out, nil
}

func (c call) spec() (any, error) {
	var in struct {
		target
		Spec string `json:"spec"`
		Text bool   `json:"text"`
		// Phase asks for one phase's text alone, so that a long roadmap is not read whole.
		Phase *int `json:"phase"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	read, specs, out, err := c.specsOf(in.Project)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(specs, func(s nodes.Spec) bool { return s.ID == in.Spec })
	if i < 0 {
		return nil, fmt.Errorf("%w: there is no specification %s", nodes.ErrNotFound, in.Spec)
	}
	s := specs[i]
	type item struct {
		Title string `json:"title"`
		Task  string `json:"task,omitempty"`
		Done  bool   `json:"done"`
		Wave  int    `json:"wave"`
		Next  string `json:"next,omitempty"`
		Run   string `json:"run,omitempty"`
		// Status is what Jig's files say of the filed task.
		Status string `json:"status,omitempty"`
	}
	type phase struct {
		Title string `json:"title"`
		Items []item `json:"items"`
	}
	phases := []phase{}
	for _, p := range s.Phases {
		line := phase{Title: p.Title, Items: []item{}}
		for _, i := range p.Items {
			line.Items = append(line.Items, item{Title: i.Title, Task: i.Task, Done: i.Done, Wave: i.Wave, Next: i.Next, Run: string(i.Run), Status: i.Standing.Status})
		}
		phases = append(phases, line)
	}
	out["id"], out["title"], out["summary"], out["phases"], out["waves"] = s.ID, s.Title, s.Summary, phases, s.Waves
	switch {
	case in.Phase != nil:
		files, err := specText(read, s.ID)
		if err != nil {
			return nil, err
		}
		text, err := jigformat.ParseRoadmap([]byte(files["roadmap.md"])).PhaseText(*in.Phase)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", nodes.ErrNotFound, err)
		}
		out["phase_text"] = text
	case in.Text:
		files, err := specText(read, s.ID)
		if err != nil {
			return nil, err
		}
		out["files"] = files
	}
	return out, nil
}

// specText are the files of a specification as the commit holds them, those it holds.
func specText(read lead.Specs, id string) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range read.Files {
		if f.ID != id {
			continue
		}
		for name, content := range map[string][]byte{"spec.md": f.Spec, "roadmap.md": f.Roadmap} {
			if content == nil {
				continue
			}
			// As a brief: a key somebody pasted goes to no model.
			if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
				return nil, fmt.Errorf("%w: %s holds what looks like a secret, so it is not given to an agent", nodes.ErrRefused, name)
			}
			out[name] = string(content)
		}
	}
	return out, nil
}
