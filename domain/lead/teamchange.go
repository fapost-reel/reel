package lead

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// Publisher takes a change of the team's file, a set of decisions on knowledge or of roadmap edits, an
// edit of a specification or the section of the board out of the daemon:
// into a branch of the person's repository or to the forge. A commit of it holds what nodes.Commit
// allows, and it never writes a working file.
type Publisher interface {
	// HasOrigin reports whether the checkout at root has a remote named origin.
	HasOrigin(ctx context.Context, root string) (bool, error)
	// Repository is the one on the forge that origin names. An error says in words why none is known.
	Repository(ctx context.Context, root string) (forge.Repository, error)
	// LocalDefault is the default branch as the checkout knows it without the forge, and the commit at
	// its tip, whatever is checked out.
	LocalDefault(ctx context.Context, root string) (name, tip string, err error)
	// TeamFile is the team's file at a commit of the project; had is false where there is none.
	TeamFile(ctx context.Context, root, commit string) (content []byte, had bool, err error)
	// Carried says of each path whether git ignores it in a tree of the commit and whether the
	// project's folder holds it. Found are the folders of packages there that git ignores.
	Carried(ctx context.Context, root, commit string, paths []string) ([]settings.CarryPath, error)
	Found(ctx context.Context, root, commit string) ([]string, error)
	// Build is the hash of the commit. It refuses with nodes.ErrFileChanged when a file at the parent
	// is not the one it is given, and nothing leaves.
	Build(ctx context.Context, root string, c nodes.Commit) (string, error)
	// Keep, Push and Open carry out one step each, and a repeat of a step that took effect does
	// nothing. may is asked right before the step takes effect.
	Keep(ctx context.Context, root, branch string, c nodes.Commit, sha string, may func() error) error
	Push(ctx context.Context, root, account, branch string, c nodes.Commit, sha string, may func() error) error
	Open(ctx context.Context, root, account string, p forge.NewPullRequest, may func() error) (forge.PullRequest, error)
	// MergeUnchecked is Outbox.Merge for a change the person saw in full: it merges also a commit on
	// which no check ran. A run's work is never merged with it.
	MergeUnchecked(ctx context.Context, root, account string, pull artifacts.PullRequestContent) error
	// Ended is a pull request of the branch with the commit that is merged or closed already, and
	// none while one of the branch is open. It only asks.
	Ended(ctx context.Context, root, account, head, commit string) (pr forge.PullRequest, merged, found bool, err error)
	// MergedInto reports whether a pull request of the branch with the commit was merged into base.
	MergedInto(ctx context.Context, root, account, head, commit, base string) (bool, error)
	// Approved are the bytes of a file by the hash git gave it, found in the repository that holds the
	// commit or in the project's own; had is false where git keeps them no more.
	Approved(ctx context.Context, root, commit, hash string) (content []byte, had bool, err error)
}

// TeamPreview is what a change would do, for a person to say yes to.
type TeamPreview struct {
	Old string
	New string
	// Created says that there is no file yet.
	Created bool
	// Base is the commit of the default branch it was worked out from, Digest names what is shown.
	Base   string
	Digest string
	// Level is how far a yes would take it now.
	Level reach.Level
	Keys  []string
	Paths []settings.CarryPath
	// CI is what is known of the CI the full set of the checks would be left to, nil for a change that
	// leaves it to none.
	CI *CI
	// Holds is what will not go on at this level once the change is in the file, in sentences, "" for nothing.
	Holds string
}

// CI is whether checks run on a project's pull requests, as far as Reel can tell.
type CI struct {
	Seen CISeen
	// Looked is how many pull requests were looked at, Why what kept Reel from knowing.
	Looked int
	Why    string
}

type CISeen string

const (
	CIRuns    CISeen = "runs"
	CINone    CISeen = "none"
	CIUnknown CISeen = "unknown"
)

// changing is what a preview and a yes work from.
type changing struct {
	project nodes.Project
	// to is how far the change would go: never Ask, and Commit where there is no origin.
	to reach.Level
	// noForge says of a stale base that origin is of no forge Reel knows.
	noForge       bool
	base          string
	team          settings.Team
	before, after []byte
	had           bool
	baseBranch    string
	keys          []string
	paths         []settings.CarryPath
}

