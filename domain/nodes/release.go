package nodes

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/release"
)

// The run of a release is a manual run, so a person decides for it, that works in a tree of Reel's
// own. Its route is Reel's, whatever class the task or a stage names.

// PrepareRelease chooses the id and the branch names of the run of a release of the task.
func (e *Engine) PrepareRelease(ctx context.Context, project, task, base string) (Prepared, error) {
	return e.prepare(ctx, project, task, base, process.T2)
}

// StartRelease starts the run of a release in the tree made for it, told what content says, a
// release artifact. begun.Level is the level of the project the base was chosen for. A person does.
func (e *Engine) StartRelease(ctx context.Context, project, task string, chosen Prepared, tree string, begun Begun, content []byte) (Run, error) {
	if byAgent(ctx) {
		return Run{}, fmt.Errorf("%w: a release is prepared by a person, on its page", ErrRefused)
	}
	if task != chosen.task {
		return Run{}, fmt.Errorf("%w: what was prepared is of another task", ErrRefused)
	}
	if err := artifacts.Check(artifacts.Release, content); err != nil {
		return Run{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	if err := ReleaseTellable(content); err != nil {
		return Run{}, err
	}
	p, err := e.project(ctx, project)
	if err != nil {
		return Run{}, err
	}
	if err := e.Drivable(ctx, p.Path); err != nil {
		return Run{}, err
	}
	chosen.release, chosen.kind = content, kindRelease
	return e.start(ctx, project, task, chosen.base, tree, []Begun{begun}, &chosen, func(c *change, p Project) (Mode, error) {
		switch {
		case !filepath.IsAbs(tree) || filepath.Clean(tree) == p.Path:
			return "", fmt.Errorf("%w: a release needs a tree of its own", ErrRefused)
		case p.Reach != begun.Level:
			return "", fmt.Errorf("%w: %w while the release was being prepared: press Prepare again", ErrRefused, ErrLevelMoved)
		}
		return Manual, nil
	})
}

// ReleaseTellable refuses a content with what looks like a secret: titles of commits and the person's
// rules go into it. A title is named by its commit alone, for the refusal goes to the log.
func ReleaseTellable(content []byte) error {
	kinds := artifacts.FindSecrets(content)
	if len(kinds) == 0 {
		return nil
	}
	where := "what the release is told"
	if told, err := artifacts.ParseRelease(content); err == nil {
		for _, c := range told.Changes {
			if len(artifacts.FindSecrets([]byte(c.Title))) > 0 {
				where = fmt.Sprintf("the title of the commit %.7s", c.Commit)
				break
			}
		}
	}
	return fmt.Errorf("%w: %s holds what looks like a secret (%s), and no agent is given one: make this release by hand", ErrRefused, where, strings.Join(kinds, ", "))
}

// errReleaseClass refuses a word on the class of a release's run.
var errReleaseClass = fmt.Errorf("%w: a release has one route, whatever its class", ErrRefused)

// ReleaseNumber is the id of the question a release's analysis asks: which number it gets.
const ReleaseNumber = "release_number"

// asksNumber reports whether the number is among the questions.
func asksNumber(questions []artifacts.Question) bool {
	return slices.ContainsFunc(questions, func(q artifacts.Question) bool { return q.ID == ReleaseNumber })
}

// NumberAnswered is what a person answered in the run on the number of its release, "" where nobody
// did: an answer Reel took by itself is none.
func NumberAnswered(ctx context.Context, tx Tx, content Content, r Run) (answer string, err error) {
	// Notes written again keep the number chosen for the run they replace, until one is chosen anew.
	runs, err := chain(tx, r)
	if err != nil {
		return "", err
	}
	var ns []Node
	for _, run := range runs {
		list, err := tx.Nodes(run.ID)
		if err != nil {
			return "", err
		}
		ns = append(ns, list...)
	}
	list, err := tx.Artifacts(r.Project, r.Task)
	if err != nil {
		return "", err
	}
	for _, a := range list {
		if a.Kind != artifacts.Answers || a.Producer.Actor != journal.Person ||
			!slices.ContainsFunc(ns, func(n Node) bool { return slices.Contains(a.Inputs, n.Output) && n.Output != "" }) {
			continue
		}
		b, err := content.Get(ctx, a.Digest)
		if err != nil {
			return "", err
		}
		answers, err := artifacts.ParseAnswers(b)
		if err != nil {
			return "", err
		}
		for _, x := range answers {
			if x.ID == ReleaseNumber {
				answer = x.Choice
			}
		}
	}
	return answer, nil
}

// told is what the node of a release's run is told of the release.
func (e *Engine) told(ctx context.Context, tx Tx, n Node) (artifacts.ReleaseContent, error) {
	for _, id := range n.Inputs {
		a, err := tx.Artifact(id)
		if err != nil {
			return artifacts.ReleaseContent{}, err
		}
		if a.Kind == artifacts.Release {
			b, err := e.Content.Get(ctx, a.Digest)
			if err != nil {
				return artifacts.ReleaseContent{}, err
			}
			return artifacts.ParseRelease(b)
		}
	}
	return artifacts.ReleaseContent{}, fmt.Errorf("%w: the run is told of no release", ErrNotFound)
}

// laterNumber refuses an answer on the number that is not later than the last release's. A project
// whose numbers are of another form is the judge of its own.
func (e *Engine) laterNumber(ctx context.Context, tx Tx, n Node, answers []artifacts.Answer) error {
	i := slices.IndexFunc(answers, func(a artifacts.Answer) bool { return a.ID == ReleaseNumber })
	if i < 0 {
		return nil
	}
	told, err := e.told(ctx, tx, n)
	if err != nil {
		return err
	}
	last, choice := told.Last.Number, answers[i].Choice
	if release.Valid(last) && !(release.Valid(choice) && release.Later(last, choice)) {
		return fmt.Errorf("%w: %q is not a number later than %s, the last release: give it as X.Y.Z", ErrRefused, choice, last)
	}
	return nil
}

// releaseInput adds to the inputs of a node of a release's run what the run is told, as its first
// node has it.
func (c *change) releaseInput(r *Run, inputs []string) ([]string, error) {
	ns, err := c.Nodes(r.ID)
	if err != nil || len(ns) == 0 {
		return inputs, err
	}
	for _, id := range ns[0].Inputs {
		a, err := c.Artifact(id)
		if err != nil {
			return nil, err
		}
		if a.Kind == artifacts.Release && !slices.Contains(inputs, id) {
			inputs = append(slices.Clone(inputs), id)
		}
	}
	return inputs, nil
}

// holds is why the report of a release's change does not hold against the files of the run and of
// its base, "" where it does. What cannot be read holds nothing up, so it is a why too.
func (e *Engine) holds(ctx context.Context, run Run, root, released string, change []byte) (why string, err error) {
	content, err := e.Content.Get(ctx, released)
	if err != nil {
		return "", err
	}
	told, err := artifacts.ParseRelease(content)
	if err != nil {
		return "", err
	}
	var answer string
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		answer, err = NumberAnswered(ctx, tx, e.Content, run)
		return err
	}); err != nil {
		return "", err
	}
	made, err := artifacts.ParseChange(change)
	if err != nil {
		return err.Error(), nil
	}
	report, err := artifacts.ParseReleaseReport(made.Summary)
	if err != nil {
		return err.Error(), nil
	}
	read := func(get func(name string) ([]byte, bool, error)) func(string) (string, bool, error) {
		return func(name string) (string, bool, error) {
			if e.Files == nil {
				return "", false, errors.New("this Reel reads no files of a release")
			}
			b, found, err := get(name)
			return string(b), found, err
		}
	}
	if err := artifacts.CheckRelease(told, report, answer, artifacts.ReleaseFiles{
		Now:    read(func(name string) ([]byte, bool, error) { return e.Files.InTree(ctx, run.Tree, name) }),
		Before: read(func(name string) ([]byte, bool, error) { return e.Files.AtCommit(ctx, root, run.BaseCommit, name) }),
	}); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

// NoteThrough writes into Jig's state of a release's task how far the notes of the run go: its base.
// It does nothing for any other run.
func (e *Engine) NoteThrough(ctx context.Context, run string) error {
	var r Run
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		r, err = tx.Run(run)
		return err
	}); err != nil || !r.Release {
		return err
	}
	p, err := e.project(ctx, r.Project)
	if err != nil {
		return err
	}
	return e.Tasks.SetNotesThrough(p.Path, r.Task, r.BaseCommit)
}
