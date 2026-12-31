package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/release"
	"github.com/fapost-reel/reel/domain/settings"
	"github.com/fapost-reel/reel/domain/workspace"
)

// ReleaseAsk is what a person says beside the press that prepares a release.
type ReleaseAsk struct {
	// Prefix chooses the tags where a project has several and no rules that say.
	Prefix *string
	// From is the commit a first release counts from, "" for all of the branch.
	From string
	// Rules and Raises are the person's answers where the project has no rules that can be read.
	Rules  *release.Rules
	Raises string
	// told is what the run whose notes are written again was told.
	told *artifacts.ReleaseContent
}

// ErrReleaseRules says that the project has no rules of a release that can be read, so that the
// person is asked for them.
var ErrReleaseRules = errors.New("the rules of a release are asked")

// ErrNoReleaseRules says beside it that nothing is wrong: the project has no document of them yet.
var ErrNoReleaseRules = errors.New("the project has none yet")

// releaseRules are the rules as a commit has them, checked against its files; found false says that
// the commit has no document of them at all.
func (l *Leader) releaseRules(ctx context.Context, root, commit string) (rules release.Rules, found bool, err error) {
	if l.Engine.Files == nil {
		return rules, true, errors.New("this Reel reads no files of a release")
	}
	text, found, err := l.Engine.Files.AtCommit(ctx, root, commit, artifacts.ReleaseRulesFile)
	if err != nil {
		return rules, true, fmt.Errorf("%s cannot be read: %w", artifacts.ReleaseRulesFile, err)
	}
	if !found {
		return rules, false, fmt.Errorf("the default branch has no %s", artifacts.ReleaseRulesFile)
	}
	if rules, err = release.ReadRules(text); err != nil {
		return rules, true, fmt.Errorf("%s: %w", artifacts.ReleaseRulesFile, err)
	}
	return rules, true, l.releaseFiles(ctx, root, commit, rules)
}

// answeredRules are the rules a person answered for an earlier run of the task, as the newest of
// them was told their text; "" where none was.
func (l *Leader) answeredRules(ctx context.Context, project, task string) (release.Rules, string, error) {
	var digests []string
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		all, err := tx.Artifacts(project, task)
		for _, a := range all {
			if a.Kind == artifacts.Release {
				digests = append(digests, a.Digest)
			}
		}
		return err
	}); err != nil || len(digests) == 0 {
		return release.Rules{}, "", err
	}
	content, err := l.Engine.Content.Get(ctx, digests[len(digests)-1])
	if err != nil {
		return release.Rules{}, "", err
	}
	told, err := artifacts.ParseRelease(content)
	if err != nil || told.Document == "" {
		return release.Rules{}, "", err
	}
	rules, err := release.ReadRules([]byte(told.Document))
	return rules, told.Document, err
}

// releaseFiles refuses rules whose files a release could not write: the number's has to be there, and
// neither may be led to by a link.
func (l *Leader) releaseFiles(ctx context.Context, root, commit string, rules release.Rules) error {
	for _, name := range []string{rules.Number, rules.Notes} {
		if name == "" {
			continue
		}
		if !release.OwnFile(name) {
			return fmt.Errorf("%q is not a file of the project", name)
		}
		_, found, err := l.Engine.Files.AtCommit(ctx, root, commit, name)
		if err != nil {
			return fmt.Errorf("%s cannot be read: %w", name, err)
		}
		if !found && name == rules.Number {
			return fmt.Errorf("the default branch has no %s, which is to hold the number", name)
		}
	}
	return nil
}

// releasePoint is what a release is prepared from: one reading of the default branch and the rules
// at its tip.
type releasePoint struct {
	since release.Since
	known release.Described
	rules release.Rules
	// document is the text of rules the branch does not have yet.
	document string
}