// seen names what a person is shown of a change: the file as it is and as it would be. Neither the
// commit nor the level is part of it, so that other changes of the default branch hold nothing back.
func (c changing) seen() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%t %d:%s %d:%s", c.had, len(c.before), c.before, len(c.after), c.after))
	return hex.EncodeToString(sum[:])
}

var errNoPublisher = fmt.Errorf("%w: this Reel sends no change of the team's settings", nodes.ErrRefused)

// teamBase is the project, how far a change of it goes and the commit it is worked out from: the
// default branch as the forge gives it now, or where nothing is asked of the forge, the tip of the
// checkout's own default branch.
func (l *Leader) teamBase(ctx context.Context, project string) (c changing, err error) {
	if l.Publisher == nil {
		return c, errNoPublisher
	}
	if err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		c.project, err = tx.Project(project)
		return err
	}); err != nil {
		return c, err
	}
	level := c.project.Reach
	if !level.Valid() {
		level = reach.Fallback
	}
	c.to, _ = reach.Effective(level, level)
	origin, err := l.Publisher.HasOrigin(ctx, c.project.Path)
	if err != nil {
		return c, err
	}
	if !origin {
		c.to = reach.Commit
	}
	if c.base, err = l.tip(ctx, c.project, c.to); err != nil {
		return c, fmt.Errorf("the default branch cannot be had: %w", err)
	}
	return c, nil
}

// tip is the commit of the default branch as a change that goes as far as to stands on it.
func (l *Leader) tip(ctx context.Context, p nodes.Project, to reach.Level) (string, error) {
	switch {
	case to == reach.Commit:
		_, tip, err := l.Publisher.LocalDefault(ctx, p.Path)
		return tip, err
	case l.Bases != nil:
		return l.Bases.Fresh(ctx, p.Path, p.Account)
	}
	return l.Base(ctx, p.Path)
}

