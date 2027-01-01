package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A person says once, when a folder is connected, whether they trust the project. In a project without a
// yes nothing begins; in a trusted one Reel never asks about its files.

// Trust is a person's answer about a project or a folder that is being connected.
type Trust string

const (
	// TrustWaits is the answer that was not given yet. It counts as a no.
	TrustWaits Trust = ""
	TrustYes   Trust = "yes"
	TrustNo    Trust = "no"
)

// ErrUntrusted says that a person has not said yes to the project. It comes with ErrRefused.
var ErrUntrusted = errors.New("nodes: the project is not trusted")

// untrusted is the refusal in the words for the person.
type untrusted string

func (u untrusted) Error() string        { return string(u) }
func (u untrusted) Is(target error) bool { return target == ErrUntrusted }

// Why a run of a project is paused once the person said no.
const LeftUntrusted = "you do not trust this project"

// HeldUntrusted is why a script after a merge is held by a no.
const HeldUntrusted = "untrusted"

const (
	projectTrusted   = "project.trusted"
	projectUntrusted = "project.untrusted"
)

// Allows says why the answer lets nothing begin, nil for a yes. It is the one place that decides.
func (t Trust) Allows() error {
	switch t {
	case TrustYes:
		return nil
	case TrustNo:
		return fmt.Errorf("%w: %w", ErrRefused, untrusted("you do not trust this project, so Reel runs nothing in it; the answer is changed in the project's settings"))
	}
	return fmt.Errorf("%w: %w", ErrRefused, untrusted("this project waits for your answer: say on its page whether you trust it"))
}

// trusted says why nothing may begin in a project, or, with project "", in a folder: the project it is,
// else the folder being connected. With neither nothing is let in.
func trusted(tx Tx, project, folder string) error {
	if project != "" {
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		return p.Trust.Allows()
	}
	answer, err := TrustAt(tx, folder)
	if err != nil {
		return err
	}
	return answer.Allows()
}

// ProjectAt is the project in the folder, the zero value when none is.
func ProjectAt(tx Tx, folder string) (Project, error) {
	all, err := tx.Projects()
	i := slices.IndexFunc(all, func(p Project) bool { return folder != "" && SameFolder(p.Path, folder) })
	if err != nil || i < 0 {
		return Project{}, err
	}
	return all[i], nil
}

// TrustAt is the answer about a folder: that of the project in it, else of its connection.
func TrustAt(tx Tx, folder string) (Trust, error) {
	p, err := ProjectAt(tx, folder)
	if err != nil || p.ID != "" || folder == "" {
		return p.Trust, err
	}
	kept, _, err := connection(tx, folder)
	return kept.Trust, err
}

// Trusted says why nothing may begin in a project or folder, for what is not counted by Enter.
func (e *Engine) Trusted(ctx context.Context, project, folder string) error {
	return e.Store.Read(ctx, func(tx Tx) error { return trusted(tx, project, folder) })
}

// SetTrust is a person's answer about a project, or about a folder that is being connected (project "").
// A no switches the autopilot off, pauses the runs of the project and holds what waits to be merged or to
// run in the same write, and then ends its conversations and readings. A later yes resumes nothing.
func (e *Engine) SetTrust(ctx context.Context, project, folder string, yes bool) error {
	if byAgent(ctx) {
		return fmt.Errorf("%w: only a person says whether a project is trusted", ErrRefused)
	}
	answer, kind := TrustNo, projectUntrusted
	if yes {
		answer, kind = TrustYes, projectTrusted
	}
	err := e.write(ctx, journal.Person, func(c *change) error {
		if project == "" {
			p, err := ProjectAt(c, folder)
			if err != nil {
				return err
			}
			project = p.ID
		}
		if project == "" {
			kept, there, err := connection(c, folder)
			if err != nil || there && kept.Trust == answer {
				return err
			}
			if !there {
				kept = Connection{Path: RealFolder(folder), At: c.now}
			}
			kept.Trust = answer
			if err := c.PutConnection(kept); err != nil {
				return err
			}
			return c.event(journal.Scope{}, kind, kept.Path)
		}
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		folder = p.Path
		if p.Trust == answer {
			return nil
		}
		p.Trust = answer
		// A later yes starts nothing by itself, so a no switches the autopilot off, as disconnecting does.
		off := !yes && p.Autopilot != Off
		if off {
			p.Autopilot = Off
		}
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		if err := c.event(journal.Scope{Project: p.ID}, kind, ""); err != nil || yes {
			return err
		}
		if off {
			if err := c.event(journal.Scope{Project: p.ID}, "autopilot.switched", string(Off)); err != nil {
				return err
			}
		}
		if err := c.pauseAll(e, p.ID); err != nil {
			return err
		}
		if err := c.holdAll(p.ID); err != nil {
			return err
		}
		return c.leaveChanges(p.ID)
	})
	if err == nil && !yes {
		e.way().revoke(project, folder)
	}
	return err
}