// releaseAt reads the branch and the rules anew. The commits, the rules and the base of the run are
// all of one tip.
func (l *Leader) releaseAt(ctx context.Context, p nodes.Project, task string, ask ReleaseAsk) (out releasePoint, err error) {
	known, err := l.described(ctx, p.ID)
	if err != nil {
		return out, err
	}
	read := func(prefix *string) (release.Since, error) {
		forge, cancel := context.WithTimeout(ctx, forgeWithin)
		defer cancel()
		since, err := l.Releases.SinceRelease(forge, p.Path, p.Account, prefix, known)
		if err != nil {
			return since, fmt.Errorf("%w: the default branch could not be read, so nothing was started: %w: try again", nodes.ErrRefused, err)
		}
		return since, nil
	}
	since, err := read(ask.Prefix)
	if err != nil {
		return out, err
	}
	tip := since.Tip
	// With several prefixes and none of them chosen the reading tells the tip and picks no release.
	several := len(since.Prefixes) > 1
	chosen := ask.Prefix != nil && slices.Contains(since.Prefixes, *ask.Prefix)
	rules, found, broken := l.releaseRules(ctx, p.Path, tip)
	// What the person answered before stands while the branch has no rules at all.
	if !found && ask.Rules == nil {
		if rules, out.document, err = l.answeredRules(ctx, p.ID, task); err != nil {
			return out, err
		}
		if out.document != "" {
			broken = l.releaseFiles(ctx, p.Path, tip, rules)
		}
	}
	// What the person answered for the run being replaced stands over a document that cannot be read.
	if broken != nil && ask.Rules == nil && ask.told != nil {
		rules = release.Rules{Number: ask.told.Rules.Number, Notes: ask.told.Rules.Notes, Tag: ask.told.Rules.Tag}
		out.document, broken = ask.told.Document, l.releaseFiles(ctx, p.Path, tip, rules)
	}
	prefix, says := rules.Prefix()
	switch {
	case !several:
	case says && broken == nil && !slices.Contains(since.Prefixes, prefix):
		return out, fmt.Errorf("%w: the rules say the tags begin with %q, and no tag does", nodes.ErrRefused, prefix)
	case says && broken == nil && (!chosen || *ask.Prefix != prefix):
		if since, err = read(&prefix); err != nil {
			return out, err
		}
		if since.Tip != tip {
			return out, fmt.Errorf("%w: the default branch moved while it was read: press again", nodes.ErrRefused)
		}
	case !chosen:
		return out, fmt.Errorf("%w: the tags have several prefixes: choose on the page whose release this is", nodes.ErrRefused)
	}
	if broken != nil {
		if ask.Rules == nil {
			if !found && out.document == "" {
				return out, fmt.Errorf("%w: %w: %w: %w", nodes.ErrRefused, ErrReleaseRules, ErrNoReleaseRules, broken)
			}
			return out, fmt.Errorf("%w: %w: %w", nodes.ErrRefused, ErrReleaseRules, broken)
		}
		rules = *ask.Rules
		text, err := release.WriteRules(rules, ask.Raises, l.Engine.Now().Format(time.DateOnly))
		if err == nil {
			err = l.releaseFiles(ctx, p.Path, tip, rules)
		}
		if err != nil {
			return out, fmt.Errorf("%w: %w: %w", nodes.ErrRefused, ErrReleaseRules, err)
		}
		out.document = string(text)
	}
	if rules.Number == "" && rules.Notes == "" {
		return out, fmt.Errorf("%w: the number is in the tag only and no notes are kept, so a release would change nothing in the project: Reel cannot prepare it yet; keep a notes file, and it can", nodes.ErrRefused)
	}
	out.since, out.rules, out.known = since, rules, known
	return out, nil
}

// releaseContent is what the run of a release is told.
func (l *Leader) releaseContent(ctx context.Context, p nodes.Project, at releasePoint, from string, old *replaced) ([]byte, error) {
	since := at.since
	refuse := func(why string) ([]byte, error) { return nil, fmt.Errorf("%w: %s", nodes.ErrRefused, why) }
	if since.Untagged && at.rules.Tag != "" {
		return refuse("the last release is merged and not tagged: tag it first")
	}
	if from != "" {
		if since.Release != "" || since.Recorded || since.Tag.Name != "" {
			return refuse("a commit to count from is named for a first release alone")
		}
		n := slices.IndexFunc(since.Commits, func(c release.Commit) bool { return c.SHA == from })
		if n < 0 {
			return refuse("that commit is not on the first-parent line of the default branch")
		}
		since.Commits = since.Commits[:n]
	}
	// What a finished run cannot be written again for is done from the start.
	again := "cancel the run and prepare anew"
	if old != nil && old.run.Status == nodes.RunCompleted {
		again = "press Prepare it anew"
	}
	// A first release written again counts from where it counted.
	if old != nil && old.told.Last.Number == "" && len(old.told.Changes) > 0 {
		oldest := old.told.Changes[len(old.told.Changes)-1].Commit
		n := slices.IndexFunc(since.Commits, func(c release.Commit) bool { return c.SHA == oldest })
		if n < 0 {
			return refuse("the default branch no longer holds what these notes counted from: " + again)
		}
		since.Commits = since.Commits[:n+1]
	}
	if len(since.Commits) == 0 {
		return refuse("nothing was merged since the last release")
	}
	read := Release{Since: since}
	if err := l.changesOfRelease(ctx, p, &read); err != nil {
		return nil, err
	}
	content := artifacts.ReleaseContent{
		Rules:    artifacts.ReleaseRules{Number: at.rules.Number, Notes: at.rules.Notes, Tag: at.rules.Tag},
		Document: at.document,
	}
	// A tag may tell of a release whose commit nothing shows.
	if since.Release != "" || since.Recorded || since.Tag.Name != "" {
		content.Last = artifacts.ReleaseLast{Number: since.Tag.Number, Tag: since.Tag.Name, Commit: since.Release}
		// A tag of an earlier release says nothing of the number of this one: Reel's record does.
		if since.Recorded && at.known.Number != "" && (since.Untagged || since.Tag.Name == "") {
			content.Last.Number, content.Last.Tag = at.known.Number, ""
		}
	}
	for _, c := range read.Changes {
		content.Changes = append(content.Changes, artifacts.ReleaseInputChange{Commit: c.Commit, Title: c.Title, Request: c.Request, Task: c.Task})
	}
	if old != nil {
		if content.Last != old.told.Last {
			return refuse("the last release is no longer the one these notes were written after: " + again)
		}
		content.Earlier = &old.earlier
	}
	return artifacts.EncodeRelease(content)
}