// permits asks the team's rules of a change that goes as far as to. A change that is no run passes
// no gate, so it may not leave the project's scripts behind.
func permits(team settings.Team, to reach.Level, baseBranch, service string) error {
	if err := cmp.Or(team.Permits(to, baseBranch, service), team.Ungated(to)); err != nil {
		return fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	return nil
}

// into names the branch the pull request of a change goes into, where one is opened.
func (l *Leader) into(ctx context.Context, c changing) (changing, error) {
	if !opensPull(c.to) {
		return c, nil
	}
	err := l.baseAllows(ctx, c.project, c.team, c.to)
	if err != nil {
		return c, fmt.Errorf("%w: %w", nodes.ErrRefused, err)
	}
	if c.baseBranch == "" {
		if c.baseBranch, err = l.Outbox.DefaultBranch(ctx, c.project.Path, c.project.Account); err != nil {
			return c, fmt.Errorf("the default branch on %s is not known: %w", l.Outbox.Words(ctx, c.project.Path).Service, err)
		}
	}
	return c, nil
}

// prepare works out the change at the base of c. What a person can put right is a
// settings.FieldError or nodes.ErrRefused. It changes nothing.
func (l *Leader) prepare(ctx context.Context, c changing, want settings.Values) (changing, error) {
	root := c.project.Path
	var err error
	if c.before, c.had, err = l.Publisher.TeamFile(ctx, root, c.base); errors.Is(err, settings.ErrInvalid) {
		return c, &settings.FieldError{Field: settings.FieldFile, Reason: err.Error()}
	} else if err != nil {
		return c, err
	}
	if c.had {
		// What cannot be read holds nothing back here: Edit says why it cannot be changed.
		c.team, _ = settings.ParseTeam(c.before)
	}
	if err := permits(c.team, c.to, "", ""); err != nil {
		return c, err
	}
	if !c.had {
		// The forge names the branch where something is asked of it.
		if c.to != reach.Commit {
			c.baseBranch, err = l.Outbox.DefaultBranch(ctx, root, c.project.Account)
		} else {
			c.baseBranch, _, err = l.Publisher.LocalDefault(ctx, root)
		}
		if err != nil {
			return c, fmt.Errorf("the default branch is not known: %w", err)
		}
	}
	if c, err = l.into(ctx, c); err != nil {
		return c, err
	}
	if c.after, c.keys, err = settings.Edit(c.before, c.had, want, c.baseBranch); err != nil {
		return c, err
	}
	if slices.Contains(c.keys, "git.branch_template") {
		name, err := (settings.Team{BranchTemplate: want.BranchTemplate}).Branch("task")
		if err == nil {
			err = l.named(ctx, root, settings.FieldTemplate, name, settings.DefaultBranchTemplate)
		}
		if err != nil {
			return c, err
		}
	}
	if given := want.Keys["git.base_branch"]; len(given) == 1 && slices.Contains(c.keys, "git.base_branch") {
		if err := l.named(ctx, root, "git.base_branch", given[0], "main"); err != nil {
			return c, err
		}
	}
	paths, err := settings.CarryPaths(want.Carry)
	if err != nil {
		return c, err
	}
	if c.paths, err = l.Publisher.Carried(ctx, root, c.base, paths); err != nil {
		return c, err
	}
	// A path the file names already is shown as it is; a new list is refused for one that is in the way.
	if slices.Contains(c.keys, "worktree.carry") {
		for _, p := range c.paths {
			if !p.Ignored {
				return c, &settings.FieldError{Field: settings.FieldCarry, Reason: fmt.Sprintf("%q cannot be carried: %s.", p.Path, p.Why)}
			}
		}
	}
	return c, nil
}

// named refuses at the field a name that git takes for no branch's. such is a value the field may have.
func (l *Leader) named(ctx context.Context, root, field, name, such string) error {
	_, err := l.Engine.Source.BranchTaken(ctx, root, name)
	if errors.Is(err, settings.ErrInvalid) {
		return &settings.FieldError{Field: field, Reason: "Git takes " + name + " for no branch name. Give another, such as " + such + "."}
	}
	return err
}

// holds is what will not go on at the level of c once the change is in the file. Nothing is held before it: prepare
// refuses a change where the file as it is holds one.
func (l *Leader) holds(ctx context.Context, c changing) (string, error) {
	team, err := settings.ParseTeam(c.after)
	if err != nil {
		return "", err
	}
	if held := team.Permits(c.to, c.baseBranch, l.service(ctx, team, c.baseBranch, c.project.Path)); held != nil {
		return fmt.Sprintf("Once this is in the file, Reel starts no run that sends its work and sends no change made on its pages, because %s.", held), nil
	}
	if team.Ungated(c.to) != nil {
		return fmt.Sprintf("Once this is in the file, Reel opens no %s for a change made on its pages, such as one of these settings: the scripts of hooks.ready, "+
			"hooks.consolidate and hooks.ship run only over the work of a run. To send one, choose the level Commit or Branch. Runs go on while each script is there and passes.", l.Outbox.Words(ctx, c.project.Path).Request), nil
	}
	return "", nil
}

func opensPull(level reach.Level) bool { return level == reach.PullRequest || level == reach.Merge }

// PreviewTeam works out what the wanted values would make of the team's file. It changes nothing.
func (l *Leader) PreviewTeam(ctx context.Context, project string, want settings.Values) (TeamPreview, error) {
	var none TeamPreview
	c, err := l.teamBase(ctx, project)
	if err == nil {
		c, err = l.prepare(ctx, c, want)
	}
	if err != nil {
		return none, err
	}
	out := TeamPreview{Old: string(c.before), New: string(c.after), Created: !c.had, Base: c.base, Digest: c.seen(),
		Level: c.to, Keys: c.keys, Paths: c.paths}
	if want.FullRun == "ci" && slices.Contains(c.keys, "verify.full_run") {
		out.CI = l.ci(ctx, c)
	}
	if out.Holds, err = l.holds(ctx, c); err != nil {
		return none, err
	}
	return out, nil
}

// ciWithin bounds the look for a project's CI: the person waits for the change meanwhile.
const ciWithin = 20 * time.Second

// ci is whether checks run on the project's pull requests. It only advises, so a failure is "not known".
func (l *Leader) ci(ctx context.Context, c changing) *CI {
	if c.to == reach.Commit {
		return &CI{Seen: CIUnknown, Why: "the change stays on this Mac, so nobody was asked"}
	}
	asking, cancel := context.WithTimeout(ctx, ciWithin)
	defer cancel()
	return l.checksSeen(ctx, asking, c.project.Path, c.project.Account)
}

// checksSeen looks for checks on the newest pull requests of the checkout's repository until asking ends.
func (l *Leader) checksSeen(ctx, asking context.Context, root, account string) *CI {
	found, err := l.Outbox.ChecksRun(asking, root, account)
	switch {
	case err != nil:
		return &CI{Seen: CIUnknown, Why: l.unheard(ctx, asking, root, err)}
	case found.Seen:
		return &CI{Seen: CIRuns, Looked: found.Looked}
	case found.Looked == 0:
		return &CI{Seen: CIUnknown, Why: "it found no recent " + l.Outbox.Words(ctx, root).Request + " from the repository's own branches into the default branch"}
	}
	return &CI{Seen: CINone, Looked: found.Looked}
}

// SendTeam is a person's yes to what was shown to them, at the base it was shown from. The default
// branch is asked for anew: nodes.ErrFileChanged says that the file is another than the one shown,
// and then nothing is recorded. The change is recorded and then carried out by the leader.
func (l *Leader) SendTeam(ctx context.Context, project string, want settings.Values, base, digest string) (nodes.FileChange, error) {
	var none nodes.FileChange
	c, err := l.teamBase(ctx, project)
	if err != nil {
		return none, err
	}
	root := c.project.Path
	changed := fmt.Errorf("%w: %s", nodes.ErrFileChanged, settings.TeamFile)
	now, had, err := l.Publisher.TeamFile(ctx, root, c.base)
	if err != nil {
		return none, err
	}
	// The base shown may be gone, or be none: then what was shown cannot be told.
	then, hadThen, err := l.Publisher.TeamFile(ctx, root, base)
	if err != nil || had != hadThen || string(now) != string(then) {
		return none, changed
	}
	if c, err = l.prepare(ctx, c, want); err != nil {
		return none, err
	}
	if c.seen() != digest {
		return none, changed
	}
	id := uuid.NewV7().String()
	branch, err := l.teamBranch(c, id)
	if err != nil {
		return none, err
	}
	out := nodes.FileChange{ID: id, Project: project, Kind: nodes.TeamSettings, Branch: branch, Base: c.base, BaseBranch: c.baseBranch, Level: c.to,
		Keys: c.keys, Created: !c.had, Text: string(c.after), At: l.Engine.Now().UTC().Truncate(time.Second), State: nodes.ChangeSending}
	if out.Commit, err = l.Publisher.Build(ctx, root, teamCommit(out, c.before)); err != nil {
		return none, err
	}
	if err := l.Engine.RecordFileChange(ctx, out, nodes.Anew{}); err != nil {
		return none, err
	}
	return out, nil
}

// teamBranch is the team's template with an id of the change's own. The template is the one in force;
// where that one gives no name, the new one does, or the change that mends it could never be sent.
func (l *Leader) teamBranch(c changing, id string) (string, error) {
	name := "team-settings-" + id[len(id)-8:]
	if branch, err := c.team.Branch(name); err == nil {
		return branch, nil
	}
	after, err := settings.ParseTeam(c.after)
	if err != nil {
		return "", err
	}
	branch, err := after.Branch(name)
	if err != nil {
		return "", &settings.FieldError{Field: settings.FieldTemplate, Reason: err.Error()}
	}
	return branch, nil
}

// teamTitle and teamBody say in plain words what a change is. They come from what is recorded alone,
// so that the commit and the pull request are the same after a restart.
func teamTitle(c nodes.FileChange) string {
	if c.Created {
		return "Add the team's settings"
	}
	return "Change the team's settings"
}

func teamBody(c nodes.FileChange) string {
	return "This changes " + settings.TeamFile + ", the settings the team shares, and no other file.\n\nKeys: " + strings.Join(c.Keys, ", ") + "\n"
}

func teamCommit(c nodes.FileChange, before []byte) nodes.Commit {
	return nodes.Commit{Parent: c.Base, Message: teamTitle(c) + ": " + strings.Join(c.Keys, ", ") + "\n", At: c.At,
		Files: []nodes.FileEdit{{Path: settings.TeamFile, Had: !c.Created, Before: before, After: []byte(c.Text)}}}
}

// commitOf is the commit of a recorded change. It comes from the record and the base alone, so that it
// is the same after a restart.
func (l *Leader) commitOf(ctx context.Context, root string, c nodes.FileChange) (nodes.Commit, error) {
	switch c.Kind {
	case nodes.KnowledgeDecisions:
		return decisionsCommit(c), nil
	case nodes.RoadmapEdits:
		return roadmapCommit(c), nil
	case nodes.SpecEdits:
		return specCommit(c), nil
	case nodes.BoardText:
		file, err := l.BoardSource.BoardFile(ctx, root, c.Base)
		return boardCommit(c, file.Content), err
	}
	before, _, err := l.Publisher.TeamFile(ctx, root, c.Base)
	return teamCommit(c, before), err
}

// pullText is the title and the body of a change's pull request.
func pullText(c nodes.FileChange) (title, body string) {
	switch c.Kind {
	case nodes.KnowledgeDecisions:
		return decisionsText(c)
	case nodes.RoadmapEdits:
		return roadmapText(c)
	case nodes.SpecEdits:
		return specText(c)
	case nodes.BoardText:
		return boardText(c)
	}
	return teamTitle(c), teamBody(c)
}

// publishing carries out the recorded changes, at once and then every Poll, until ctx ends. All it
// knows of one is in the record, so a daemon that stops at any point goes on with the same branch and
// commit: each step does nothing when it took effect already.
func (l *Leader) publishing(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.Poll, 250*time.Millisecond))
	defer ticker.Stop()
	later := map[string]time.Time{}
	for ctx.Err() == nil {
		changes, err := l.changes(ctx, nodes.ChangeSending)
		if err != nil && ctx.Err() == nil {
			l.log().Error("the changes to be sent cannot be read", "error", err)
		}
		for _, c := range changes {
			if ctx.Err() != nil {
				return
			}
			if time.Now().Before(later[c.ID]) {
				continue
			}
			// A shut gate is no failure of the change: the next look asks again.
			if err := l.publish(ctx, c); err != nil && ctx.Err() == nil && !errors.Is(err, nodes.ErrShut) {
				l.log().Warn("a change waits to be sent", "change", c.ID, "error", err)
				later[c.ID] = time.Now().Add(orElse(l.Pause, 30*time.Second))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (l *Leader) changes(ctx context.Context, state nodes.ChangeState) (out []nodes.FileChange, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		for _, kind := range nodes.ChangeKinds() {
			all, err := tx.FileChanges("", kind)
			if err != nil {
				return err
			}
			for _, c := range all {
				if c.State != state {
					continue
				}
				// Its steps run git in the project: it waits until a person has looked.
				if p, err := tx.Project(c.Project); err == nil && (p.Tampered != "" || p.Trust.Allows() != nil) {
					continue
				}
				out = append(out, c)
			}
		}
		return nil
	})
	return out, err
}

// levelNow is the project, and how far the change may go at this moment: never further than the
// person's yes, and no further than the project stands now.
func (l *Leader) levelNow(ctx context.Context, c nodes.FileChange) (p nodes.Project, to reach.Level, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(c.Project)
		return err
	})
	to, _ = reach.Effective(c.Level, p.Reach)
	return p, to, err
}

