package lead

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// A person's edits of a roadmap go the way their decisions on knowledge do: one commit, one branch and
// one pull request, as far as the project's level. What they saw is the items they chose, not the file.

// What is done with an item of a roadmap.
const (
	// MarkFile files a new task from an item, MarkLink names a task that is there, and MarkCheck
	// checks an item whose task has merged.
	MarkFile  = "file"
	MarkLink  = "link"
	MarkCheck = "check"
)

// RoadmapSet are a person's edits of the roadmap of one specification, sent at once.
type RoadmapSet struct {
	Spec  string
	Items []RoadmapMark
}

// RoadmapMark is one edit: the item as the person was shown it, and what they asked for.
type RoadmapMark struct {
	Handle, Text string
	Phase        int
	Checked      bool
	Task         string
	// Action is MarkFile, MarkLink or MarkCheck.
	Action string
	// New, Priority and After are of a task to be filed; its Spec is Reel's to write. Of After only
	// the tasks are read: the reasons are Reel's. A link reads Priority and After where the task it
	// names goes into the queue.
	New      *nodes.NewTask
	Priority int
	After    []nodes.After
	// Linked is the id of the task that is there, of a link.
	Linked string
}

// RoadmapMovedError names the items that are no longer what the person was shown.
type RoadmapMovedError struct{ Handles []string }

func (e *RoadmapMovedError) Error() string {
	return "the roadmap changed since it was read: " + strings.Join(e.Handles, ", ")
}

func (e *RoadmapMovedError) Is(target error) bool { return target == nodes.ErrFileChanged }

// TasksFiledError says that the tasks of a set are filed and its edits of the roadmap were not sent.
type TasksFiledError struct {
	IDs []string
	Err error
}

func (e *TasksFiledError) Error() string {
	what := "the task " + e.IDs[0] + " is filed and in the queue"
	if len(e.IDs) > 1 {
		what = "the tasks " + strings.Join(e.IDs, ", ") + " are filed and in the queue"
	}
	return what + "; the roadmap was not sent: " + e.Err.Error() + ". Link each to its item to send it again"
}

func (e *TasksFiledError) Unwrap() error { return e.Err }

var errNoRoadmap = fmt.Errorf("%w: this Reel sends no edits of a roadmap", nodes.ErrRefused)

// sendingFor holds the other sendings of a project's roadmaps back until the function it returns is
// called: tasks are filed before the set is recorded, so a second press waits instead of filing tasks
// that the record would then refuse.
func (l *Leader) sendingFor(project string) (done func()) {
	l.mu.Lock()
	if l.roadmapping == nil {
		l.roadmapping = map[string]*sync.Mutex{}
	}
	one := l.roadmapping[project]
	if one == nil {
		one = &sync.Mutex{}
		l.roadmapping[project] = one
	}
	l.mu.Unlock()
	one.Lock()
	return one.Unlock
}

func (l *Leader) roadmapSets(ctx context.Context, project string) (out []nodes.FileChange, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(project, nodes.RoadmapEdits)
		return err
	})
	return out, err
}

// blocked says why the roadmap of a specification is not Reel's to edit now, "" when it is: an open
// epic holds it, or its branch spec/<id> has work that main, the commit of the default branch the
// specification was read from, lacks. The forge is asked beyond the level commit.
func (l *Leader) blocked(ctx context.Context, p nodes.Project, to reach.Level, spec jigformat.SpecFiles, main string) (string, error) {
	return l.blockedAmong(ctx, p, to, spec, main, l.branchesBelow(ctx, p, to, "spec/"+spec.ID, ""))
}

// specBranches is what a reading asks about branches spec/<id>, each thing once and only when needed.
type specBranches struct {
	here, there func() ([]nodes.Tip, error)
	base        func() (string, error)
}

