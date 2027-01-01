package lead

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/workspace"
)

// The project's scripts that run after a merge, or once a pull request is opened, have a loop of their
// own: one may take an hour, and no run, merge or place in the queue waits for it. As the merges, all it
// has to know is read from the store, so that a restart loses nothing; unlike them it never does a thing
// twice by itself.

const (
	// scriptGrace is how long a stopping daemon waits for a script before it is stopped.
	scriptGrace = 5 * time.Second
	// scriptShown is how much of the end of a script's output is kept, scriptRead how much is asked
	// of the runner, so that a secret at the cut is still seen whole.
	scriptShown = 32 << 10
	scriptRead  = 64 << 10
	// journalRead is how many events of the journal are read at once.
	journalRead = 1000
	// titled is the event by which the ship stage tells the title of the pull request.
	titled = "executor.titled"
)

// ScriptFiles reads what a commit declares of a project's scripts.
type ScriptFiles interface {
	// Hooks is the list and the files at a commit, false when the commit has no list.
	Hooks(ctx context.Context, root, commit string) (hooks.Set, bool, error)
}

// runsAfter reports whether this leader runs a project's scripts at all.
func (l *Leader) runsAfter() bool { return l.Scripts != nil && l.HookFiles != nil && l.Bases != nil }

// afterWork is what the loop's workers share: who plans and who runs which project, and when a
// project that failed is looked at again.
type afterWork struct {
	mu                sync.Mutex
	planning, running map[string]bool
	retry             map[string]time.Time
	// again asks for a look: a worker ended.
	again bool
}

// begin takes the project for a worker, false when one has it or it is left alone for now.
func (w *afterWork) begin(taken map[string]bool, kind, project string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if taken[project] || time.Now().Before(w.retry[kind+project]) {
		return false
	}
	taken[project] = true
	return true
}

func (w *afterWork) end(taken map[string]bool, kind, project string, pause time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(taken, project)
	w.again = true
	if pause > 0 {
		w.retry[kind+project] = time.Now().Add(pause)
	}
}

// due reports whether the loop has a reason to look beside a new event.
func (w *afterWork) due() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	due := w.again
	w.again = false
	for key, at := range w.retry {
		if !time.Now().Before(at) {
			delete(w.retry, key)
			due = true
		}
	}
	return due
}

