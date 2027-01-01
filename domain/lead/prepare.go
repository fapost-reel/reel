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
	// Answers are the person's, by the id of the choice, to what the files leave open of how the
	// project releases.
	Answers map[string]string
	// told is what the run whose notes are written again was told.
	told *artifacts.ReleaseContent
	// looking takes the recommended answer to what is open, for a look that starts nothing.
	looking bool
}

// ErrReleaseRules says that how the project releases is not known: a choice is open, or its document
// cannot be followed.
var ErrReleaseRules = errors.New("the rules of a release are not known")

// liftable is a refusal that the project's settings lift.
type liftable struct{ error }

func (l liftable) Unwrap() error { return l.error }

// ReleaseStart is what a press that prepares a release would meet now.
type ReleaseStart struct {
	// Why says why it would be refused, "" where it would not; Settings that the project's settings
	// lift that.
	Why      string
	Settings bool
	// Found says that the project has no document of its rules and that they were read from its files.
	Found bool
	// Choices are what a person chooses before the press.
	Choices []ReleaseChoice
}

// ReleaseStart asks what PrepareRelease would refuse with this prefix and this first commit, and starts
// and writes nothing. With no plan it asks all but what is of the plan's task. A press asks anew.
func (l *Leader) ReleaseStart(ctx context.Context, project string, prefix *string, from string) (ReleaseStart, error) {
	var out ReleaseStart
	if _, err := l.project(ctx, project); err != nil {
		return out, err
	}
	ready, err := func() (releaseReady, error) {
		p, err := l.releaseOpen(ctx, project)
		if err != nil {
			return releaseReady{}, err
		}
		_, _, found, err := l.planned(ctx, project)
		if err != nil {
			return releaseReady{}, err
		}
		var task string
		if len(found.queued) > 0 {
			if task, err = l.plannedRelease(ctx, project); err != nil {
				return releaseReady{}, err
			}
		}
		return l.releaseCheck(ctx, p, task, ReleaseAsk{Prefix: prefix, From: from, looking: true}, nil)
	}()
	out.Found = ready.at.document != ""
	out.Choices = slices.DeleteFunc(slices.Clone(ready.at.choices), func(c ReleaseChoice) bool { return c.Settled })
	if err != nil {
		var lifted liftable
		out.Why, out.Settings = err.Error(), errors.As(err, &lifted)
	}
	return out, nil
}

// releaseRules are the rules as a commit has them, checked against its files; found false says that
// the commit has no document of them at all.
func (l *Leader) releaseRules(ctx context.Context, root, commit string) (rules release.Rules, found bool, err error) {
	if l.Engine.Files == nil {
		return rules, true, errors.New("this Reel reads no files of a release")
	}
	text, found, err := l.Engine.Files.AtCommit(ctx, root, commit, artifacts.ReleaseRulesFile)
	if err != nil {
		return rules, true, fmt.Errorf("it cannot be read: %w", err)
	}
	if !found {
		return rules, false, nil
	}
	if rules, err = release.ReadRules(text); err != nil {
		return rules, true, err
	}
	return rules, true, l.releaseFiles(ctx, root, commit, rules)
}

// answeredRules are the rules the newest earlier run of the task was told to add, with their text; ""
// where none was.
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
	// document is the text of rules the branch does not have yet, choices what is chosen of them.
	document string
	choices  []ReleaseChoice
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
	// What an earlier run of the release was told stands while the branch has no document, unless its
	// files are gone.
	var before *release.Rules
	var told string
	if !found {
		if task != "" {
			old, text, err := l.answeredRules(ctx, p.ID, task)
			if err != nil {
				return out, err
			}
			if text != "" && l.releaseFiles(ctx, p.Path, tip, old) == nil {
				rules, before, told = old, &old, text
			}
		}
	}
	// What the run being replaced was told stands over a document that cannot be followed.
	if ask.told != nil && (broken != nil || !found && before == nil) {
		old := release.Rules{Number: ask.told.Rules.Number, Notes: ask.told.Rules.Notes, Tag: ask.told.Rules.Tag}
		switch err := l.releaseFiles(ctx, p.Path, tip, old); {
		case !found && err == nil:
			rules, before = old, &old
		case found:
			rules, out.document, broken = old, ask.told.Document, err
		}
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
		return out, fmt.Errorf("%w: %w: %s on the default branch cannot be followed: %w: fix it on the default branch", nodes.ErrRefused, ErrReleaseRules, artifacts.ReleaseRulesFile, broken)
	}
	if !found {
		number := since.Tag.Number
		// A tag of an earlier release says nothing of the number of this one: Reel's record does.
		if since.Recorded && known.Number != "" && (since.Untagged || since.Tag.Name == "") {
			number = known.Number
		}
		drafted, choices, err := l.findRules(ctx, p.Path, since, number)
		if err != nil {
			return out, err
		}
		drafted, open, err := chooseRules(drafted, choices, before, ask.Answers)
		if err != nil {
			return out, err
		}
		out.choices = choices
		if open != nil && !ask.looking {
			return out, fmt.Errorf("%w: %w: %s Choose it on the page Release.", nodes.ErrRefused, ErrReleaseRules, open.Text)
		}
		out.document = told
		if told == "" || drafted != *before {
			raises := raisedAsUsual
			if since.Release != "" || since.Recorded || since.Tag.Name != "" {
				raises = raisedAsBefore
			}
			text, err := release.WriteRules(drafted, raises, l.Engine.Now().Format(time.DateOnly))
			if err == nil {
				err = l.releaseFiles(ctx, p.Path, tip, drafted)
			}
			if err != nil {
				return out, fmt.Errorf("%w: %w: %w", nodes.ErrRefused, ErrReleaseRules, err)
			}
			out.document = string(text)
		}
		rules = drafted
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
	if old != nil && old.asked == "" {
		if content.Last != old.told.Last {
			return refuse("the last release is no longer the one these notes were written after: " + again)
		}
		content.Earlier = &old.earlier
	}
	return artifacts.EncodeRelease(content)
}