// branchesBelow asks about the branches of name and below; base is the default branch's, if known.
func (l *Leader) branchesBelow(ctx context.Context, p nodes.Project, to reach.Level, name, base string) specBranches {
	return specBranches{
		here: sync.OnceValues(func() ([]nodes.Tip, error) { return l.Engine.Source.BranchTips(ctx, p.Path, name) }),
		there: sync.OnceValues(func() ([]nodes.Tip, error) {
			if to == reach.Commit || l.Engine.Forge == nil {
				return nil, nil
			}
			return l.Engine.Forge.BranchTipsOnForge(ctx, p.Path, p.Account, name)
		}),
		base: sync.OnceValues(func() (string, error) {
			if base != "" {
				return base, nil
			}
			return l.Outbox.DefaultBranch(ctx, p.Path, p.Account)
		}),
	}
}

func (l *Leader) blockedAmong(ctx context.Context, p nodes.Project, to reach.Level, spec jigformat.SpecFiles, main string, asked specBranches) (string, error) {
	if state, conflict := jigformat.Epic(spec.Roadmap); state == "open" || conflict {
		return "an open epic holds the roadmap of " + spec.ID + ": its progress is on the epic's branch", nil
	}
	branch := "spec/" + spec.ID
	cannot := func(err error) (string, error) {
		return "", fmt.Errorf("whether edits wait on the branch %s cannot be asked: %w", branch, err)
	}
	here, err := asked.here()
	if err != nil {
		return cannot(err)
	}
	// A branch that is merged here may have gone on at the forge.
	there, err := asked.there()
	if err != nil {
		return cannot(err)
	}
	for i, tip := range append(slices.Clone(there), here...) {
		if tip.Name != branch && !strings.HasPrefix(tip.Name, branch+"/") {
			continue
		}
		// Merged or not: edits nobody committed may wait in the folder that stands on it.
		if tip.CheckedOut {
			return "the branch " + tip.Name + " is checked out on this Mac, where edits of it may wait: commit and merge them if there are any, then switch to another branch", nil
		}
		in, err := l.Engine.Source.Contains(ctx, p.Path, main, tip.Commit)
		// A squash or a rebase leaves no commit of the branch behind: its pull request says it then.
		if err == nil && !in && to != reach.Commit && l.Publisher != nil && l.Outbox != nil {
			in, err = l.mergedAway(ctx, p, tip, asked.base)
		}
		switch {
		case err != nil:
			return cannot(err)
		case in:
		case i < len(there):
			return "the branch " + tip.Name + " on the forge has commits that the default branch lacks: merge it or delete it there", nil
		case tip.Fetched:
			return "the branch origin/" + tip.Name + " on this Mac has commits that the default branch lacks: if its work is merged, delete it on GitHub or GitLab, then run git fetch --prune", nil
		default:
			return "the branch " + tip.Name + " on this Mac has commits that the default branch lacks: merge it into the default branch, or delete it here if its work is there already", nil
		}
	}
	return "", nil
}

// mergedAway asks whether the tip was merged into the default branch, and keeps a yes alone.
func (l *Leader) mergedAway(ctx context.Context, p nodes.Project, tip nodes.Tip, base func() (string, error)) (bool, error) {
	into, err := base()
	if err != nil {
		return false, err
	}
	key := strings.Join([]string{p.ID, tip.Name, tip.Commit, into}, "\x00")
	l.mu.Lock()
	known := l.seenMerged[key]
	l.mu.Unlock()
	if known {
		return true, nil
	}
	merged, err := l.Publisher.MergedInto(ctx, p.Path, p.Account, tip.Name, tip.Commit, into)
	if err == nil && merged {
		l.mu.Lock()
		if l.seenMerged == nil {
			l.seenMerged = map[string]bool{}
		}
		l.seenMerged[key] = true
		l.mu.Unlock()
	}
	return merged, err
}

// specOf is a specification with a roadmap among those of a commit.
func specOf(files []jigformat.SpecFiles, id string) (jigformat.SpecFiles, bool) {
	i := slices.IndexFunc(files, func(f jigformat.SpecFiles) bool { return f.ID == id })
	if i < 0 || files[i].Broken != "" || files[i].Spec == nil || files[i].Roadmap == nil {
		return jigformat.SpecFiles{}, false
	}
	return files[i], true
}

// chosen is a mark with the item of the fresh roadmap it is about.
type chosen struct {
	RoadmapMark
	item  jigformat.Counted
	phase int
}