// AddToNotes writes the notes of the release of run again, from the branch as it is now.
func (l *Leader) AddToNotes(ctx context.Context, project, run string, hold func() (release func())) (nodes.Run, error) {
	return l.prepareRelease(ctx, project, ReleaseAsk{}, run, hold)
}

// PrepareRelease starts the run that prepares the planned release: a manual run in a tree of Reel's
// own, made as a fix's is, from the default branch as it is at this press. Everything is asked anew:
// what the page showed may be old. hold, which may be nil, is taken around making the run.
func (l *Leader) PrepareRelease(ctx context.Context, project string, ask ReleaseAsk, hold func() (release func())) (nodes.Run, error) {
	return l.prepareRelease(ctx, project, ask, "", hold)
}

// prepareRelease starts the run of the planned release, or with previous the one that writes the
// notes of that run again.
func (l *Leader) prepareRelease(ctx context.Context, project string, ask ReleaseAsk, previous string, hold func() (release func())) (nodes.Run, error) {
	var none nodes.Run
	// Before anything is asked or made.
	if nodes.ByAgent(ctx) {
		return none, fmt.Errorf("%w: a release is prepared by a person, on its page", nodes.ErrRefused)
	}
	if err := l.Engine.MayBegin(nodes.WorkRun); err != nil {
		return none, err
	}
	// The sweep of a start removes a tree that has no run, and this one has none until its run is written.
	if !l.swept.Load() {
		return none, errStarting
	}
	p, err := l.project(ctx, project)
	if err != nil {
		return none, err
	}
	if p.Tampered != "" {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, workspace.ErrGitHeld)
	}
	if err := l.Engine.Drivable(ctx, p.Path); err != nil {
		return none, err
	}
	// Held to the end: the plan is not changed under the run that is being made of it.
	l.planning.Lock()
	defer l.planning.Unlock()
	if level, _ := reach.Effective(p.Reach, p.Reach); level == reach.Commit {
		return none, fmt.Errorf("%w: at the level Commit Reel asks the forge nothing: choose the level Branch or a higher one", nodes.ErrRefused)
	}
	var task string
	var old *replaced
	if previous == "" {
		task, err = l.plannedRelease(ctx, project)
	} else {
		old, err = l.replacedRelease(ctx, project, previous)
		if err == nil {
			task, ask = old.run.Task, old.ask()
		}
	}
	if err != nil {
		return none, err
	}
	if err := l.Engine.Tasks.Unstarted(p.Path, task); err != nil {
		return none, err
	}
	at, err := l.releaseAt(ctx, p, task, ask)
	if err != nil {
		return none, err
	}
	if old != nil && at.since.Tip == old.run.BaseCommit {
		return none, fmt.Errorf("%w: nothing more was merged since the notes were written", nodes.ErrRefused)
	}
	content, err := l.releaseContent(ctx, p, at, ask.From, old)
	if err != nil {
		return none, err
	}
	base := at.since.Tip
	team, err := l.Engine.Team(ctx, project, base)
	if errors.Is(err, settings.ErrInvalid) {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	} else if err != nil {
		return none, err
	}
	proc, err := l.Engine.Process(ctx, project, base)
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	route := proc.Release
	if old != nil {
		route = proc.ReleaseAgain
	}
	if proc.ReleaseWhy != "" || len(route.Stages) == 0 {
		return none, fmt.Errorf("%w: the default branch has no route for a release: %s", nodes.ErrRefused, proc.ReleaseWhy)
	}
	if err := route.Startable(); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	chosen, err := l.Engine.PrepareRelease(ctx, project, task, base)
	if err != nil {
		return none, err
	}
	chosen = chosen.Replaces(previous)
	// A release is sent, so what would stop that stops it now.
	if err := team.Permits(p.Reach, "", ""); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	to, _ := reach.Effective(p.Reach, p.Reach)
	if err := l.Outbox.Ready(ctx, p.Path, p.Account, base, to); err != nil {
		return none, fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)
	}
	if err := l.baseAllows(ctx, p, team, p.Reach); err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	contained, programs, err := l.surroundings(ctx, p, base, team)
	if err != nil {
		return none, err
	}
	tree, without, err := l.fixTree(ctx, p, team, base, contained, nil)
	if err != nil {
		return none, err
	}
	run, err := func() (nodes.Run, error) {
		if hold != nil {
			defer hold()()
		}
		// What was begun is finished, also when whoever asked has gone.
		return l.Engine.StartRelease(context.WithoutCancel(ctx), project, task, chosen, tree.Path, nodes.Begun{Level: p.Reach, Programs: programs}, content)
	}()
	if err != nil {
		l.removeTree(ctx, tree)
		return none, err
	}
	if len(without) > 0 {
		if err := l.Engine.LeftOut(context.WithoutCancel(ctx), run.ID, without); err != nil {
			l.log().Error("what a tree was not given is not in the journal", "run", run.ID, "error", err)
		}
	}
	return run, nil
}

