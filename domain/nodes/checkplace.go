package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/workspace"
)

// CheckPlace is where a person set a project's checks to run. Kept on this Mac alone: a repository
// cannot allow itself anything.
type CheckPlace string

const (
	PlaceUnchosen  CheckPlace = ""
	PlaceContainer CheckPlace = "container"
	PlaceMac       CheckPlace = "mac"
)

// Consent is the container as a person allowed it.
type Consent struct {
	Name   string            `json:"name"`
	User   string            `json:"user"`
	Mounts []workspace.Mount `json:"mounts"`
	At     time.Time         `json:"at"`
}

// Consent is what the person allowed, false while nothing is.
func (p Project) Consent() (c Consent, ok bool) {
	return c, p.PlaceConsent != "" && json.Unmarshal([]byte(p.PlaceConsent), &c) == nil
}

// TamperedFiles are the files that changed during a check and that the person has not looked at yet.
func (p Project) TamperedFiles() []string {
	if p.Tampered == "" {
		return nil
	}
	return strings.Split(p.Tampered, "\n")
}

const (
	checkPlace = "project.check_place"
	gitChanged = "project.git_changed"
	GitLooked  = "project.git_looked"
)

// AllowContainer is a person's yes to the container as it was shown: its name, its user and its
// mounts.
func (e *Engine) AllowContainer(ctx context.Context, project string, c workspace.Container) error {
	now := e.Now().UTC()
	consent, err := json.Marshal(Consent{Name: c.Name, User: c.User, Mounts: c.Mounts, At: now})
	if err != nil {
		return err
	}
	return e.setPlace(ctx, project, PlaceContainer, c.Digest(), string(consent))
}

// SetCheckPlace moves the checks to this Mac or takes every choice back. A container is chosen by
// AllowContainer alone, which names what was shown.
func (e *Engine) SetCheckPlace(ctx context.Context, project string, place CheckPlace) error {
	if place != PlaceMac && place != PlaceUnchosen {
		return fmt.Errorf("%w: the checks are moved to this Mac or left unchosen; a container is allowed as it is shown", ErrRefused)
	}
	return e.setPlace(ctx, project, place, "", "")
}

func (e *Engine) setPlace(ctx context.Context, project string, place CheckPlace, digest, consent string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.CheckPlace == place && p.PlaceDigest == digest {
			return err
		}
		p.CheckPlace, p.PlaceDigest, p.PlaceConsent = place, digest, consent
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, checkPlace, string(place))
	})
}

// HoldGit holds git off the project whose folder is repository, keeps which files changed and
// suspends an autopilot that is on. Git is held before anything is written: a store that fails
// must not leave it free.
func (e *Engine) HoldGit(ctx context.Context, repository string, files []string) error {
	workspace.HoldGit(repository)
	return e.write(ctx, journal.Reel, func(c *change) error {
		projects, err := c.Projects()
		if err != nil {
			return err
		}
		at := slices.IndexFunc(projects, func(p Project) bool { return SameFolder(p.Path, repository) })
		if at < 0 {
			return fmt.Errorf("%w: no project lies where files changed", ErrNotFound)
		}
		p := projects[at]
		all := append(p.TamperedFiles(), files...)
		slices.Sort(all)
		all = slices.Compact(all)
		if strings.Join(all, "\n") == p.Tampered {
			return nil
		}
		// What Reel was to look at again becomes the person's, who is told of each: a new end promises no look.
		// One that cannot be read must not keep the change from being recorded.
		runs, err := c.Runs(RunFilter{Project: p.ID, Status: RunCompleted, Reach: reach.Merge})
		if err != nil {
			return err
		}
		for _, r := range runs {
			pull, _ := PullOf(c, r.ID)
			if left, _, err := LeftPullOf(c, r, pull); err != nil || left.Looks.IsZero() {
				continue
			} else if err := c.event(runScope(&r), PullLeft, left.Reason); err != nil {
				return err
			}
		}
		p.Tampered = strings.Join(all, "\n")
		// A reason that passes by itself gives way to this one, which does not.
		suspended := p.Autopilot != Off && (p.Suspended == "" || p.Autopilot == Free && !strings.HasPrefix(p.Suspended, GitFilesChanged))
		if suspended {
			p.Suspended = GitFilesChanged + ": " + strings.Join(all, ", ") +
				". Look at them, press \"I have looked\" in the project's settings, then resume the autopilot."
		}
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		if err := c.event(journal.Scope{Project: p.ID}, gitChanged, p.Tampered); err != nil || !suspended {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, suspendedEvent, p.Suspended)
	})
}

// HoldStored holds git off every project whose changes nobody has looked at. The daemon asks it
// before anything that starts git.
func (e *Engine) HoldStored(ctx context.Context) error {
	return e.Store.Read(ctx, func(tx Tx) error {
		projects, err := tx.Projects()
		if err != nil {
			return err
		}
		// One that is connected again is not free of it either.
		gone, err := tx.Disconnected()
		for _, p := range append(projects, gone...) {
			if p.Tampered != "" {
				workspace.HoldGit(p.Path)
			}
		}
		return err
	})
}

// Looked is a person's word that they have looked at the files. A suspended autopilot stays so until
// they resume it.
func (e *Engine) Looked(ctx context.Context, project string) error {
	var root string
	err := e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil {
			return err
		}
		root = p.Path
		if p.Tampered == "" {
			return nil
		}
		p.Tampered = ""
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, GitLooked, "")
	})
	if err == nil {
		workspace.ReleaseGit(root)
	}
	return err
}

// SawShared keeps the folder of this Mac that Devilbox was last seen to share. With it a project in
// that folder waits while Docker is silent.
func (e *Engine) SawShared(ctx context.Context, folder string) error {
	var known bool
	if err := e.Store.Read(ctx, func(tx Tx) error {
		m, err := tx.Machine()
		known = m.SharedFolder == folder
		return err
	}); err != nil || known || folder == "" {
		return err
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		m, err := c.Machine()
		if err != nil {
			return err
		}
		m.SharedFolder = folder
		return c.UpdateMachine(m)
	})
}