// shown refuses a set that is none, and finds each item as it was shown. An item to be checked that is
// checked by now is left out.
func shown(roadmap *jigformat.Roadmap, s RoadmapSet) (out []chosen, err error) {
	if len(s.Items) == 0 {
		return nil, fmt.Errorf("%w: the set is empty", nodes.ErrRefused)
	}
	var moved []string
	items, ids := map[string]bool{}, map[string]bool{}
	for _, m := range s.Items {
		id := m.Linked
		switch m.Action {
		case MarkFile:
			if m.New == nil {
				return nil, fmt.Errorf("%w: a task to be filed is missing", nodes.ErrRefused)
			}
			id = m.New.ID
		case MarkLink, MarkCheck:
		default:
			return nil, fmt.Errorf("%w: %q is no edit of a roadmap", nodes.ErrRefused, m.Action)
		}
		if items[m.Handle] {
			return nil, fmt.Errorf("%w: an item is in the set twice", nodes.ErrRefused)
		}
		items[m.Handle] = true
		if m.Action != MarkCheck {
			if ids[id] {
				return nil, fmt.Errorf("%w: the task %s is in the set twice", nodes.ErrRefused, id)
			}
			ids[id] = true
		}
		item, phase, ok := roadmap.Find(m.Handle)
		done := m.Action == MarkCheck && item.Checked
		switch {
		case !ok || item.Text != m.Text || phase != m.Phase || item.Task != m.Task || item.Checked != m.Checked && !done:
			moved = append(moved, m.Handle)
		case !done:
			out = append(out, chosen{m, item, phase})
		}
	}
	if len(moved) > 0 {
		return nil, &RoadmapMovedError{Handles: moved}
	}
	return out, nil
}