// afterMerges plans and runs the scripts until ctx ends.
func (l *Leader) afterMerges(ctx context.Context) {
	w := &afterWork{planning: map[string]bool{}, running: map[string]bool{}, retry: map[string]time.Time{}, again: true}
	ticker := time.NewTicker(orElse(l.Poll, 250*time.Millisecond))
	defer ticker.Stop()
	// What was said before the start is looked for in the records, not replayed; should this fail, the
	// journal is read from its start.
	seen, _ := l.lastEvent(ctx)
	for ctx.Err() == nil {
		due := w.due()
		last, concerned, err := l.concerns(ctx, seen)
		if err == nil {
			seen = last
		}
		// A retry that is due is not dropped when the journal cannot be read.
		if due || concerned {
			l.dispatch(ctx, w)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// concerns reports whether the journal says anything of scripts after seen, and how far it was read.
// Most of what it says, as of an agent at work, does not, and finding the work reads every run.
func (l *Leader) concerns(ctx context.Context, seen int64) (last int64, yes bool, err error) {
	last = seen
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.Events(seen, journalRead)
		for _, e := range events {
			last = e.Seq
			yes = yes || e.Type == nodes.PullMerged || e.Type == nodes.PullOpened || e.Type == nodes.ScriptsAllowed || e.Type == nodes.ScriptsOff ||
				e.Type == nodes.GitLooked ||
				strings.HasPrefix(e.Type, "script.")
		}
		return err
	})
	return last, yes, err
}

// dispatch gives each project with work a goroutine to plan and one to run: projects do not wait for
// each other, and the scripts of one run one at a time.
func (l *Leader) dispatch(ctx context.Context, w *afterWork) {
	unplanned, err := l.Engine.UnplannedScripts(ctx)
	var open []nodes.MergeScripts
	if err == nil {
		open, err = l.Engine.OpenScripts(ctx)
	}
	if err != nil {
		if ctx.Err() == nil {
			l.log().Error("which scripts are to run cannot be read", "error", err)
		}
		w.mu.Lock()
		w.again = true
		w.mu.Unlock()
		return
	}
	pause := orElse(l.Pause, 30*time.Second)
	// A script runs outside the sandbox and may run git in the project: one that git is held off waits.
	held := func(project string) bool {
		p, err := l.project(ctx, project)
		return err != nil || p.Tampered != "" || p.Trust.Allows() != nil
	}
	for _, project := range projectsOf(unplanned) {
		if held(project) || !w.begin(w.planning, "plan ", project) {
			continue
		}
		l.wg.Go(func() {
			wait := time.Duration(0)
			// In the order of the merges: a later one is not planned over one that failed.
			for _, m := range unplanned {
				if m.Project != project || ctx.Err() != nil {
					continue
				}
				if err := l.plan(ctx, m); err != nil {
					if ctx.Err() == nil {
						l.log().Warn("which scripts run cannot be told yet", "run", m.Run, "error", err)
					}
					wait = pause
					break
				}
			}
			w.end(w.planning, "plan ", project, wait)
		})
	}
	for _, project := range projectsOf(open) {
		if held(project) || !w.begin(w.running, "run ", project) {
			continue
		}
		l.wg.Go(func() {
			wait := time.Duration(0)
			if err := l.runScripts(ctx, project); err != nil && ctx.Err() == nil {
				// A shut gate is no failure: the scripts stay due.
				if !errors.Is(err, nodes.ErrShut) {
					l.log().Warn("a script of a project cannot be run yet", "project", project, "error", err)
				}
				wait = pause
			}
			w.end(w.running, "run ", project, wait)
		})
	}
}

func projectsOf(merges []nodes.MergeScripts) (out []string) {
	for _, m := range merges {
		if !slices.Contains(out, m.Project) {
			out = append(out, m.Project)
		}
	}
	return out
}

// records are what a script's run, moment and project say.
type records struct {
	run     nodes.Run
	project nodes.Project
	scripts nodes.Scripts
}

func (l *Leader) recordsOf(ctx context.Context, run, moment string) (r records, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		if r.run, err = tx.Run(run); err != nil {
			return err
		}
		if r.project, err = tx.Project(r.run.Project); err != nil {
			return err
		}
		r.scripts, err = nodes.ScriptsOf(tx, run, moment)
		return err
	})
	return r, err
}

// plan writes what runs for a moment of a run, on the default branch as the forge has it now. A failure that
// may pass, such as of the network, writes nothing.
func (l *Leader) plan(ctx context.Context, m nodes.MergeScripts) error {
	r, err := l.recordsOf(ctx, m.Run, m.Moment)
	if err != nil {
		return err
	}
	read, err := l.read(ctx, r.project)
	if err != nil {
		return err
	}
	plan := read.plan(m.Moment)
	return l.Engine.PlanScripts(context.WithoutCancel(ctx), m.Run, plan)
}