// pauseAll asks every run of the project that runs, is about to, or talks, to pause after its stage. One
// that waits for the person is refused by the gate when they answer.
func (c *change) pauseAll(e *Engine, project string) error {
	for _, status := range []RunStatus{RunRunning, RunReady, RunWaiting} {
		runs, err := c.Runs(RunFilter{Project: project, Status: status})
		if err != nil {
			return err
		}
		for _, r := range runs {
			if r.Status == RunWaiting && r.Need != NeedDiscussed {
				continue
			}
			// One that is being cancelled ends anyway.
			if err := e.pause(c, r.ID, LeftUntrusted); err != nil && !errors.Is(err, ErrRefused) {
				return err
			}
		}
	}
	return nil
}

// holdAll holds what Reel would do by itself once the project is trusted again: a merge that is waited
// for, and a script that is due. A person lets either go.
func (c *change) holdAll(project string) error {
	runs, err := c.Runs(RunFilter{Project: project, Status: RunCompleted, Unsettled: true})
	if err != nil {
		return err
	}
	for _, r := range runs {
		pull, err := PullOf(c, r.ID)
		if err != nil {
			return err
		}
		sent, err := c.sentPull(r.ID)
		if err != nil {
			return err
		}
		// A hold for a conversation ends with the conversation, which this no closes: it is written over.
		talk, err := HeldByTalk(c, r.ID)
		if err != nil {
			return err
		}
		// A question about a merge waits for the person anyway, except without stops, where Reel takes it
		// back by itself and merges.
		asks := pull.Waits() && r.Mode != AutopilotFree
		if r.Reach != reach.Merge || !sent || pull.Held && !talk || pull.Ended || asks {
			continue
		}
		if err := c.event(runScope(&r), pullHeld, LeftUntrusted); err != nil {
			return err
		}
	}
	open, err := openScripts(c, project)
	if err != nil {
		return err
	}
	for _, m := range open {
		s, err := ScriptsOf(c, m.Run, m.Moment)
		if err != nil {
			return err
		}
		r, err := c.Run(m.Run)
		if err != nil {
			return err
		}
		for _, one := range s.List {
			if one.State != ScriptDue {
				continue
			}
			if err := c.about(&r, one, ScriptHeldBack, scriptRecord{Why: HeldUntrusted}); err != nil {
				return err
			}
		}
	}
	return nil
}

// answeredAfterANo is the last answer about a project that was once told no, empty for one that never was.
func (c *change) answeredAfterANo(project string) (last journal.Event, err error) {
	events, err := c.RunEvents(EventFilter{Types: []string{projectTrusted, projectUntrusted}})
	if err != nil {
		return last, err
	}
	var no bool
	for _, e := range events {
		if e.Project == project {
			no = no || e.Type == projectUntrusted
			if e.Seq > last.Seq {
				last = e
			}
		}
	}
	if !no {
		return journal.Event{}, nil
	}
	return last, nil
}

// leaveChanges leaves open every change of the project's files that waits to be merged. One still being
// sent stays as it is: what of it has arrived is not known here.
func (c *change) leaveChanges(project string) error {
	for _, kind := range ChangeKinds() {
		all, err := c.FileChanges(project, kind)
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.State != ChangeWaiting {
				continue
			}
			one.State, one.Reason, one.UpdatedAt = ChangeOpened, LeftUntrusted, c.now
			if err := c.UpdateFileChange(one); err != nil {
				return err
			}
			if err := c.event(journal.Scope{Project: project}, one.Kind.word()+"."+string(one.State), one.Reason); err != nil {
				return err
			}
		}
	}
	return nil
}

// Ending is how a no reaches work that is inside: whoever entered says with With what ends it.
type Ending struct {
	mu    sync.Mutex
	end   func()
	ended bool
}

// With names what ends the work. Where the no came first, it is ended at once.
func (e *Ending) With(end func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended {
		go end()
		return
	}
	e.end = end
}

func (e *Ending) fire() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ended = true
	if e.end != nil {
		go e.end()
	}
}

// revoke ends what is inside the project or folder that can be ended.
func (g *WorkGate) revoke(project, folder string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for w := range g.inside {
		if w.Ending != nil && (project != "" && w.Project == project || folder != "" && w.Folder != "" && SameFolder(w.Folder, folder)) {
			w.Ending.fire()
		}
	}
}