// AddToNotes writes the notes of the release of run again, from the branch as it is now.
func (l *Leader) AddToNotes(ctx context.Context, project, run string, hold func() (release func())) (nodes.Run, error) {
	return l.prepareRelease(ctx, project, ReleaseAsk{}, run, l.replacedRelease, hold)
}

// RulesToCorrect are the ready answers to each line of the rules Reel found for the release of run,
// which waits for its number; what it was told stands as the recommended one.
func (l *Leader) RulesToCorrect(ctx context.Context, project, run string) ([]ReleaseChoice, error) {
	old, err := l.correctedRelease(ctx, project, run)
	if err != nil {
		return nil, err
	}
	p, err := l.releaseOpen(ctx, project)
	if err != nil {
		return nil, err
	}
	ask := old.ask(nil)
	ask.looking = true
	at, err := l.releaseAt(ctx, p, old.run.Task, ask)
	if err != nil {
		return nil, err
	}
	if err := old.refuses(at); err != nil {
		return nil, err
	}
	content, err := l.releaseContent(ctx, p, at, ask.From, old)
	if err != nil {
		return nil, err
	}
	return at.choices, nodes.ReleaseTellable(content)
}

// CorrectRules puts another run in the place of run, which waits for its number, told the rules
// Reel found as the person corrected them: answers are by the id of the line.
func (l *Leader) CorrectRules(ctx context.Context, project, run string, answers map[string]string, hold func() (release func())) (nodes.Run, error) {
	return l.prepareRelease(ctx, project, ReleaseAsk{Answers: answers}, run, l.correctedRelease, hold)
}

// PrepareRelease starts the run that prepares the planned release: a manual run in a tree of Reel's
// own, made as a fix's is, from the default branch as it is at this press. Everything is asked anew:
// what the page showed may be old. hold, which may be nil, is taken around making the run.
func (l *Leader) PrepareRelease(ctx context.Context, project string, ask ReleaseAsk, hold func() (release func())) (nodes.Run, error) {
	return l.prepareRelease(ctx, project, ask, "", nil, hold)
}

