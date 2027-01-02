package lead

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// A person's decisions on knowledge go the way their change of the team's file does: one commit, one
// branch and one pull request, as far as the project's level.

// Knowledge is what a person decides about, all at once.
type Knowledge struct {
	// Base is the knowledge at Commit, the default branch.
	Base   knowledge.Base
	Commit string
	Level  reach.Level
	// Stale says that the forge did not answer and Commit is the default branch as it was last seen.
	Stale bool
	// Why says why no set can be sent now, "" when one can.
	Why string
	// NoForge says of a stale branch that origin is of no forge Reel knows.
	NoForge bool
	// Waiting are the earlier sets that are under way or still hold a document of this commit.
	Waiting []nodes.FileChange
}

// MovedError names the documents that are no longer what the person was shown.
type MovedError struct{ IDs []string }

func (e *MovedError) Error() string {
	return nodes.ErrFileChanged.Error() + ": " + strings.Join(e.IDs, ", ")
}

func (e *MovedError) Is(target error) bool { return target == nodes.ErrFileChanged }

var errNoDecisions = fmt.Errorf("%w: this Reel sends no decisions on knowledge", nodes.ErrRefused)

// forgeWithin bounds what a reading asks of the forge: a fetch may take minutes, and a person waits
// for the page. A first copy of a large repository takes over half a minute, so not less.
const forgeWithin = time.Minute

// ReadKnowledge reads the knowledge of a project's default branch for a person to decide about.
func (l *Leader) ReadKnowledge(ctx context.Context, project string) (Knowledge, error) {
	var out Knowledge
	if l.Publisher == nil {
		return out, errNoDecisions
	}
	forge, cancel := context.WithTimeout(ctx, forgeWithin)
	defer cancel()
	c, stale, why, err := l.lastMain(ctx, forge, project)
	if err != nil {
		return out, err
	}
	out.Stale, out.Why, out.NoForge = stale, why, c.noForge
	root := c.project.Path
	out.Commit, out.Level = c.base, c.to
	if out.Base, err = l.Engine.Source.Knowledge(ctx, root, c.base); err != nil {
		return out, err
	}
	if !out.Stale {
		if _, err := l.ruledSet(forge, c); err != nil {
			out.Why = err.Error()
		}
	}
	sets, err := l.sets(ctx, project)
	if err != nil {
		return out, err
	}
	var ended []nodes.FileChange
	for _, s := range sets {
		switch {
		case s.State.UnderWay():
			out.Waiting = append(out.Waiting, s)
			if out.Why == "" {
				what := "set of decisions"
				if _, edit := knowledge.EditOf(s.Decisions); edit {
					what = "edit of a document"
				}
				out.Why = "the last " + what + " is still under way"
			}
		// One whose documents are all another text by now holds none of them.
		case slices.ContainsFunc(s.Decisions, func(d knowledge.Decision) bool {
			d.Shown = knowledge.Shown(out.Base, d.Path)
			return s.Holds(d)
		}):
			ended = append(ended, s)
		}
	}
	released := l.released(forge, c.project, ended)
	for _, s := range ended {
		if !slices.Contains(released, s.ID) {
			out.Waiting = append(out.Waiting, s)
		}
	}
	return out, nil
}

// ruledSet asks the team's rules of a set that goes as far as c.to, at the base of c.
func (l *Leader) ruledSet(ctx context.Context, c changing) (changing, error) {
	content, _, err := l.Publisher.TeamFile(ctx, c.project.Path, c.base)
	if err != nil {
		return c, err
	}
	// Unlike a change of the file itself, a set does not go out past rules that cannot be read.
	if c.team, err = settings.ParseTeam(content); err != nil {
		return c, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if err := permits(c.team, c.to, "", ""); err != nil {
		return c, err
	}
	return l.into(ctx, c)
}

func (l *Leader) sets(ctx context.Context, project string) (out []nodes.FileChange, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.FileChanges(project, nodes.KnowledgeDecisions)
		return err
	})
	return out, err
}

// released are the sets that hold nothing any more: their pull request was closed, or their branch is
// gone. What cannot be asked leaves a set holding.
func (l *Leader) released(ctx context.Context, p nodes.Project, sets []nodes.FileChange) (out []string) {
	for _, s := range sets {
		var there bool
		var err error
		if s.Level == reach.Commit {
			there, err = l.Engine.Source.BranchTaken(ctx, p.Path, s.Branch)
		} else {
			var merged, found bool
			_, merged, found, err = l.Publisher.Ended(ctx, p.Path, p.Account, s.Branch, s.Commit)
			switch {
			case err != nil:
			case found:
				there = merged
			case l.Engine.Forge == nil:
				there = true
			default:
				there, err = l.Engine.Forge.BranchOnForge(ctx, p.Path, p.Account, s.Branch)
			}
		}
		if err != nil {
			l.log().Warn("whether an earlier set is done with cannot be asked", "change", s.ID, "error", err)
			continue
		}
		if !there {
			out = append(out, s.ID)
		}
	}
	return out
}