// free refuses what an earlier set holds or a set under way keeps out, and gives the earlier sets
// found to hold nothing any more.
func (l *Leader) free(ctx context.Context, p nodes.Project, spec string, edits []chosen) (released []string, err error) {
	sets, err := l.roadmapSets(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	// done are the sets whose edits of the chosen items are in place already.
	var holding []nodes.FileChange
	var done []string
	for _, s := range sets {
		if s.State.UnderWay() {
			return nil, fmt.Errorf("%w: the last set of roadmap edits is still under way: wait until it is merged or left open", nodes.ErrRefused)
		}
		switch {
		case slices.ContainsFunc(edits, func(e chosen) bool { return s.HoldsAsItStands(spec, e.Handle, e.item.Task, e.item.Checked) }):
			holding = append(holding, s)
		case slices.ContainsFunc(edits, func(e chosen) bool { return s.HoldsItem(spec, e.Handle) }):
			done = append(done, s.ID)
		}
	}
	released = l.released(ctx, p, holding)
	var held []string
	for _, s := range holding {
		if slices.Contains(released, s.ID) {
			continue
		}
		for _, e := range edits {
			if s.HoldsAsItStands(spec, e.Handle, e.item.Task, e.item.Checked) && !slices.Contains(held, e.Handle) {
				held = append(held, e.Handle)
			}
		}
	}
	if len(held) > 0 {
		return nil, &nodes.ItemsHeldError{Handles: held}
	}
	return append(released, done...), nil
}

// filings are what a set does with tasks: those to be filed or queued, and those that get a Spec:
// line.
type filings struct {
	batch []nodes.Filed
	// lines are the tasks to be linked that name no specification yet, each with the line's value.
	lines [][2]string
}

// file works out the tasks of a set, from what is known of them now. It writes nothing.
func (l *Leader) file(ctx context.Context, p nodes.Project, spec jigformat.SpecFiles, roadmap *jigformat.Roadmap, edits []chosen) (out filings, err error) {
	root := p.Path
	counted, err := l.Engine.Specs(ctx, p.ID, []jigformat.SpecFiles{spec})
	if err != nil {
		return out, err
	}
	// done is each item as the page counts it, by its name.
	done, merged := map[string]bool{}, map[string]bool{}
	for _, phase := range counted[0].Phases {
		for _, i := range phase.Items {
			done[i.Handle] = i.Done
			merged[i.Task] = merged[i.Task] || i.Task != "" && i.Done
		}
	}
	standing, err := l.Engine.Tasks.Standing(root)
	if err != nil {
		return out, err
	}
	queue, err := l.Engine.Tasks.Queue(root)
	if err != nil {
		return out, fmt.Errorf("the queue cannot be read: %w", err)
	}
	queued := map[string]bool{}
	for _, item := range queue.Items {
		queued[item.ID] = true
	}
	// names are the items by the task each names or is to name.
	names := map[string]string{}
	for _, s := range roadmap.Count(nil) {
		for _, i := range s.Items {
			if i.Task != "" {
				names[i.Task], _, _ = jigformat.Parts(i.Text)
			}
		}
	}
	var after [][]nodes.After
	var refused []error
	for _, e := range edits {
		title, _, _ := jigformat.Parts(e.item.Text)
		switch e.Action {
		case MarkCheck:
			if e.item.Task == "" || !done[e.Handle] {
				refused = append(refused, fmt.Errorf("%w: the task of %q is not known to have merged", nodes.ErrRefused, title))
			}
		case MarkFile:
			task := *e.New
			task.Spec = jigformat.SpecValue(spec.ID, e.phase)
			if err := l.Engine.CheckTask(ctx, p.ID, task); err != nil {
				refused = append(refused, err)
			}
			names[task.ID] = title
			out.batch = append(out.batch, nodes.Filed{Task: task, Priority: e.Priority})
			after = append(after, e.After)
		case MarkLink:
			queueable, named, err := l.link(ctx, p, spec.ID, roadmap, e, queued)
			if err != nil {
				refused = append(refused, err)
				continue
			}
			names[e.Linked] = title
			if !named {
				out.lines = append(out.lines, [2]string{e.Linked, jigformat.SpecValue(spec.ID, e.phase)})
			}
			if queueable {
				out.batch = append(out.batch, nodes.Filed{Task: nodes.NewTask{ID: e.Linked}, Priority: e.Priority, Existing: true, FromRoadmap: true})
				after = append(after, e.After)
			}
		}
	}
	if err := errors.Join(refused...); err != nil {
		return out, err
	}
	inBatch := map[string]bool{}
	for _, f := range out.batch {
		inBatch[f.Task.ID] = true
	}
	// The queue holds a task back for one of the batch or for one that is queued and not done with.
	// Another wait is met, or is one the queue cannot hold.
	for i := range out.batch {
		for _, w := range after[i] {
			closed := slices.Contains([]string{"consolidated", "abandoned", "archived"}, standing[w.Task].Status)
			held := inBatch[w.Task] || queued[w.Task] && !closed && !merged[w.Task] && !standing[w.Task].Merged
			if !held || slices.ContainsFunc(out.batch[i].After, func(a nodes.After) bool { return a.Task == w.Task }) {
				continue
			}
			name := names[w.Task]
			if name == "" || name == "-" {
				name = w.Task
			}
			out.batch[i].After = append(out.batch[i].After, nodes.After{Task: w.Task, Reason: "the roadmap says: after " + name})
		}
	}
	return out, nil
}

// link says whether the task of a link goes into the queue, and whether its brief names the
// specification already.
func (l *Leader) link(ctx context.Context, p nodes.Project, spec string, roadmap *jigformat.Roadmap, e chosen, queued map[string]bool) (queueable, named bool, err error) {
	id := e.Linked
	files, err := l.Engine.Tasks.Read(p.Path, id)
	if err != nil {
		return false, false, err
	}
	refuse := func(why string) (bool, bool, error) {
		return false, false, fmt.Errorf("%w: %s %s", nodes.ErrRefused, id, why)
	}
	for _, s := range roadmap.Count(nil) {
		for _, i := range s.Items {
			if i.Task == id && i.Handle != e.Handle {
				return refuse("is named by another item of the roadmap")
			}
		}
	}
	if files.Status == "abandoned" || files.Status == "archived" {
		return refuse("is " + files.Status + ": only a live task is linked")
	}
	linked, conflict := jigformat.SpecLink(files.Brief)
	switch {
	case conflict || linked != "" && linked != spec:
		return refuse("names another specification")
	case linked == "":
		var runs []nodes.Run
		if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			runs, err = tx.Runs(nodes.RunFilter{Project: p.ID, Task: id})
			return err
		}); err != nil {
			return false, false, err
		}
		if len(runs) > 0 {
			return refuse("has had a run that read its brief, so it takes no Spec: line")
		}
		return false, false, l.Engine.Tasks.Unstarted(p.Path, id)
	case queued[id]:
		return false, true, nil
	}
	queueable, err = l.Engine.Queueable(ctx, p.ID, id)
	return queueable, true, err
}

