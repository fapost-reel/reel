package nodes

import (
	"context"

	"fmt"
	"strconv"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/settings"
)

// Team is what a project's team file sets at a commit.
func (e *Engine) Team(ctx context.Context, project, commit string) (settings.Team, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return settings.Team{}, err
	}
	return e.Source.Team(ctx, p.Path, commit)
}

func within(what string, n, highest int) error {
	if n < 1 || n > highest {
		return fmt.Errorf("%w: %s is 1 to %d, not %d", ErrRefused, what, highest, n)
	}
	return nil
}

// SetParallel moves how many autopilot runs of a project run at a time. Only a person does.
func (e *Engine) SetParallel(ctx context.Context, project string, n int) error {
	if err := within("the number of tasks at a time", n, settings.MaxParallel); err != nil {
		return err
	}
	return e.setNumber(ctx, project, "project.parallel", n, func(p *Project) *int { return &p.Parallel })
}

// SetChecksWait moves how many minutes a project's pull request is waited on before a merge. Only
// a person does.
func (e *Engine) SetChecksWait(ctx context.Context, project string, minutes int) error {
	if err := within("the wait for checks in minutes", minutes, settings.MaxChecksWait); err != nil {
		return err
	}
	return e.setNumber(ctx, project, "project.checks_wait", minutes, func(p *Project) *int { return &p.ChecksWait })
}

// setNumber writes one number of a project with its event; the number it has already writes none.
func (e *Engine) setNumber(ctx context.Context, project, kind string, n int, field func(*Project) *int) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || *field(&p) == n {
			return err
		}
		*field(&p) = n
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, kind, strconv.Itoa(n))
	})
}

// SetMachineParallel moves how many autopilot runs run at a time on the whole machine. Only a
// person does.
func (e *Engine) SetMachineParallel(ctx context.Context, n int) error {
	if err := within("the number of runs at a time on this machine", n, settings.MaxMachineParallel); err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil || m.Parallel == n {
			return err
		}
		m.Parallel = n
		if err := c.UpdateMachine(m); err != nil {
			return err
		}
		return c.event(journal.Scope{}, "machine.parallel", strconv.Itoa(n))
	})
}

// SetSpokenLanguage chooses the language agents speak to the person in, "" for the one they write in.
// Only a person does.
func (e *Engine) SetSpokenLanguage(ctx context.Context, code string) error {
	return e.setLanguage(ctx, code, "machine.spoken_language", func(m *Machine) *string { return &m.Spoken })
}

// SetDocumentsLanguage chooses the language of documents in projects that name none, "" for none:
// then it is that of what was merged lately, and without that the brief's. Only a person does.
func (e *Engine) SetDocumentsLanguage(ctx context.Context, code string) error {
	return e.setLanguage(ctx, code, "machine.documents_language", func(m *Machine) *string { return &m.Documents })
}

func (e *Engine) setLanguage(ctx context.Context, code, kind string, of func(*Machine) *string) error {
	if code != "" && settings.LanguageName(code) == "" {
		return fmt.Errorf("%w: Reel knows no language %q", ErrRefused, code)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		m, err := c.Machine()
		if err != nil || *of(&m) == code {
			return err
		}
		*of(&m) = code
		if err := c.UpdateMachine(m); err != nil {
			return err
		}
		return c.event(journal.Scope{}, kind, code)
	})
}

// SetDepth moves how much of its routes a person's tasks of the project take unless one says so
// itself. A hotfix is one task's and no setting. A run that has started keeps its route.
func (e *Engine) SetDepth(ctx context.Context, project string, depth process.Depth) error {
	if depth != process.Full && depth != process.Lean {
		return fmt.Errorf("%w: the depth of a route is full or lean, not %q", ErrRefused, depth)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Depth == depth {
			return err
		}
		p.Depth = depth
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, "project.depth", string(depth))
	})
}

// SetConversations moves what the agent a person talks with remembers. Only a person does, and a
// conversation under way goes on as it began.
func (e *Engine) SetConversations(ctx context.Context, project string, v Conversations) error {
	if v != OneConversation && v != NewConversation {
		return fmt.Errorf("%w: conversations are one or new, not %q", ErrRefused, v)
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.Conversations == v {
			return err
		}
		p.Conversations = v
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: p.ID}, "project.conversations", string(v))
	})
}
