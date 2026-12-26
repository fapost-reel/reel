package lead

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// ReleaseRun is the run that prepares a release, or has sent one, as the release's page shows it.
type ReleaseRun struct {
	Run nodes.Run
	// Stage is the one the run is at.
	Stage string
	Told  artifacts.ReleaseContent
	// Number is what a person chose, "" before; Questions are those the run waits with.
	Number    string
	Questions []artifacts.Question
	// Report is what the notes say, nil while none are written; Changed the commits whose line reads
	// otherwise than in the notes these were written again from.
	Report  *artifacts.ReleaseReport
	Changed []string
	// Request is the address of the pull request the run opened, Left why it was left open.
	Request, Left string
	Merged        bool
	// Again says that the notes may be written again.
	Again bool
	// Open says that the request waits for Reel to merge it. Close is the request of an earlier run of
	// this release that was not merged, for the person to close.
	Open  bool
	Close string
	// Unknown says that it is not known whether the request was merged.
	Unknown bool
}

// releaseRun is the newest run of a release of the project that still says something: nil where the
// last one was cancelled, or there was none.
func (l *Leader) releaseRun(ctx context.Context, project, planned string) (*ReleaseRun, error) {
	var out *ReleaseRun
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		runs, err := tx.Runs(nodes.RunFilter{Project: project})
		if err != nil {
			return err
		}
		var last nodes.Run
		for _, r := range runs {
			if r.Release && r.Status != nodes.RunSuperseded && (last.ID == "" || !r.CreatedAt.Before(last.CreatedAt)) {
				last = r
			}
		}
		if last.ID == "" || last.Status == nodes.RunCancelled || last.Status == nodes.RunFailed {
			return nil
		}
		view := &ReleaseRun{Run: last}
		list, err := tx.Nodes(last.ID)
		if err != nil || len(list) == 0 {
			return err
		}
		node := list[len(list)-1]
		view.Stage = node.Stage
		content := l.Engine.Content
		if view.Told, err = nodes.ToldRelease(ctx, tx, content, last); err != nil {
			return err
		}
		if view.Number, err = nodes.NumberAnswered(ctx, tx, content, last); err != nil {
			return err
		}
		if last.Status == nodes.RunWaiting && last.Need == nodes.NeedAnswer && node.Output != "" {
			a, err := tx.Artifact(node.Output)
			if err != nil {
				return err
			}
			if a.Kind == artifacts.Questions {
				b, err := content.Get(ctx, a.Digest)
				if err != nil {
					return err
				}
				if view.Questions, err = artifacts.ParseQuestions(b); err != nil {
					return err
				}
			}
		}
		// A report that cannot be read is shown as none: the run's own page says why it was refused.
		if report, err := nodes.ReleaseReportOf(ctx, tx, content, last); err == nil {
			view.Report = &report
			if view.Told.Earlier != nil {
				view.Changed = artifacts.ChangedLines(view.Told.Earlier.Report, report)
			}
		}
		events, err := tx.RunEvents(nodes.EventFilter{Run: last.ID, Types: []string{nodes.PullOpened, nodes.PullLeft, nodes.PullUnwatched, nodes.PullMerged}})
		if err != nil {
			return err
		}
		for _, e := range events {
			switch e.Type {
			case nodes.PullOpened:
				view.Request = e.Reason
			case nodes.PullLeft, nodes.PullUnwatched:
				view.Left = e.Reason
			case nodes.PullMerged:
				view.Merged, view.Left = true, ""
			}
		}
		standing, err := nodes.PullOf(tx, last.ID)
		if err != nil {
			return err
		}
		// One that is looked at again is no longer left.
		if !standing.Ended && !standing.Unwatched {
			view.Left = ""
		}
		p, err := tx.Project(project)
		if err != nil {
			return err
		}
		level, _ := reach.Effective(last.Reach, p.Reach)
		view.Open = last.Status == nodes.RunCompleted && view.Request != "" && !standing.Ended && !standing.Unwatched && level == reach.Merge
		if view.Told.Earlier == nil {
			if view.Close, err = unmergedRequest(tx, runs, last); err != nil {
				return err
			}
		}
		if last.Status == nodes.RunCompleted {
			if view.Unknown, err = nodes.MergeUnknown(tx, last.ID); err != nil {
				return err
			}
		}
		switch err := nodes.NotesReplaceable(tx, last); {
		case err == nil:
			view.Again = true
		case !errors.Is(err, nodes.ErrRefused):
			return err
		}
		// A new plan has begun after the release of this run went out.
		if planned != "" && planned != last.Task && view.Merged {
			return nil
		}
		// One that ended unmerged says something only while its task is still the plan.
		if planned != last.Task && !view.Merged && !view.Open && last.Status == nodes.RunCompleted {
			return nil
		}
		out = view
		return nil
	})
	return out, err
}