// SendRoadmap sends a person's edits of one roadmap, as far as the items they chose are what they
// were shown. It files the tasks of the set first, so that the roadmap never names another's, then
// records the set, which the leader carries out. Everything that can refuse is asked before the first
// task is made.
func (l *Leader) SendRoadmap(ctx context.Context, project string, s RoadmapSet) (nodes.FileChange, error) {
	var none nodes.FileChange
	if l.Publisher == nil {
		return none, errNoRoadmap
	}
	defer l.sendingFor(project)()
	// Before the default branch is read: a set merged from here on is not in what is read.
	since := l.Engine.Now()
	c, err := l.teamBase(ctx, project)
	if err != nil {
		return none, err
	}
	root := c.project.Path
	if c, err = l.ruledSet(ctx, c); err != nil {
		return none, err
	}
	files, err := l.Engine.Source.Specs(ctx, root, c.base)
	if err != nil {
		return none, err
	}
	spec, ok := specOf(files, s.Spec)
	if !ok {
		return none, fmt.Errorf("%w: the default branch holds no roadmap of %s that can be read", nodes.ErrRefused, s.Spec)
	}
	why, err := l.blocked(ctx, c.project, c.to, spec, c.base)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if why != "" {
		return none, fmt.Errorf("%w: %s", nodes.ErrRefused, why)
	}
	roadmap := jigformat.ParseRoadmap(spec.Roadmap)
	edits, err := shown(roadmap, s)
	if err != nil {
		return none, err
	}
	released, err := l.free(ctx, c.project, spec.ID, edits)
	if err != nil {
		return none, err
	}
	if len(edits) == 0 {
		return none, fmt.Errorf("%w: Nothing to send: every item is as asked already", nodes.ErrRefused)
	}
	tasks, err := l.file(ctx, c.project, spec, roadmap, edits)
	if err != nil {
		return none, err
	}

	id := uuid.NewV7().String()
	branch, err := c.team.Branch("roadmap-" + id[len(id)-8:])
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	out := nodes.FileChange{ID: id, Project: project, Kind: nodes.RoadmapEdits, Branch: branch, Base: c.base,
		BaseBranch: c.baseBranch, Level: c.to, At: since.UTC().Truncate(time.Second), State: nodes.ChangeSending}
	after := jigformat.ParseRoadmap(spec.Roadmap)
	for _, e := range edits {
		edit := nodes.RoadmapEdit{Spec: spec.ID, Handle: e.Handle, Text: e.item.Text, Phase: e.phase, Action: nodes.EditFile}
		switch e.Action {
		case MarkFile:
			edit.Task = e.New.ID
			err = after.File(e.item.Line, edit.Task)
		case MarkLink:
			edit.Task = e.Linked
			err = after.File(e.item.Line, edit.Task)
		case MarkCheck:
			edit.Action, edit.Task = nodes.EditCheck, e.item.Task
			_, err = after.CheckLine(e.item.Line)
		}
		if err != nil {
			return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
		}
		out.Edits = append(out.Edits, edit)
	}
	out.Files = []nodes.WrittenFile{{Path: jigformat.RoadmapPath(spec.ID), Before: spec.Roadmap, After: after.Bytes()}}
	// Built before a task is made: a commit that cannot be built leaves nothing.
	if out.Commit, err = l.Publisher.Build(ctx, root, roadmapCommit(out)); err != nil {
		return none, err
	}

	var made []string
	for _, f := range tasks.batch {
		made = append(made, f.Task.ID)
	}
	if len(tasks.batch) > 0 {
		if err := l.Engine.FileTasks(ctx, project, tasks.batch); err != nil {
			return none, err
		}
	}
	// What fails from here on leaves the tasks filed.
	filed := func(err error) (nodes.FileChange, error) {
		if len(made) > 0 {
			err = &TasksFiledError{IDs: made, Err: err}
		}
		return none, err
	}
	for _, line := range tasks.lines {
		if err := l.Engine.LinkSpec(ctx, project, line[0], line[1]); err != nil {
			return filed(err)
		}
	}
	if err := l.Engine.RecordFileChange(ctx, out, nodes.Anew{Since: since, Released: released}); err != nil {
		return filed(err)
	}
	return out, nil
}