var errLowered = errors.New("the level of the project was lowered meanwhile")

// publish takes a change from its record to where its level ends. An error is one that may pass by
// itself; anything else ends the change with its reason.
func (l *Leader) publish(ctx context.Context, c nodes.FileChange) error {
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkSend, Project: c.Project, What: whatChanges(c)})
	if err != nil {
		return err
	}
	defer leave()
	p, _, err := l.levelNow(ctx, c)
	if err != nil {
		return err
	}
	// may is asked right before a step takes effect.
	may := func(holds func(reach.Level) bool) func() error {
		return func() error {
			if err := l.Engine.Trusted(ctx, c.Project, ""); err != nil {
				return err
			}
			_, to, err := l.levelNow(ctx, c)
			switch {
			case err != nil:
				return fmt.Errorf("%w: %w", errUnread, err)
			case !holds(to):
				return errLowered
			}
			return nil
		}
	}
	end := func(state nodes.ChangeState, reason string) error {
		// A daemon that stops writes nothing: the next one goes on.
		if ctx.Err() != nil {
			return nil
		}
		c.State, c.Reason = state, reason
		return l.Engine.MoveFileChange(context.WithoutCancel(ctx), c)
	}
	// words are those of the forge, for the sentences that name it.
	words := func() forge.Words { return l.Outbox.Words(ctx, p.Path) }
	// failed is a step that did not take effect. sent is what is so where the level was lowered, known
	// is what can be said once a passing failure is given up.
	failed := func(err error, sent, known string) error {
		var fault interface{ Fault() executors.Failure }
		var after time.Duration
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, errLowered):
			return end(nodes.ChangeFailed, "The level of the project was lowered meanwhile, so "+sent+".")
		case errors.Is(err, errUnread), errors.Is(err, forge.ErrUnknown), errors.As(err, &fault) && passes(fault.Fault().Kind):
			// Looked at only after a try that failed, so that a machine that slept tries once more.
			w := l.waiting(time.Duration(p.ChecksWait)*time.Minute, c.At, c.Level)
			if w.waited < w.within {
				return err
			}
			after = w.within
		}
		why := strings.ReplaceAll(err.Error(), "ship: ", "")
		if kind := executors.FailureOf(err).Kind; kind != "" {
			why = string(kind) + ": " + why
		}
		if after != 0 {
			why = fmt.Sprintf("It still failed %d minutes after your yes, so it was given up: %s. You can send it again. The last failure: %s",
				int(after.Minutes()), known, why)
		}
		return end(nodes.ChangeFailed, string(artifacts.Redact([]byte(why))))
	}
	// unsure is what is known of a step whose outcome may be that nobody can tell.
	unsure := func(err error, known, unknown string) string {
		if errors.Is(err, forge.ErrUnknown) {
			return unknown
		}
		return known
	}
	nothing := "nothing is known to have been sent to the branch " + c.Branch

	commit, err := l.commitOf(ctx, p.Path, c)
	if err != nil {
		return failed(err, "nothing was sent", nothing)
	}
	if c.Level == reach.Commit {
		if err := l.Publisher.Keep(ctx, p.Path, c.Branch, commit, c.Commit, may(func(reach.Level) bool { return true })); err != nil {
			return failed(err, "no branch was made", "no branch "+c.Branch+" is known to have been made")
		}
		return end(nodes.ChangeKept, "")
	}
	// One that a person merged or closed before its end was written is the change's own. It is looked
	// for before the push, which would make anew a branch that was removed with it.
	if opensPull(c.Level) {
		pull, merged, found, err := l.Publisher.Ended(ctx, p.Path, p.Account, c.Branch, c.Commit)
		if err != nil {
			return failed(err, "nothing was sent", "what reached "+words().Service+" could not be asked")
		}
		if found {
			c.PullURL, c.PullNumber, c.OpenedAt = pull.URL, pull.Number, l.Engine.Now().UTC()
			return l.changeEnded(ctx, c, p, merged, "the "+words().Request+" was closed")
		}
	}
	// As for a run: a level lowered before anything left sends nothing.
	if err := l.Publisher.Push(ctx, p.Path, p.Account, c.Branch, commit, c.Commit,
		may(func(to reach.Level) bool { return to == c.Level })); err != nil {
		return failed(err, "nothing was sent", unsure(err, nothing, "whether the branch "+c.Branch+" was pushed is not known"))
	}
	if !opensPull(c.Level) {
		return end(nodes.ChangePushed, "")
	}
	title, body := pullText(c)
	pull, err := l.Publisher.Open(ctx, p.Path, p.Account,
		forge.NewPullRequest{Title: title, Body: body, Head: c.Branch, Base: c.BaseBranch}, may(opensPull))
	switch {
	case errors.Is(err, errLowered):
		return end(nodes.ChangePushed, "The level of the project was lowered meanwhile: the branch is pushed and no "+words().Request+" was opened.")
	case err != nil:
		pushed, request := "the branch "+c.Branch+" is pushed", words().Request
		return failed(err, "no "+request+" was opened", unsure(err, pushed+" and no "+request+" is known to have been opened",
			pushed+"; whether a "+request+" was opened is not known"))
	}
	c.PullURL, c.PullNumber, c.OpenedAt = pull.URL, pull.Number, l.Engine.Now().UTC()
	if c.Level != reach.Merge {
		return end(nodes.ChangeOpened, "")
	}
	return end(nodes.ChangeWaiting, "")
}