// Found is what a project without rules of a release shows of how it releases, to fill the form
// with. What is not found is left empty, never guessed.
type Found struct {
	// Number are the files at the top that hold the last release's number, Notes those named like a
	// changelog, Prefix that of the last tag, with Tagged saying that there is one.
	Number, Notes []string
	Prefix        string
	Tagged        bool
	// Hints are the lines of CONTRIBUTING.md that speak of a release, Looked the files looked at.
	Hints, Looked []string
}

// lookedAt is how many files at the top are read for the number, and hinted how many lines are shown.
const (
	lookedAt = 80
	hinted   = 12
)

var (
	changelogName = regexp.MustCompile(`(?i)^(change[-_ ]?log|changes|history|news|releases?|release[-_ ]?notes)(\.[a-z]+)?$`)
	releaseWord   = regexp.MustCompile(`(?i)\breleas`)
)

// ReleaseFound looks at the default branch for what the rules of a release would name.
func (l *Leader) ReleaseFound(ctx context.Context, project string, prefix *string) (Found, error) {
	var out Found
	p, err := l.project(ctx, project)
	if err != nil {
		return out, err
	}
	if level, _ := reach.Effective(p.Reach, p.Reach); level == reach.Commit {
		return out, fmt.Errorf("%w: at the level Commit Reel asks the forge nothing: choose the level Branch or a higher one", nodes.ErrRefused)
	}
	known, err := l.described(ctx, project)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	since, err := l.Releases.SinceRelease(ctx, p.Path, p.Account, prefix, known)
	if err != nil {
		return out, err
	}
	if since.Tag.Name != "" {
		out.Prefix, out.Tagged = since.Tag.Prefix, true
	}
	names, err := l.Engine.Files.TopFiles(ctx, p.Path, since.Tip)
	if err != nil {
		return out, err
	}
	slices.Sort(names)
	read := func(name string) (string, bool) {
		// One that cannot be read, a large one among them, offers nothing.
		b, found, err := l.Engine.Files.AtCommit(ctx, p.Path, since.Tip, name)
		return string(b), found && err == nil
	}
	for _, name := range names {
		switch {
		case changelogName.MatchString(name):
			out.Notes = append(out.Notes, name)
		case since.Tag.Number != "" && len(out.Looked) < lookedAt && !strings.EqualFold(path.Ext(name), ".lock"):
			out.Looked = append(out.Looked, name)
			if text, ok := read(name); ok && artifacts.StandsIn(text, since.Tag.Number) {
				out.Number = append(out.Number, name)
			}
		}
	}
	if text, ok := read("CONTRIBUTING.md"); ok {
		for _, line := range strings.Split(text, "\n") {
			if line = strings.TrimSpace(line); releaseWord.MatchString(line) && len(out.Hints) < hinted {
				out.Hints = append(out.Hints, line)
			}
		}
	}
	return out, nil
}

// ReleaseHeld says until when Reel holds back its own merges for the release of the project.
type ReleaseHeld struct {
	// Until is zero while the release is being prepared.
	Until time.Time
}

// unmergedRequest is the address of the request that an earlier run of the release of last opened
// and that was not merged, "" where there is none.
func unmergedRequest(tx nodes.Tx, runs []nodes.Run, last nodes.Run) (at string, err error) {
	for _, r := range runs {
		if !r.Release || r.Task != last.Task || r.ID == last.ID || r.Status != nodes.RunCompleted {
			continue
		}
		events, err := tx.RunEvents(nodes.EventFilter{Run: r.ID, Types: []string{nodes.PullOpened, nodes.PullMerged}})
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(events, func(e journal.Event) bool { return e.Type == nodes.PullMerged }) {
			continue
		}
		for _, e := range events {
			at = e.Reason
		}
	}
	return at, nil
}