// unseenRoadmap is unseen for a set of roadmap edits: each item of it has to be what the person saw,
// the specification still Reel's to edit and the team's rules have to allow a merge. The rest of the
// roadmap may have changed.
func (l *Leader) unseenRoadmap(ctx context.Context, p nodes.Project, c nodes.FileChange, tip string) (reason string, later bool) {
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	const left = ", so it was not merged"
	files, err := l.Engine.Source.Specs(ctx, p.Path, tip)
	if err != nil {
		return unread(err)
	}
	id := c.Edits[0].Spec
	spec, ok := specOf(files, id)
	if !ok {
		return "the roadmap of " + id + " is not on the default branch any more" + left, false
	}
	roadmap := jigformat.ParseRoadmap(spec.Roadmap)
	there := true
	for _, e := range c.Edits {
		item, _, ok := roadmap.Find(e.Handle)
		there = there && ok && (e.Action == nodes.EditFile && item.Task == e.Task || e.Action == nodes.EditCheck && item.Checked)
	}
	// Somebody merged it since the last look.
	if there || bytes.Equal(spec.Roadmap, c.Files[0].After) {
		return "", true
	}
	why, err := l.blocked(ctx, p, reach.Merge, spec, tip)
	if err != nil {
		return unread(err)
	}
	if why != "" {
		return why + left, false
	}
	var moved []string
	for _, e := range c.Edits {
		item, phase, ok := roadmap.Find(e.Handle)
		task := ""
		if e.Action == nodes.EditCheck {
			task = e.Task
		}
		if !ok || item.Text != e.Text || phase != e.Phase || item.Checked || item.Task != task {
			moved = append(moved, e.Handle)
		}
	}
	if len(moved) > 0 {
		return "changed on the default branch since you saw it" + left + ": " + strings.Join(moved, ", "), false
	}
	return l.unruled(ctx, p, c, tip)
}

// unruled is unseen's last look at a set: the team's rules on the default branch have to allow a merge.
func (l *Leader) unruled(ctx context.Context, p nodes.Project, c nodes.FileChange, tip string) (reason string, later bool) {
	const left = ", so it was not merged"
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	content, _, err := l.Publisher.TeamFile(ctx, p.Path, tip)
	switch {
	case errors.Is(err, settings.ErrInvalid):
		return err.Error() + left, false
	case err != nil:
		return unread(err)
	}
	team, err := settings.ParseTeam(content)
	if err == nil {
		err = permits(team, reach.Merge, c.BaseBranch, l.service(ctx, team, c.BaseBranch, p.Path))
	}
	if err != nil {
		return "the team's rules on the default branch forbid the merge: " + string(artifacts.Redact([]byte(err.Error()))), false
	}
	return "", false
}

// roadmapTitle says what a set does. It holds no text of an item, and an id that is not plain is
// counted, so that it closes no issue and calls nobody.
func roadmapTitle(c nodes.FileChange) string {
	spec := c.Edits[0].Spec
	var filed []string
	checked, plain := 0, true
	for _, e := range c.Edits {
		if e.Action == nodes.EditCheck {
			checked++
			continue
		}
		filed = append(filed, e.Task)
		plain = plain && plainID.MatchString(e.Task)
	}
	var title string
	switch {
	case checked == 0 && plain:
		title = "File " + strings.Join(filed, ", ") + " from the roadmap of " + spec
	case checked == 0 && len(filed) == 1:
		title = "File 1 task from the roadmap of " + spec
	case checked == 0:
		title = fmt.Sprintf("File %d tasks from the roadmap of %s", len(filed), spec)
	case len(filed) == 0 && checked == 1:
		title = "Check a roadmap item of " + spec
	case len(filed) == 0:
		title = "Check roadmap items of " + spec
	}
	if title == "" || len(title) > titleWidth {
		title = fmt.Sprintf("Edit the roadmap of %s: file %d, check %d", spec, len(filed), checked)
	}
	return title
}