// SendDecisions sends a person's decisions on the documents as they were shown to them. The default
// branch is asked for anew: a MovedError names the documents that are another text by now. The set is
// recorded and then carried out by the leader.
func (l *Leader) SendDecisions(ctx context.Context, project string, decisions []knowledge.Decision) (nodes.FileChange, error) {
	var none nodes.FileChange
	if l.Publisher == nil {
		return none, errNoDecisions
	}
	_, edit := knowledge.EditOf(decisions)
	if edit && len(decisions) > 1 {
		return none, knowledge.Refusal("an edit of a document is sent alone")
	}
	// Before the default branch is read: a set merged from here on is not in what is read.
	since := l.Engine.Now()
	c, err := l.teamBase(ctx, project)
	if err != nil {
		return none, err
	}
	root := c.project.Path
	if c, err = l.ruledSet(ctx, c); err != nil {
		return none, err
	}
	base, err := l.Engine.Source.Knowledge(ctx, root, c.base)
	if err != nil {
		return none, err
	}
	var moved []string
	for _, d := range decisions {
		if now := knowledge.Shown(base, d.Path); now == "" || now != d.Shown {
			moved = append(moved, d.Name())
		}
	}
	if len(moved) > 0 {
		return none, &MovedError{IDs: moved}
	}
	edits, err := knowledge.Decide(base, since.Local().Format(time.DateOnly), decisions...)
	if err != nil {
		return none, err
	}
	if broken := knowledge.Broken(base, base.With(edits), !c.team.FrontmatterOptional); len(broken) > 0 {
		return none, knowledge.Refusal(whatBreaks(decisions) + " would break the knowledge: " + strings.Join(broken, "; "))
	}
	if edit {
		// What it adds alone: a document may tell of a key already.
		for path, after := range edits {
			if found := artifacts.AddedSecrets(base.Docs[path], after); len(found) > 0 {
				return none, knowledge.Refusal("the edit adds what looks like a secret: " + strings.Join(found, ", ") + "; take it out")
			}
		}
	}
	sets, err := l.sets(ctx, project)
	if err != nil {
		return none, err
	}
	var holding []nodes.FileChange
	for i, s := range sets {
		if !s.State.UnderWay() && slices.ContainsFunc(decisions, func(d knowledge.Decision) bool { return nodes.HoldsStill(sets[i:], d) }) {
			holding = append(holding, s)
		}
	}
	released := l.released(ctx, c.project, holding)

	id := uuid.NewV7().String()
	branch, err := c.team.Branch("knowledge-" + id[len(id)-8:])
	if err != nil {
		return none, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	out := nodes.FileChange{ID: id, Project: project, Kind: nodes.KnowledgeDecisions, Branch: branch, Base: c.base,
		BaseBranch: c.baseBranch, Level: c.to, At: since.UTC().Truncate(time.Second), State: nodes.ChangeSending}
	// The text of an edit is in its file already.
	out.Decisions = slices.Clone(decisions)
	for i := range out.Decisions {
		out.Decisions[i].Text = ""
	}
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		out.Files = append(out.Files, nodes.WrittenFile{Path: path, Before: base.Docs[path], After: edits[path]})
	}
	if out.Commit, err = l.Publisher.Build(ctx, root, decisionsCommit(out)); err != nil {
		return none, err
	}
	if err := l.Engine.RecordFileChange(ctx, out, nodes.Anew{Since: since, Released: released}); err != nil {
		return none, err
	}
	return out, nil
}

// unseenSet is unseen for a set of decisions: every document and the file it links have to be what
// was shown, the team's rules have to allow a merge still, and nothing may be broken by the set on
// the default branch as it is now.
func (l *Leader) unseenSet(ctx context.Context, p nodes.Project, c nodes.FileChange, tip string) (reason string, later bool) {
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	const left = ", so it was not merged"
	base, err := l.Engine.Source.Knowledge(ctx, p.Path, tip)
	switch {
	case errors.Is(err, knowledge.ErrInvalid):
		return "the knowledge on the default branch cannot be read" + left + ": " + err.Error(), false
	case err != nil:
		return unread(err)
	}
	edits := knowledge.Edits{}
	there := true
	for _, f := range c.Files {
		edits[f.Path] = f.After
		there = there && string(base.Docs[f.Path]) == string(f.After)
	}
	// Somebody merged it since the last look.
	if there {
		return "", true
	}
	var moved []string
	for _, d := range c.Decisions {
		if knowledge.Shown(base, d.Path) != d.Shown {
			moved = append(moved, d.Name())
		}
	}
	if len(moved) > 0 {
		return "changed on the default branch since you saw it" + left + ": " + strings.Join(moved, ", "), false
	}
	content, _, err := l.Publisher.TeamFile(ctx, p.Path, tip)
	switch {
	case errors.Is(err, settings.ErrInvalid):
		return err.Error() + left, false
	case err != nil:
		return unread(err)
	}
	team, err := settings.ParseTeam(content)
	if err == nil {
		err = permits(team, reach.Merge, c.BaseBranch, l.service(ctx, team, c.BaseBranch, p.Path))
	}
	if err != nil {
		return "the team's rules on the default branch forbid the merge: " + string(artifacts.Redact([]byte(err.Error()))), false
	}
	if broken := knowledge.Broken(base, base.With(edits), !team.FrontmatterOptional); len(broken) > 0 {
		return "on the default branch as it is now " + whatBreaks(c.Decisions) + " would break the knowledge" + left + ": " + strings.Join(broken, "; "), false
	}
	return "", false
}