// whatChanges names what a change that is no run changes.
func whatChanges(c nodes.FileChange) string {
	switch c.Kind {
	case nodes.KnowledgeDecisions:
		if _, edit := knowledge.EditOf(c.Decisions); edit {
			return "a document of knowledge"
		}
		return "decisions on knowledge"
	case nodes.RoadmapEdits:
		return "edits of a roadmap"
	case nodes.SpecEdits:
		return "edits of a specification"
	case nodes.BoardText:
		return "the section of the board"
	}
	return "the team's settings"
}

// errUnread is a level that could not be read, which says nothing of the change.
var errUnread = errors.New("the level of the project cannot be read")

// mergeChange is one look at the pull request of a change, decided as that of a run is.
func (l *Leader) mergeChange(ctx context.Context, c nodes.FileChange, before look) look {
	p, to, err := l.levelNow(ctx, c)
	if err != nil {
		l.log().Error("what waits to be merged cannot be read", "change", c.ID, "error", err)
		return before
	}
	// Held for a release, as a run's merge is.
	checks := time.Duration(p.ChecksWait) * time.Minute
	held, since := l.heldNow(ctx, c.Project, checks)
	if held {
		return ""
	}
	if c.OpenedAt.After(since) {
		since = c.OpenedAt
	}
	pull := artifacts.PullRequestContent{URL: c.PullURL, Number: c.PullNumber, Branch: c.Branch, Commit: c.Commit}
	state, err := l.Outbox.State(ctx, p.Path, p.Account, pull, nil)
	if ctx.Err() != nil {
		return ""
	}
	if err != nil {
		l.log().Warn("the pull request cannot be asked about", "change", c.ID, "error", err)
	}
	// The person saw everything it changes, so a repository with no check merges it.
	w := l.waiting(checks, since, to)
	w.commit, w.unchecked = c.Commit, true
	w.words = func() forge.Words { return l.Outbox.Words(ctx, p.Path) }
	v := judge(w, state, err, before)
	ended := func(merged bool, reason string) {
		if err := l.changeEnded(ctx, c, p, merged, reason); err != nil {
			l.log().Error("how a merge ended could not be written", "change", c.ID, "error", err)
		}
	}
	switch v.act {
	case end:
		ended(v.merged, v.reason)
	case mergeIt:
		// What was seen has to be on the default branch still: GitHub would join another text of
		// another line without a word.
		reason, later := l.unseen(ctx, p, c)
		switch {
		case ctx.Err() != nil || later:
			return v.next
		case reason != "":
			ended(false, reason)
			return v.next
		}
		// Read again right before, as for a run.
		if _, to, err := l.levelNow(ctx, c); err != nil || to != reach.Merge || ctx.Err() != nil {
			return v.next
		}
		if held, _ := l.heldNow(ctx, c.Project, checks); held {
			return ""
		}
		leaveMerge, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkMerge, Project: c.Project, What: whatChanges(c)})
		if err != nil {
			return v.next
		}
		defer leaveMerge()
		switch err := l.Publisher.MergeUnchecked(ctx, p.Path, p.Account, pull); {
		case err == nil:
			ended(true, "")
		case errors.Is(err, forge.ErrConflict):
			ended(false, w.words().Service+" refused to merge it: it conflicts with its base")
		case errors.Is(err, forge.ErrRefused):
			ended(false, w.words().Service+" refused to merge it: "+refusal(err))
		default:
			l.log().Warn("the merge did not answer", "change", c.ID, "error", err)
		}
	}
	return v.next
}