// roadmapText is the title and the body of the pull request of a set, from what is recorded alone.
func roadmapText(c nodes.FileChange) (title, body string) {
	body = "This changes " + c.Files[0].Path + " and no other file.\n\n"
	for _, e := range c.Edits {
		// The item's text without the id it may name already.
		name, goal, _ := jigformat.Parts(e.Text)
		text := e.Text
		if e.Action == nodes.EditCheck {
			text = strings.TrimSuffix(name+" — "+goal, " — ")
		}
		body += fmt.Sprintf("- %s: %s — %s\n", e.Action, inCode(e.Task), inCode(text))
	}
	return roadmapTitle(c), string(artifacts.Redact([]byte(body)))
}

func roadmapCommit(c nodes.FileChange) nodes.Commit {
	out := nodes.Commit{Parent: c.Base, Message: roadmapTitle(c) + "\n", At: c.At}
	for _, f := range c.Files {
		out.Files = append(out.Files, nodes.FileEdit{Path: f.Path, Had: true, Before: f.Before, After: f.After})
	}
	return out
}

// unnamed are the tasks whose Spec: line names a specification whose roadmap no item of names them:
// those a link can name. One whose epic holds the roadmap is not counted.
func (l *Leader) unnamed(p nodes.Project, files []jigformat.SpecFiles) (map[string][]string, error) {
	named := map[string]map[string]bool{}
	for _, f := range files {
		if f.Roadmap == nil || f.Spec == nil || f.Broken != "" {
			continue
		}
		if state, _ := jigformat.Epic(f.Roadmap); state == "open" {
			continue
		}
		tasks := map[string]bool{}
		for _, s := range jigformat.ParseRoadmap(f.Roadmap).Count(nil) {
			for _, i := range s.Items {
				tasks[i.Task] = true
			}
		}
		named[f.ID] = tasks
	}
	list, err := l.Engine.Tasks.List(p.Path)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, t := range list {
		if t.Status == "abandoned" || t.Status == "archived" {
			continue
		}
		task, err := l.Engine.Tasks.Read(p.Path, t.ID)
		if err != nil {
			continue
		}
		spec, conflict := jigformat.SpecLink(task.Brief)
		if tasks, ok := named[spec]; ok && !conflict && !tasks[t.ID] {
			out[spec] = append(out[spec], t.ID)
		}
	}
	return out, nil
}

// heldSets are the sets under way and those that still hold an item of the roadmaps.
func (l *Leader) heldSets(ctx context.Context, p nodes.Project, files []jigformat.SpecFiles) (out []nodes.FileChange, underWay bool, err error) {
	sets, err := l.roadmapSets(ctx, p.ID)
	if err != nil {
		return nil, false, err
	}
	var ended []nodes.FileChange
	for _, s := range sets {
		switch {
		case s.State.UnderWay():
			out, underWay = append(out, s), true
		// One whose items are all another text by now, or done, holds none that a person sees.
		case slices.ContainsFunc(s.Edits, func(e nodes.RoadmapEdit) bool {
			spec, ok := specOf(files, e.Spec)
			if !ok {
				return false
			}
			item, _, found := jigformat.ParseRoadmap(spec.Roadmap).Find(e.Handle)
			return found && s.HoldsAsItStands(e.Spec, e.Handle, item.Task, item.Checked)
		}):
			ended = append(ended, s)
		}
	}
	released := l.released(ctx, p, ended)
	for _, s := range ended {
		if !slices.Contains(released, s.ID) {
			out = append(out, s)
		}
	}
	return out, underWay, nil
}