// runScripts runs the due scripts of a project, one after another, until none is left.
func (l *Leader) runScripts(ctx context.Context, project string) error {
	for ctx.Err() == nil {
		open, err := l.Engine.OpenScripts(ctx)
		if err != nil {
			return err
		}
		var run string
		var next nodes.Script
		for _, m := range open {
			if m.Project != project || run != "" {
				continue
			}
			r, err := l.recordsOf(ctx, m.Run, m.Moment)
			if err != nil {
				return err
			}
			if r.project.Tampered != "" || r.project.Trust.Allows() != nil {
				return nil
			}
			for _, s := range r.scripts.List {
				// One this worker did not start and that still runs was lost by one before.
				if s.State == nodes.ScriptDue || s.State == nodes.ScriptRunning {
					run, next = m.Run, s
					break
				}
			}
		}
		switch {
		case run == "":
			return nil
		case next.State == nodes.ScriptRunning:
			err = l.lost(ctx, run, next)
		default:
			err = l.startScript(ctx, run, next)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// startScript claims a due script and carries the start out.
func (l *Leader) startScript(ctx context.Context, run string, due nodes.Script) error {
	// A sandbox that cannot show what it finds could not stop what a script leaves.
	if err := l.Sandbox.Check(ctx); err != nil {
		return err
	}
	id := workspace.ScriptPrefix + strings.ToLower(rand.Text())
	live := context.WithoutCancel(ctx)
	// From before the claim until its end is written.
	// With the gate shut nothing is claimed, so the script stays due.
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkScript, Run: run, What: due.Path})
	if err != nil {
		return err
	}
	defer leave()
	s, ok, err := l.Engine.StartScript(live, run, due.Path, due.Seq, id)
	if err != nil || !ok {
		return err
	}
	end := l.execute(ctx, run, s)
	// What the daemon's stop broke off is no failure of the script.
	if ctx.Err() != nil && end.Outcome == nodes.ScriptFailed {
		end.Outcome, end.Note = nodes.ScriptUnknown, ""
	}
	return l.endScript(live, run, s, end)
}

// endScript writes how a start ended, on a context that outlives the daemon's stop.
func (l *Leader) endScript(ctx context.Context, run string, s nodes.Script, end nodes.ScriptEnd) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishing)
	defer cancel()
	return l.Engine.EndScript(ctx, run, s.Path, s.ID, end)
}

func failed(note string, args ...any) nodes.ScriptEnd {
	return nodes.ScriptEnd{Outcome: nodes.ScriptFailed, Note: string(artifacts.Redact([]byte(fmt.Sprintf(note, args...))))}
}

// execute makes the script's tree, runs it, stops whatever it left and says how it ended. The tree
// goes only once every process is proved stopped.
func (l *Leader) execute(ctx context.Context, run string, s nodes.Script) nodes.ScriptEnd {
	r, err := l.recordsOf(ctx, run, s.Moment)
	if err != nil {
		return failed("its records cannot be read: %v", err)
	}
	root := r.project.Path
	set, found, err := l.HookFiles.Hooks(ctx, root, s.Commit)
	switch {
	case err != nil:
		return failed("it cannot be read at its commit: %v", err)
	case !found || set.Digest != s.Digest:
		return failed("its commit does not hold the text that was allowed")
	}
	repo, err := l.Bases.Holding(ctx, root, s.Commit)
	if err != nil {
		return failed("its commit cannot be had: %v", err)
	}
	env, err := l.scriptEnv(ctx, r, s)
	if err != nil {
		return failed("what it is told cannot be read: %v", err)
	}
	tree, err := l.Trees.Create(ctx, s.ID, repo, root, s.Commit, nil)
	if err != nil {
		return failed("its tree could not be made: %v", err)
	}
	script := workspace.Script{ID: s.ID, Dir: tree.Path, Folder: hooks.Folder, Path: s.Path, Env: env, Keep: scriptRead}
	for _, f := range set.Files {
		script.Files = append(script.Files, workspace.ScriptFile{Path: f.Path, Executable: f.Executable(), Content: f.Content})
	}
	var p workspace.ScriptProcess
	end, may := l.stillWanted(ctx, run, s)
	if may {
		if p, err = l.Scripts.StartScript(ctx, script); err != nil {
			end = failed("it could not start: %v", err)
		} else {
			end = l.wait(ctx, run, s, p)
		}
	}
	live := context.WithoutCancel(ctx)
	if err := l.Scripts.Stop(live, s.ID); err != nil {
		l.log().Error("a process of a script may still run", "script", s.Path, "id", s.ID, "error", err)
		end = nodes.ScriptEnd{Outcome: nodes.ScriptUnknown, Note: "A process of it could not be stopped and may still run."}
	} else if err := l.Trees.Remove(live, tree); err != nil {
		l.log().Error("the tree of a script could not be removed", "tree", tree.Path, "error", err)
	}
	if p != nil {
		end.Output = l.keep(live, p.Output())
	}
	return end
}

