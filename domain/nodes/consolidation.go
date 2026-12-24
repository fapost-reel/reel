package nodes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/knowledge"
)

// What a stage that writes knowledge left is judged and finished by the program before it is
// published, as Jig's skill had its agent do with commands.

const (
	knowledgeSettled = "knowledge.settled"
	knowledgeFolder  = ".ai/knowledge/"
	refusedLines     = 20
)

// consolidated is what came of judging the knowledge of an attempt.
type consolidated struct {
	// finished is the artifact with what Reel wrote into it, nil when it wrote nothing.
	finished []byte
	// said is what was marked and replaced, then a line for each thing a person has to decide.
	said []string
	// edited are the documents the stage itself changed, lines what it says of findings.
	edited []string
	lines  artifacts.AuthorLines
}

// judgeKnowledge judges the knowledge of an attempt. writing is the context the result is then
// written in, with the time the call had before the judging; refused is why the attempt fails.
func (e *Engine) judgeKnowledge(ctx context.Context, run Run, project Project, report []byte) (writing context.Context,
	done context.CancelFunc, judged *consolidated, refused *executors.Failure, err error) {
	writing, done = ctx, func() {}
	deadline, bounded := ctx.Deadline()
	left := time.Until(deadline)
	judged, err = e.settleKnowledge(context.WithoutCancel(ctx), run, project, report)
	if bounded {
		writing, done = context.WithTimeout(context.WithoutCancel(ctx), left)
	}
	if err == nil {
		return writing, done, judged, nil, nil
	}
	failure := executors.FailureOf(err)
	if errors.Is(err, knowledge.ErrInvalid) {
		failure = executors.Failure{Kind: executors.Validation, Message: err.Error()}
	}
	// An error that says nothing of the attempt stays one.
	if failure.Kind == executors.Unknown {
		return writing, done, nil, nil, err
	}
	failure.Message = string(artifacts.Redact([]byte(failure.Message)))
	return writing, done, nil, &failure, nil
}

// settleKnowledge judges what a stage wrote on what would be sent: the change with the knowledge of
// the stage. A project without knowledge is left as it is, and nothing comes back.
func (e *Engine) settleKnowledge(ctx context.Context, run Run, project Project, report []byte) (out *consolidated, err error) {
	ctx, done := context.WithTimeout(ctx, readingLimit)
	defer done()
	defer func() {
		// Out of time is no fault of the knowledge, whatever the reading then said.
		if err != nil && ctx.Err() != nil {
			err = fmt.Errorf("judging the knowledge took too long: %v", err)
		}
	}()
	before, err := e.Source.Knowledge(ctx, project.Path, run.BaseCommit)
	if err != nil || len(before.Docs) == 0 {
		return nil, err
	}
	team, err := e.Team(ctx, run.Project, run.BaseCommit)
	if err != nil {
		return nil, err
	}
	written, err := artifacts.ParseChange(report)
	if err != nil {
		return nil, err
	}
	replaced, err := artifacts.ParseReplaced(written.Summary)
	if err != nil {
		return nil, knowledge.Refusal(err.Error())
	}
	var named []knowledge.Replacement
	for _, pair := range replaced {
		named = append(named, knowledge.Replacement{Old: pair[0], New: pair[1]})
	}
	change, found, err := e.changeWritten(ctx, run)
	if err != nil {
		return nil, err
	}
	edited := artifacts.ChangedBetween(change.Patch, written.Patch)
	if !found {
		change, edited = written, artifacts.ChangedPaths(written.Patch)
	}
	day := e.Now().Local().Format(time.DateOnly)
	var judged knowledge.Settled
	finished, inTree, err := e.Keeper.Settle(ctx, project.Path, run.Tree, change, written, func(after knowledge.Base, outside []string) (knowledge.Edits, error) {
		judged = knowledge.Settle(before, after, named, day, !team.FrontmatterOptional)
		if refused := append(touchedOutside(run.Mode, before, after, outside), judged.Refused...); len(refused) > 0 {
			if more := len(refused) - refusedLines; more > 0 {
				refused = append(refused[:refusedLines], fmt.Sprintf("and %d more", more))
			}
			return nil, knowledge.Refusal(strings.Join(refused, "\n"))
		}
		return judged.Edits, nil
	})
	if err != nil {
		return nil, err
	}
	out = &consolidated{said: said(judged, day), lines: artifacts.ParseAuthor(written.Summary),
		edited: slices.DeleteFunc(edited, func(p string) bool { return !strings.HasPrefix(p, knowledgeFolder) })}
	if !inTree {
		out.said[0] += "; the files in the tree stay as the agent wrote them"
	}
	if finished != written {
		out.finished, err = artifacts.EncodeChange(finished)
	}
	return out, err
}

// changeWritten is the last change the chain of runs wrote, whatever the route feeds the stage.
func (e *Engine) changeWritten(ctx context.Context, run Run) (out artifacts.ChangeContent, found bool, err error) {
	err = e.Store.Read(ctx, func(tx Tx) error {
		c := &change{Tx: tx, ctx: ctx, content: e.Content}
		steps, err := c.history(&run)
		if err != nil {
			return err
		}
		for _, s := range slices.Backward(steps) {
			if s.made.Kind == artifacts.Change {
				found = true
				out, err = c.changeOf(s.made)
				return err
			}
		}
		return nil
	})
	return out, found, err
}