// unseen says why a change whose pull request is green is not merged: reason when the default branch
// no longer holds what the person saw or the team's rules there forbid it, later when that cannot be
// told yet, or the branch holds the change already and the next look will find it merged.
func (l *Leader) unseen(ctx context.Context, p nodes.Project, c nodes.FileChange) (reason string, later bool) {
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	tip, err := l.tip(ctx, p, reach.Merge)
	if err != nil {
		return unread(err)
	}
	switch c.Kind {
	case nodes.KnowledgeDecisions:
		return l.unseenSet(ctx, p, c, tip)
	case nodes.RoadmapEdits:
		return l.unseenRoadmap(ctx, p, c, tip)
	case nodes.SpecEdits:
		return l.unseenSpec(ctx, p, c, tip)
	case nodes.BoardText:
		return l.unseenBoard(ctx, p, c, tip)
	}
	changed := settings.TeamFile + " has changed on the default branch since you saw it, so it was not merged"
	old, had, err := l.Publisher.TeamFile(ctx, p.Path, c.Base)
	if err != nil {
		return unread(err)
	}
	now, has, err := l.Publisher.TeamFile(ctx, p.Path, tip)
	switch {
	case errors.Is(err, settings.ErrInvalid):
		return changed, false
	case err != nil:
		return unread(err)
	case has && string(now) == c.Text:
		return "", true
	case has != had || string(now) != string(old):
		return changed, false
	}
	return "", false
}