// stillWanted asks again right before the process starts: the tree took its time, and meanwhile the
// page showed a Stop and the settings a Turn off. When it may not start, the end says why.
func (l *Leader) stillWanted(ctx context.Context, run string, s nodes.Script) (end nodes.ScriptEnd, may bool) {
	r, err := l.recordsOf(ctx, run, s.Moment)
	if err != nil {
		return failed("its records cannot be read: %v", err), false
	}
	if now, _ := r.scripts.Of(s.Path); now.Stop {
		return nodes.ScriptEnd{Outcome: nodes.ScriptStopped}, false
	}
	if r.project.ScriptsDigest != s.Digest {
		return failed("not started: its text is not allowed any more"), false
	}
	return end, true
}

// wait waits for the script, its time limit, a person's Stop or the daemon's.
func (l *Leader) wait(ctx context.Context, run string, s nodes.Script, p workspace.ScriptProcess) nodes.ScriptEnd {
	limit := time.NewTimer(s.Timeout)
	defer limit.Stop()
	ticker := time.NewTicker(orElse(l.Poll, 250*time.Millisecond))
	defer ticker.Stop()
	exited := func() nodes.ScriptEnd {
		switch code := p.Code(); {
		case code == 0:
			return nodes.ScriptEnd{Outcome: nodes.ScriptDone}
		case code < 0:
			return failed("killed by a signal")
		default:
			return failed("exited %d", code)
		}
	}
	for {
		select {
		case <-p.Done():
			return exited()
		case <-limit.C:
			return failed("ran out of its time")
		case <-ctx.Done():
			select {
			case <-p.Done():
				return exited()
			case <-time.After(scriptGrace):
				return nodes.ScriptEnd{Outcome: nodes.ScriptUnknown}
			}
		case <-ticker.C:
			r, err := l.recordsOf(context.WithoutCancel(ctx), run, s.Moment)
			if err != nil {
				continue
			}
			if now, _ := r.scripts.Of(s.Path); now.Stop {
				return nodes.ScriptEnd{Outcome: nodes.ScriptStopped}
			}
		}
	}
}

// keep cleans the end of the output of known secrets and keeps it, "" when there is none.
func (l *Leader) keep(ctx context.Context, output []byte) string {
	text := artifacts.Redact(output)
	if len(text) > scriptShown {
		text = text[len(text)-scriptShown:]
	}
	text = []byte(strings.ToValidUTF8(string(text), ""))
	if len(text) == 0 {
		return ""
	}
	digest, err := l.Engine.Content.Put(ctx, text)
	if err != nil {
		l.log().Error("the output of a script cannot be kept", "error", err)
	}
	return digest
}

// plain keeps a value of a variable to one line with no control character: a title is written by
// people and agents, and a NUL would keep the script from starting.
func plain(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
}

// repositoryOf is the repository in the path of the address of a pull request, or of a merge request.
func repositoryOf(path string) string {
	for _, mark := range []string{"/-/merge_requests/", "/pull/"} {
		if before, _, found := strings.Cut(path, mark); found {
			return strings.TrimPrefix(before, "/")
		}
	}
	return ""
}