// prepareRelease starts the run of the planned release, or with previous the one that takes the place of
// that run, which find reads and may refuse.
func (l *Leader) prepareRelease(ctx context.Context, project string, ask ReleaseAsk, previous string, find func(ctx context.Context, project, run string) (*replaced, error), hold func() (release func())) (nodes.Run, error) {
	var none nodes.Run
	// Before anything is asked or made.
	if nodes.ByAgent(ctx) {
		return none, fmt.Errorf("%w: a release is prepared by a person, on its page", nodes.ErrRefused)
	}
	p, err := l.releaseOpen(ctx, project)
	if err != nil {
		return none, err
	}
	// Held to the end: the plan is not changed under the run that is being made of it.
	l.planning.Lock()
	defer l.planning.Unlock()
	var task string
	var old *replaced
	if previous == "" {
		task, err = l.plannedRelease(ctx, project)
	} else {
		old, err = find(ctx, project, previous)
		if err == nil {
			task, ask = old.run.Task, old.ask(ask.Answers)
		}
	}
	if err != nil {
		return none, err
	}
	ready, err := l.releaseCheck(ctx, p, task, ask, old)
	if err != nil {
		return none, err
	}
	base, team, contained, programs, content := ready.at.since.Tip, ready.team, ready.contained, ready.programs, ready.content
	chosen := ready.chosen
	if old != nil {
		chosen = chosen.Replaces(previous, old.asked)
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

// releaseOpen is the project, where nothing refuses every release of it now.
func (l *Leader) releaseOpen(ctx context.Context, project string) (nodes.Project, error) {
	var none nodes.Project
	if err := l.Engine.MayBegin(ctx, nodes.WorkRun, project); err != nil {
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
	if level, _ := reach.Effective(p.Reach, p.Reach); level == reach.Commit {
		return none, liftable{fmt.Errorf("%w: at the level Commit Reel asks the forge nothing: choose the level Branch or a higher one", nodes.ErrRefused)}
	}
	return p, nil
}

// releaseReady is what a release that nothing refuses is begun with.
type releaseReady struct {
	at        releasePoint
	content   []byte
	team      settings.Team
	chosen    nodes.Prepared
	contained bool
	programs  string
}

// releaseCheck asks all that a release has to pass before anything is made for it, and writes
// nothing. The page and the press share it, so that the page says what the press would refuse. task
// is "" where no release is planned yet.
func (l *Leader) releaseCheck(ctx context.Context, p nodes.Project, task string, ask ReleaseAsk, old *replaced) (out releaseReady, err error) {
	if task != "" {
		if err := l.Engine.Tasks.Unstarted(p.Path, task); err != nil {
			return out, err
		}
	}
	if out.at, err = l.releaseAt(ctx, p, task, ask); err != nil {
		return out, err
	}
	if old != nil {
		if err := old.refuses(out.at); err != nil {
			return out, err
		}
	}
	if out.content, err = l.releaseContent(ctx, p, out.at, ask.From, old); err != nil {
		return out, err
	}
	if err := nodes.ReleaseTellable(out.content); err != nil {
		return out, err
	}
	base := out.at.since.Tip
	out.team, err = l.Engine.Team(ctx, p.ID, base)
	if errors.Is(err, settings.ErrInvalid) {
		return out, liftable{fmt.Errorf("%w: %w", nodes.ErrRefused, err)}
	} else if err != nil {
		return out, err
	}
	proc, err := l.Engine.Process(ctx, p.ID, base)
	if err != nil {
		return out, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	route := proc.Release
	if old != nil && old.asked == "" {
		route = proc.ReleaseAgain
	}
	if proc.ReleaseWhy != "" || len(route.Stages) == 0 {
		return out, fmt.Errorf("%w: the default branch has no route for a release: %s", nodes.ErrRefused, proc.ReleaseWhy)
	}
	if err := route.Startable(); err != nil {
		return out, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if task != "" {
		if out.chosen, err = l.Engine.PrepareRelease(ctx, p.ID, task, base); err != nil {
			return out, err
		}
	}
	// A release is sent, so what would stop that stops it now.
	if err := out.team.Permits(p.Reach, "", ""); err != nil {
		return out, liftable{fmt.Errorf("%w: %w", nodes.ErrRefused, err)}
	}
	to, _ := reach.Effective(p.Reach, p.Reach)
	if err := l.Outbox.Ready(ctx, p.Path, p.Account, base, to); err != nil {
		return out, liftable{fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, err)}
	}
	if err := l.baseAllows(ctx, p, out.team, p.Reach); err != nil {
		return out, liftable{fmt.Errorf("%w: %w", nodes.ErrRefused, err)}
	}
	if out.contained, out.programs, err = l.surroundings(ctx, p, base, out.team); errors.Is(err, nodes.ErrRefused) {
		return out, liftable{err}
	}
	return out, err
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
	last, _, err := l.releaseRun(ctx, project, plan.ID)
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

// replaced is the run of a release another one takes the place of, with what it was told and what it
// reported.
type replaced struct {
	run     nodes.Run
	told    artifacts.ReleaseContent
	earlier artifacts.EarlierNotes
	// asked are the questions it waits with, where its rules are corrected and it has no notes yet.
	asked string
}

// refuses says why the run is not replaced from this point of the branch.
func (r replaced) refuses(at releasePoint) error {
	switch {
	case r.asked == "" && at.since.Tip == r.run.BaseCommit:
		return fmt.Errorf("%w: nothing more was merged since the notes were written", nodes.ErrRefused)
	case r.asked != "" && at.document == "":
		return fmt.Errorf("%w: the default branch has rules of its own by now, in %s: cancel the run and prepare anew", nodes.ErrRefused, artifacts.ReleaseRulesFile)
	}
	return nil
}

// ask chooses the tags the replaced run chose. What it was told goes along only with its notes: corrected
// rules are never put over a document of the project.
func (r replaced) ask(answers map[string]string) ReleaseAsk {
	out := ReleaseAsk{Answers: answers}
	if r.asked == "" {
		out.told = &r.told
	}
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

// correctedRelease is the run whose rules a person corrects. Once a number was given in it, or in one
// whose notes it writes again, they stand: the number would go on into the new run unasked.
func (l *Leader) correctedRelease(ctx context.Context, project, run string) (*replaced, error) {
	out := &replaced{}
	refuse := func(why string) error { return fmt.Errorf("%w: %s", nodes.ErrRefused, why) }
	return out, l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if out.run, err = tx.Run(run); err != nil {
			return err
		}
		if out.run.Project != project {
			return refuse("the run is not of this project")
		}
		if out.asked, err = nodes.RulesCorrectable(tx, out.run); err != nil {
			return err
		}
		number, err := nodes.NumberAnswered(ctx, tx, l.Engine.Content, out.run)
		if err != nil {
			return err
		}
		if number != "" {
			return refuse("the number of this release was chosen already, and the rules stand with it: cancel the run and prepare anew")
		}
		if out.told, err = nodes.ToldRelease(ctx, tx, l.Engine.Content, out.run); err != nil {
			return err
		}
		if out.told.Document == "" {
			return refuse("the rules are the project's own: change them in " + artifacts.ReleaseRulesFile + " on the default branch")
		}
		return nil
	})
}