// changeEnded writes how the wait for a change's merge ended. After a merge the default branch is
// fetched, so that the page can show the file as it is now before the person has fetched it.
func (l *Leader) changeEnded(ctx context.Context, c nodes.FileChange, p nodes.Project, merged bool, reason string) error {
	c.State, c.Reason = nodes.ChangeOpened, reason
	if merged {
		c.State, c.Reason = nodes.ChangeMerged, ""
		if l.Bases != nil {
			landed, err := l.Bases.Fresh(ctx, p.Path, p.Account)
			if err != nil {
				l.log().Warn("the default branch cannot be fetched after a merge", "change", c.ID, "error", err)
			}
			c.Landed = landed
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return l.Engine.MoveFileChange(context.WithoutCancel(ctx), c)
}

// TeamCommit is the commit the page reads the team's file from, given the one the person's checkout
// knows: the merge of the last change while that commit still has the file it replaced.
func (l *Leader) TeamCommit(ctx context.Context, project, known string) string {
	if l.Publisher == nil {
		return known
	}
	var p nodes.Project
	var last nodes.FileChange
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		if p, err = tx.Project(project); err != nil {
			return err
		}
		all, err := tx.FileChanges(project, nodes.TeamSettings)
		for _, c := range all {
			if c.State == nodes.ChangeMerged && c.Landed != "" {
				last = c
			}
		}
		return err
	}); err != nil || last.Landed == "" {
		return known
	}
	old, had, err := l.Publisher.TeamFile(ctx, p.Path, last.Base)
	if err != nil {
		return known
	}
	now, has, err := l.Publisher.TeamFile(ctx, p.Path, known)
	if err != nil || had != has || string(old) != string(now) {
		return known
	}
	return last.Landed
}

// FoundCarried are the folders of packages in the project's folder that a tree could be given.
func (l *Leader) FoundCarried(ctx context.Context, project, commit string) ([]string, error) {
	if l.Publisher == nil {
		return []string{}, nil
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return nil, err
	}
	return l.Publisher.Found(ctx, p.Path, commit)
}