func whatBreaks(decisions []knowledge.Decision) string {
	if _, edit := knowledge.EditOf(decisions); edit {
		return "the edit"
	}
	return "the decisions"
}

// ApprovedSource is the file a document of the commit links, as it was when it was approved; had is
// false where it never was, or git keeps those bytes no more.
func (l *Leader) ApprovedSource(ctx context.Context, project, commit, path string) ([]byte, bool, error) {
	if l.Publisher == nil {
		return nil, false, errNoDecisions
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return nil, false, err
	}
	base, err := l.Engine.Source.Knowledge(ctx, p.Path, commit)
	if err != nil {
		return nil, false, err
	}
	hash := knowledge.ApprovedHash(base, path)
	if hash == "" {
		return nil, false, nil
	}
	return l.Publisher.Approved(ctx, p.Path, commit, hash)
}

// verdicts are the kinds of a decision in Jig's order, with what its commit calls each.
var verdicts = []struct {
	verdict knowledge.Verdict
	title   string
}{{knowledge.Accepted, "Accept knowledge"}, {knowledge.Rejected, "Reject knowledge"}, {knowledge.Looked, "Mark knowledge reviewed"}, {knowledge.Edited, "Edit knowledge"}}

// plainID is an id that can stand in a title: it names nobody and closes no issue.
var plainID = regexp.MustCompile(`^[a-z0-9-]+$`)

// plainFile is the same of a document without an id, which is called by its file.
var plainFile = regexp.MustCompile(`^[A-Za-z]+\.md$`)

// titleWidth is how long a title may be that names the documents.
const titleWidth = 72

// decisionsMessage is the message of Jig's commit of the same decisions. A name that is not plain is
// left to the pull request, and the documents are counted.
func decisionsMessage(decisions []knowledge.Decision) string {
	ids := map[knowledge.Verdict][]string{}
	plain := true
	for _, d := range decisions {
		ids[d.Verdict] = append(ids[d.Verdict], d.Name())
		plain = plain && (plainID.MatchString(d.Name()) || plainFile.MatchString(d.Name()))
	}
	for _, v := range verdicts {
		if len(ids[v.verdict]) == len(decisions) {
			if plain {
				return v.title + ": " + strings.Join(ids[v.verdict], ", ") + "\n"
			}
			return counted(v.title, len(decisions)) + "\n"
		}
	}
	out := fmt.Sprintf("Decide knowledge: %d decisions\n", len(decisions))
	if !plain {
		return out
	}
	out += "\n"
	for _, v := range verdicts {
		if len(ids[v.verdict]) > 0 {
			out += string(v.verdict) + ": " + strings.Join(ids[v.verdict], ", ") + "\n"
		}
	}
	return out
}

func counted(title string, n int) string {
	if n == 1 {
		return title + ": 1 document"
	}
	return fmt.Sprintf("%s: %d documents", title, n)
}

// inCode is a text of somebody else's in the body of a pull request: inside a code span it calls nobody and closes
// nothing.
func inCode(s string) string {
	return "`" + strings.NewReplacer("`", "'", "\n", " ", "\r", " ").Replace(s) + "`"
}

// decisionsText is the title and the body of the pull request of a set. They come from what is
// recorded alone, so that they are the same after a restart.
func decisionsText(c nodes.FileChange) (title, body string) {
	title, _, _ = strings.Cut(decisionsMessage(c.Decisions), "\n")
	if len(title) > titleWidth {
		name, _, _ := strings.Cut(title, ":")
		title = counted(name, len(c.Decisions))
	}
	body = "This changes documents under .ai/knowledge/ and no other file.\n\n"
	for _, d := range c.Decisions {
		body += fmt.Sprintf("- %s: %s in %s\n", d.Verdict, inCode(d.Name()), inCode(d.Path))
	}
	return title, string(artifacts.Redact([]byte(body)))
}

func decisionsCommit(c nodes.FileChange) nodes.Commit {
	out := nodes.Commit{Parent: c.Base, Message: decisionsMessage(c.Decisions), At: c.At}
	for _, f := range c.Files {
		out.Files = append(out.Files, nodes.FileEdit{Path: f.Path, Had: true, Before: f.Before, After: f.After})
	}
	return out
}
