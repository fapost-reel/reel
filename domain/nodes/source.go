package nodes

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/process"
)

// Instruction is the text a node's agent is told: the one its run pinned, whatever Reel and the
// project say by now.
func (e *Engine) Instruction(ctx context.Context, node string) ([]byte, error) {
	var n Node
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		n, err = tx.Node(node)
		return err
	}); err != nil {
		return nil, err
	}
	if !artifacts.IsDigest(n.InstructionVersion) {
		return nil, fmt.Errorf("%w: the node has no instruction, its version is %q", ErrNotFound, n.InstructionVersion)
	}
	return e.Content.Get(ctx, n.InstructionVersion)
}

// Told is what a stage of a run is told about the project, and what the choice of it went by.
type Told struct {
	Text           []byte
	Stage          string
	Files, Domains []string
	Given          []knowledge.Given
	// Past are the findings of other tasks the text names, "<task> <id>" each.
	Past []string
}

// Knowledge is what a stage of a run is told about the project: the documents of the run's base
// commit that Jig would have it read, for the files its inputs speak of and the domains its task
// names now. Knowledge that cannot be chosen from is knowledge.ErrInvalid.
func (e *Engine) Knowledge(ctx context.Context, run, stage string, inputs []executors.Input) (Told, error) {
	told := Told{Stage: stage}
	var r Run
	var p Project
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		if r, err = tx.Run(run); err != nil {
			return err
		}
		p, err = tx.Project(r.Project)
		return err
	}); err != nil {
		return told, err
	}
	base, err := e.Source.Knowledge(ctx, p.Path, r.BaseCommit)
	if err != nil {
		return told, err
	}
	// The files of a task whose folder is gone name no domain.
	task, err := e.Tasks.Read(p.Path, r.Task)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return told, err
	}
	told.Domains = task.Domains
	s, _ := r.Route.Stage(stage)
	told.Files = touched(base.Tree, s.Output, inputs)
	chosen, err := knowledge.Resolve(base, knowledge.Selectors{Stage: jigStage(r.Route, stage), Files: told.Files, Domains: told.Domains})
	if err != nil {
		return told, err
	}
	told.Text, told.Given = knowledge.Request(base, chosen)
	if s.Settles && e.Keeper != nil && len(base.Docs) > 0 {
		more, err := e.settlingText(ctx, r, p)
		if err != nil {
			return told, err
		}
		told.Text = append(told.Text, more...)
	}
	if s.Grounds {
		open, err := e.openText(ctx, r, s.Named, inputs)
		if err != nil {
			return told, err
		}
		told.Text = append(told.Text, open...)
	}
	refused, err := e.refusedText(ctx, r.ID, stage)
	if err != nil {
		return told, err
	}
	told.Text = append(told.Text, refused...)
	if !slices.Contains(checksPast, stage) {
		return told, nil
	}
	lines, named, err := e.past(ctx, p, r.Task, told.Files)
	if err != nil {
		return told, err
	}
	if told.Past = named; len(lines) > 0 {
		told.Text = fmt.Appendf(told.Text, pastSection, strings.Join(lines, "\n"))
	}
	return told, nil
}

// jigStage is the name documents know a stage by: Jig has one review and one plan where Reel has
// a stage for each reader. A gated route checks a design, and reads a repair after the review of
// its architecture.
func jigStage(route process.Route, stage string) string {
	// Whatever a route calls the stage that writes the change, the gate of the knowledge asks by
	// Jig's name, so the stage is given by it.
	if s, _ := route.Stage(stage); s.Output == artifacts.Change {
		return "implement"
	}
	switch stage {
	case "plan-check":
		if route.Gated() {
			return "design"
		}
		return "plan"
	case "review-behaviour", "review-standards":
		return "review"
	case process.ReReview:
		if _, at := route.Stage(stage); at >= 0 && route.Stages[at].Name == "architecture-review" {
			return "architecture-review"
		}
		return "review"
	}
	return stage
}

// touched are the files a stage is about: those of the change it is given. Without one, and for a
// stage that writes the change, also those its brief, discovery, design, specification, alternatives
// and plan name.
func touched(tree map[string]knowledge.File, output artifacts.Kind, inputs []executors.Input) []string {
	var files []string
	changed := false
	for _, in := range inputs {
		if in.Kind != artifacts.Change {
			continue
		}
		if c, err := artifacts.ParseChange(in.Content); err == nil {
			changed = true
			files = append(files, artifacts.ChangedPaths(c.Patch)...)
		}
	}
	if !changed || output == artifacts.Change {
		for _, in := range inputs {
			if slices.Contains([]artifacts.Kind{artifacts.Brief, artifacts.Discovery, artifacts.Design, artifacts.Specification, artifacts.Alternatives, artifacts.Plan}, in.Kind) {
				files = append(files, knowledge.Named(tree, string(in.Content))...)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// Gave records what an attempt was given: what the choice went by, then one line for each document
// handed to it whole, with its hash and the reason.
func (e *Engine) Gave(ctx context.Context, attempt string, told Told) error {
	list := func(items []string) string {
		names := make([]string, len(items))
		for i, item := range items {
			names[i] = written(item)
		}
		return cmp.Or(strings.Join(names, ", "), "none")
	}
	said := []string{fmt.Sprintf("stage: %s; files: %s; domains: %s", told.Stage, list(told.Files), list(told.Domains))}
	for _, g := range told.Given {
		said = append(said, givenLine(g))
	}
	if len(told.Past) > 0 {
		said = append(said, "findings\t"+list(told.Past))
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		a, err := c.Attempt(attempt)
		if err != nil {
			return err
		}
		n, err := c.Node(a.Node)
		if err != nil {
			return err
		}
		r, err := c.Run(n.Run)
		if err != nil {
			return err
		}
		return c.event(attemptScope(&r, &n, &a), knowledgeGiven, strings.Join(said, "\n"))
	})
}

// Process is a project's process at a commit, with the person's choice of models over it. Its
// routes are for showing and for what is begun outside a run: a run stores the source's own.
func (e *Engine) Process(ctx context.Context, project, commit string) (process.Process, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return process.Process{}, err
	}
	m, err := ModelsOf(p.Models)
	if err != nil {
		return process.Process{}, err
	}
	proc, err := e.Source.Process(ctx, p.Path, commit)
	if err != nil {
		return proc, err
	}
	return m.Over(proc), nil
}

// keepInstructions keeps the text of every stage of a route under its version, before the
// transaction that names it.
func (e *Engine) keepInstructions(ctx context.Context, p process.Process, route process.Route) error {
	stages := route.Stages
	if route.HasReReview() {
		stages = append(slices.Clone(stages), route.ReReview)
	}
	for _, s := range stages {
		// Reel's own stage tells nobody anything.
		if s.Executor.Runtime == executors.Reel {
			continue
		}
		text, ok := p.Instructions[s.InstructionVersion]
		if !ok || artifacts.Digest(text) != s.InstructionVersion {
			return fmt.Errorf("%w: the stage %s has no instruction of the version %q", process.ErrInvalid, s.Name, s.InstructionVersion)
		}
		kept, err := e.Content.Put(ctx, text)
		if err != nil {
			return err
		}
		// A node names its text by the version, so the text has to be found under it.
		if kept != s.InstructionVersion {
			return fmt.Errorf("%w: the instruction of the stage %s was kept under another name, %q", ErrRefused, s.Name, kept)
		}
	}
	return nil
}