// plannedRelease is the task of the release the queue plans, when nothing keeps it from being
// prepared.
func (l *Leader) plannedRelease(ctx context.Context, project string) (string, error) {
	_, _, found, err := l.planned(ctx, project)
	if err != nil {
		return "", err
	}
	if len(found.queued) == 0 {
		return "", fmt.Errorf("%w: no release is planned in the queue: plan it first", nodes.ErrRefused)
	}
	plan := found.queued[0]
	switch {
	case plan.Run != "":
		return "", fmt.Errorf("%w: %s is being prepared already", nodes.ErrRefused, plan.ID)
	case plan.Started:
		return "", fmt.Errorf("%w: %s was started in Jig: finish it there", nodes.ErrRefused, plan.ID)
	}
	for _, w := range plan.Waits {
		if w.State != nodes.DepFinished {
			return "", fmt.Errorf("%w: the release waits for %s, which is not merged: take it out or wait", nodes.ErrRefused, w.On)
		}
	}
	last, err := l.releaseRun(ctx, project, plan.ID)
	if err != nil {
		return "", err
	}
	if last != nil && last.Run.Task == plan.ID && last.Unknown {
		return "", fmt.Errorf("%w: it is not known whether the request of its notes was merged, so nothing is prepared again: %s", nodes.ErrRefused, last.Request)
	}
	if last != nil && last.Run.Task == plan.ID && last.Open {
		return "", fmt.Errorf("%w: the request of its notes is open and waits to be merged: %s", nodes.ErrRefused, last.Request)
	}
	return plan.ID, nil
}

// replaced is the run of a release whose notes are written again, with what it was told and what
// it reported.
type replaced struct {
	run     nodes.Run
	told    artifacts.ReleaseContent
	earlier artifacts.EarlierNotes
}

// ask chooses the tags the replaced run chose.
func (r replaced) ask() ReleaseAsk {
	out := ReleaseAsk{told: &r.told}
	// Rules that name no tag leave the choice made on the page, which the last tag shows.
	if prefix, says := (release.Rules{Tag: r.told.Rules.Tag}).Prefix(); says {
		out.Prefix = &prefix
	} else if last := r.told.Last; last.Tag != "" {
		prefix = strings.TrimSuffix(last.Tag, last.Number)
		out.Prefix = &prefix
	}
	return out
}

func (l *Leader) replacedRelease(ctx context.Context, project, run string) (*replaced, error) {
	out := &replaced{}
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if out.run, err = tx.Run(run); err != nil {
			return err
		}
		if out.run.Project != project {
			return fmt.Errorf("%w: the run is not of this project", nodes.ErrRefused)
		}
		return nodes.NotesReplaceable(tx, out.run)
	}); err != nil {
		return nil, err
	}
	var err error
	out.earlier, out.told, err = l.Engine.EarlierNotes(ctx, run)
	return out, err
}