// scriptEnv are the variables a script is told of its moment. None is a secret.
func (l *Leader) scriptEnv(ctx context.Context, r records, s nodes.Script) ([]string, error) {
	_, sent, _, err := l.sent(ctx, r.run)
	if err != nil {
		return nil, err
	}
	title := r.run.Task
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		events, err := tx.RunEvents(nodes.EventFilter{Run: r.run.ID, Types: []string{titled}, Limit: 1})
		if len(events) > 0 {
			title = events[0].Reason
		}
		return err
	}); err != nil {
		return nil, err
	}
	number, repository := "", ""
	if sent.Number > 0 {
		number = strconv.Itoa(sent.Number)
	}
	if at, err := url.Parse(sent.URL); err == nil {
		repository = repositoryOf(at.Path)
	}
	var env []string
	for _, v := range [][2]string{
		{"REEL_MOMENT", s.Moment}, {"REEL_EVENT_ID", strconv.FormatInt(r.scripts.Merged, 10)}, {"REEL_TRY", strconv.Itoa(s.Try)},
		{"REEL_TASK", r.run.Task}, {"REEL_TITLE", title}, {"REEL_ISSUE", r.run.Issue},
		{"REEL_PULL_URL", sent.URL}, {"REEL_PULL_NUMBER", number},
		{"REEL_REPOSITORY", repository}, {"REEL_ACCOUNT", r.project.Account},
		{"REEL_COMMIT", s.Commit}, {"REEL_AT", r.scripts.At.UTC().Format(time.RFC3339)},
	} {
		env = append(env, v[0]+"="+plain(v[1]))
	}
	return env, nil
}

// lost ends a start whose end nobody will see: its processes are stopped by its mark, its tree goes
// once none is left, and the outcome is unknown. A sandbox that cannot tell what runs proves nothing,
// so then the start stays as it is.
func (l *Leader) lost(ctx context.Context, run string, s nodes.Script) error {
	if err := l.Sandbox.Check(ctx); err != nil {
		return err
	}
	end := nodes.ScriptEnd{Outcome: nodes.ScriptUnknown}
	if !l.clearScript(ctx, s.ID) {
		end.Note = "Reel stopped while it ran, and a process of it may still run."
	}
	return l.endScript(ctx, run, s, end)
}

// clearScript stops what is left of a start and removes its tree, false when a process may still run.
func (l *Leader) clearScript(ctx context.Context, id string) bool {
	if err := l.Scripts.Stop(ctx, id); err != nil {
		l.log().Error("a process of a script may still run", "id", id, "error", err)
		return false
	}
	trees, err := l.Trees.List(ctx)
	if err != nil {
		l.log().Error("the trees cannot be listed", "error", err)
		return true
	}
	for _, tree := range trees {
		if tree.Run == id {
			if err := l.Trees.Remove(ctx, tree); err != nil {
				l.log().Error("the tree of a script could not be removed", "tree", tree.Path, "error", err)
			}
		}
	}
	return true
}

// recoverScripts does at a start what an earlier daemon left of its scripts, before one is started:
// lost starts become unknown, and trees they left go, each only once nothing of it runs.
func (l *Leader) recoverScripts(ctx context.Context) {
	if l.Scripts == nil {
		return
	}
	open, err := l.Engine.OpenScripts(ctx)
	if err != nil {
		l.log().Error("which scripts are to run cannot be read", "error", err)
		return
	}
	for _, m := range open {
		r, err := l.recordsOf(ctx, m.Run, m.Moment)
		if err == nil {
			for _, s := range r.scripts.List {
				if s.State == nodes.ScriptRunning {
					err = errors.Join(err, l.lost(ctx, m.Run, s))
				}
			}
		}
		if err != nil {
			l.log().Error("a lost script cannot be written down", "run", m.Run, "error", err)
		}
	}
	trees, err := l.Trees.List(ctx)
	if err != nil {
		l.log().Error("the trees cannot be listed", "error", err)
		return
	}
	for _, tree := range trees {
		if strings.HasPrefix(tree.Run, workspace.ScriptPrefix) {
			l.clearScript(ctx, tree.Run)
		}
	}
}