// touchedOutside refuses what the stage did beside the knowledge. In a tree of Reel's own only the
// agent wrote; in a checkout a person may have, and ship says of that what it always did. A linked
// source is a person's to change in either.
func touchedOutside(mode Mode, before, after knowledge.Base, outside []string) (refused []string) {
	linked := append(before.Linked(), after.Linked()...)
	for _, p := range outside {
		switch {
		case slices.Contains(linked, p) && !mode.Autopilot():
			// A person may have edited it in the checkout, and nobody can tell.
			refused = append(refused, p+": a document links it as its source, and only a person changes it here: put back only what this stage changed in it itself; else leave the file as it is and say so in the report")
		case slices.Contains(linked, p):
			refused = append(refused, p+": a document links it as its source, and only a person changes it here: put it back, and name the section and the new text in the report")
		case mode.Autopilot():
			refused = append(refused, p+": changed after the verification, and this stage changes only the knowledge: put it back")
		}
	}
	return refused
}

func said(judged knowledge.Settled, day string) []string {
	var done []string
	if len(judged.Reviewed) > 0 {
		done = append(done, "marked as reviewed on "+day+": "+strings.Join(judged.Reviewed, ", "))
	}
	for _, r := range judged.Superseded {
		done = append(done, r.Old+" superseded by "+r.New)
	}
	if len(done) == 0 {
		done = []string{"nothing to mark"}
	}
	out := append([]string{strings.Join(done, "; ")}, judged.Sources...)
	for _, r := range judged.Proposed {
		out = append(out, fmt.Sprintf("%s is proposed and would replace %s: accept it and retire the old one, or reject it.", r.New, r.Old))
	}
	return out
}

// settleFindings closes each minor finding that a document the stage wrote settles. A P0 or a P1 is
// closed by a reader of its repair alone, and a word without a document is no record.
func (c *change) settleFindings(r *Run, n *Node, done *consolidated) error {
	list, err := ledger(c, *r, nil)
	if err != nil {
		return err
	}
	scope := nodeScope(r, n)
	ignored := done.lines.Ignored
	for _, s := range done.lines.Settled {
		i := slices.IndexFunc(list, func(f Finding) bool { return f.ID == s.ID })
		written := slices.ContainsFunc(done.edited, func(p string) bool { return strings.Contains(s.Reason, p) })
		if i < 0 || s.Dismissed || !written || !list[i].Minor() || list[i].Status != FindingOpen && list[i].Status != FindingDeferred {
			word := "fixed"
			if s.Dismissed {
				word = "dismissed"
			}
			ignored = append(ignored, "- "+s.ID+" | "+word+" | "+s.Reason)
			continue
		}
		f := list[i]
		f.Status, f.Reason = FindingClosed, "evidence: "+s.Reason
		if _, err := c.keep(scope, journal.Reel, f); err != nil {
			return err
		}
	}
	for _, line := range ignored {
		if err := c.event(scope, "finding.line_ignored", cutTo(line, ignoredLimit)); err != nil {
			return err
		}
	}
	return nil
}

// Sections of a stage's request beside the knowledge itself.
const (
	coverageSection = "\n## What the documents' paths describe\n\n%s\n\n`uncovered` is a folder with changed files that no document's `paths` match. `unmatched` is a glob of a document that matches nothing in the project as the change left it.\n"
	refusedSection  = "\n## Refused before\n\nThe last attempt of this stage was refused. Its files still hold what was written; mend what is named here.\n\n%s\n"
)

// settlingText is what a stage whose knowledge is judged is told besides: how the paths of the
// documents describe the change, and why its last attempt was refused.
func (e *Engine) settlingText(ctx context.Context, run Run, project Project, stage string) ([]byte, error) {
	var out []byte
	change, found, err := e.changeWritten(ctx, run)
	if err != nil {
		return nil, err
	}
	if found {
		// Only a help, so the stage goes on without it and is told so.
		lines := []string{"It could not be worked out for this attempt."}
		if left, err := e.Keeper.Left(ctx, project.Path, change); err == nil {
			lines = knowledge.Coverage(left, artifacts.ChangedPaths(change.Patch))
		}
		if len(lines) > 0 {
			out = fmt.Appendf(out, coverageSection, strings.Join(lines, "\n"))
		}
	}
	var last Attempt
	err = e.Store.Read(ctx, func(tx Tx) error {
		list, err := tx.Nodes(run.ID)
		if err != nil {
			return err
		}
		for _, n := range list {
			if n.Stage != stage {
				continue
			}
			attempts, err := tx.Attempts(n.ID)
			if err != nil {
				return err
			}
			for _, a := range attempts {
				if a.Status.Finished() {
					last = a
				}
			}
		}
		return nil
	})
	if last.Status == AttemptFailed && last.Failure.Kind == executors.Validation {
		out = fmt.Appendf(out, refusedSection, last.Failure.Message)
	}
	return out, err
}
