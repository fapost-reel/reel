package lead

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/secrets"
	"github.com/fapost-reel/reel/domain/tracker"
)

// A person sets a board up on the page: the address of the tracker and their token, where the cards stand, the columns
// and what leads to them. What comes out is the section board, sent as every other change of the project's files is, and
// the press that sends it is the yes to it. The tracker is only read, but for the one request that makes a place there.

// setsUp says why this Reel sets no board up, nil when it does.
func (l *Leader) setsUp() error {
	if err := l.KeepsTrackers(); err != nil {
		return err
	}
	if len(l.BoardSetup) == 0 || l.BoardSource == nil || l.Bases == nil || l.Publisher == nil {
		return errNoTrackers
	}
	return nil
}

// BoardAt is where a board is set up: a project of the list, or a folder that is about to be connected. The section of
// a folder goes with the commit of its connection.
type BoardAt struct {
	Project string
	// Folder is the folder by its real name, "" for a project; Account is who its forge is asked as, "" for the one kept.
	Folder, Account string
	// Kind is the tracker, "" while none is chosen.
	Kind string
}

// asking is a tracker as the steps of a setup ask it: its module, and the repository where it keeps its places by one.
type asking struct {
	external.Connector
	at         BoardAt
	words      external.TrackerWords
	repository forge.Repository
}

// of is the tracker for a repository.
func (l *Leader) of(at BoardAt, kind string, repository forge.Repository) (asking, error) {
	for _, c := range l.BoardSetup {
		if words := c.Words(repository); words.Kind == kind {
			return asking{c, at, words, repository}, nil
		}
	}
	return asking{}, fmt.Errorf("%w: choose a tracker of the list", nodes.ErrRefused)
}

// chosen is the tracker of at for the repository its folder has as origin.
func (l *Leader) chosen(ctx context.Context, at BoardAt) (asking, error) {
	if err := l.setsUp(); err != nil {
		return asking{}, err
	}
	// Every talk with a tracker in a setup begins here.
	if err := l.Engine.Trusted(ctx, at.Project, at.Folder); err != nil {
		return asking{}, err
	}
	a, err := l.of(at, at.Kind, forge.Repository{})
	if err != nil || a.words.Host == "" {
		return a, err
	}
	folder, err := l.boardFolder(ctx, at)
	if err != nil {
		return a, err
	}
	r, err := l.Publisher.Repository(ctx, folder)
	if err != nil {
		return a, err
	}
	// A forge of many servers has its own words for each.
	if a, err = l.of(at, at.Kind, r); err != nil {
		return a, err
	}
	if r.Host != a.words.Host {
		return a, fmt.Errorf("%w: %s holds the cards of repositories on %s, and this one is on %s", nodes.ErrRefused, a.words.Title, a.words.Host, r.Host)
	}
	if err := tracker.CheckAddress(a.words.Address); err != nil {
		return a, refusedBy(err)
	}
	return a, nil
}

// section describes the board a person chose. What the page does not say, or says of another repository, is put right.
func (a asking) section(draft external.SectionDraft) (external.DeclaredBoard, error) {
	draft.Address, draft.Owner, draft.Repository = cmp.Or(a.words.Address, draft.Address), a.repository.Owner, a.repository.Name
	board, err := a.Section(draft)
	if err != nil {
		return board, refusedBy(err)
	}
	return board, nil
}

// other is what a person can choose in place of a name that is taken.
func (a asking) other() string {
	if a.words.Short != "" {
		return "another id"
	}
	return "another name"
}

// token is the one the tracker at the address is asked with, for the caller to clear.
func (l *Leader) token(ctx context.Context, a asking, address string) ([]byte, error) {
	if a.words.Program == "" {
		token, err := l.trackerToken(ctx, address)
		if errors.Is(err, secrets.ErrMissing) {
			return nil, fmt.Errorf("%w: no token for this address is saved: type it first", nodes.ErrRefused)
		}
		return token, err
	}
	account := ""
	if a.at.Folder != "" {
		c, err := l.connectionOf(ctx, a.at.Folder, a.at.Account)
		if err != nil {
			return nil, err
		}
		account = c.account
	} else {
		var p nodes.Project
		if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(a.at.Project); return err }); err != nil {
			return nil, err
		}
		account = p.Account
	}
	token, err := l.Tracker.Lend(ctx, a.words.Program, address, account)
	if err != nil {
		return nil, refusedBy(err)
	}
	return token, nil
}

// boardFolder is the folder the cards of at belong to.
func (l *Leader) boardFolder(ctx context.Context, at BoardAt) (string, error) {
	if at.Folder != "" {
		return at.Folder, nil
	}
	var p nodes.Project
	err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(at.Project); return err })
	return p.Path, err
}

// attachable says why the folder could not be connected with a section now. The folder is asked first, by a plan with
// the board and the id in with: a pull helps nothing where its own file is the reason. Then the forge is asked as
// SendConnection asks it, since the cards follow its default branch.
func (l *Leader) attachable(ctx context.Context, at BoardAt, with attach.Tracker) (attach.Proposal, error) {
	var none attach.Proposal
	c, err := l.connectionOf(ctx, at.Folder, at.Account)
	if err != nil {
		return none, err
	}
	if c.project.ID != "" {
		return none, fmt.Errorf("%w: the folder is a project of the list: set its board up in its settings", nodes.ErrRefused)
	}
	if origin, err := l.Publisher.HasOrigin(ctx, at.Folder); err != nil {
		return none, err
	} else if !origin {
		return none, fmt.Errorf("%w: the folder has no remote named origin, and the cards move by the default branch of the forge", nodes.ErrRefused)
	}
	branch, err := l.Folder.Branch(ctx, at.Folder)
	if err != nil {
		return none, err
	}
	if branch.State != attach.BranchNone {
		return none, fmt.Errorf("%w: the folder has the branch %s or is connected already. Look at the folder again", nodes.ErrRefused, attach.AttachBranch)
	}
	plan, err := l.withSection(ctx, at, with)
	if err != nil {
		return none, err
	}
	now, err := l.boardOf(ctx, nodes.Project{Path: at.Folder, Account: c.account})
	if err != nil {
		return none, err
	}
	const behind = "Bring your default branch up to date with `git pull`, then look at the folder again"
	if attached, err := l.Connector.Attached(ctx, at.Folder, now.Commit); err != nil {
		return none, err
	} else if attached {
		return none, fmt.Errorf("%w: the project is connected on the forge already. %s", nodes.ErrRefused, behind)
	}
	if now.Found {
		return none, fmt.Errorf("%w: the default branch on the forge describes a board already. %s", nodes.ErrRefused, behind)
	}
	if _, err := l.connectionAllowed(ctx, c, now.Commit); err != nil {
		return none, err
	}
	return plan, nil
}

// withSection is the plan of the connection with the board in with, or why the section has no place there.
func (l *Leader) withSection(ctx context.Context, at BoardAt, with attach.Tracker) (attach.Proposal, error) {
	plan, err := l.Folder.Propose(ctx, at.Folder, &with)
	if err == nil && plan.NoBoard != nil {
		// In words alone: the section an external.UnwrittenError holds is for a file that a person writes themselves.
		err = fmt.Errorf("%w: %s", nodes.ErrRefused, plan.NoBoard)
	}
	return plan, err
}

// sample is a section to try a file with before anything is chosen.
func (a asking) sample() (external.DeclaredBoard, error) {
	return a.section(a.Sample(a.repository.Owner, a.repository.Name))
}

// sampled is attachable with a sample of a section, for the id a place has or is to have.
func (l *Leader) sampled(ctx context.Context, a asking, short string) (attach.Proposal, error) {
	sample, err := a.sample()
	if err != nil {
		return attach.Proposal{}, err
	}
	return l.attachable(ctx, a.at, attach.Tracker{Board: sample, Numbers: a.Numbers(short)})
}

// sampleShort is an id of a place for a try before one is chosen.
const sampleShort = "REEL"

// ChosenTracker is what a person chose for a folder, as its connection takes it.
func (l *Leader) ChosenTracker(ctx context.Context, at BoardAt, draft external.SectionDraft, short string) (attach.Tracker, error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return attach.Tracker{}, err
	}
	board, err := a.section(draft)
	return attach.Tracker{Board: board, Numbers: a.Numbers(short)}, err
}

var errDescribed = fmt.Errorf("%w: the default branch describes a board already: look at that one, and allow it or take it out of %s first",
	nodes.ErrRefused, process.ProjectPath)

// SaveSetupTracker keeps the person's token for the address they typed, once the tracker has said whose it is. Where
// the default branch describes a board the address is that text's, and its token waits for a yes to it (SaveTracker).
// None is kept for a folder that could not be connected with a section.
func (l *Leader) SaveSetupTracker(ctx context.Context, at BoardAt, address string, value []byte) error {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return err
	}
	if a.words.Program != "" {
		return fmt.Errorf("%w: %s holds the token of %s: none is typed for it", nodes.ErrRefused, a.words.Program, a.words.Name)
	}
	// Not quoted: what stands in the wrong field may be the token.
	if tracker.CheckAddress(address) != nil {
		return fmt.Errorf("%w: write the address as %s: https:// and the exact host in lower case, then a path where there is one, with no / at its end", nodes.ErrRefused, a.words.Example)
	}
	if err := secrets.CheckTracker(value); err != nil {
		return refusedBy(err)
	}
	l.trackerTokens.Lock()
	defer l.trackerTokens.Unlock()
	if at.Folder != "" {
		if _, err := l.sampled(ctx, a, sampleShort); err != nil {
			return err
		}
	} else if now, err := l.ReadBoard(ctx, at.Project); err != nil {
		return err
	} else if now.Found {
		return errDescribed
	}
	as, err := a.Who(ctx, external.TrackerAt{Address: address, Token: value})
	if err != nil {
		return refusedBy(err)
	}
	return l.keepTracker(ctx, address, as.Login, value)
}

// SetupAccount is whose the token is that a program holds for the tracker of at. An error says what the token lacks.
func (l *Leader) SetupAccount(ctx context.Context, at BoardAt) (as string, err error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return "", err
	}
	if a.words.Program == "" {
		return "", fmt.Errorf("%w: no program holds the token of %s", nodes.ErrRefused, a.words.Name)
	}
	err = l.withTracker(ctx, a, a.words.Address, func(to external.TrackerAt) error {
		who, err := a.Who(ctx, to)
		as = who.Login
		return err
	})
	return as, err
}

// withTracker gives the tracker at the address, with its token, to one use. One that has a single address is asked there.
func (l *Leader) withTracker(ctx context.Context, a asking, address string, use func(to external.TrackerAt) error) error {
	address = cmp.Or(a.words.Address, address)
	token, err := l.token(ctx, a, address)
	if err != nil {
		return err
	}
	defer clear(token)
	err = use(external.TrackerAt{Address: address, Owner: a.repository.Owner, Repository: a.repository.Name, Token: token})
	if e := (*external.TrackerError)(nil); errors.As(err, &e) {
		return refusedBy(err)
	}
	return err
}

// BoardPlaces are the places of a tracker a person may choose from; more says that there are others.
func (l *Leader) BoardPlaces(ctx context.Context, at BoardAt, address, search string) (places []external.TrackerPlace, more bool, err error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return nil, false, err
	}
	err = l.withTracker(ctx, a, address, func(to external.TrackerAt) (err error) {
		places, more, err = a.Places(ctx, to, search)
		return err
	})
	return places, more, err
}

// BoardFields are the state fields of a place, each with its columns.
func (l *Leader) BoardFields(ctx context.Context, at BoardAt, address, place string) (fields []external.StateField, err error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return nil, err
	}
	err = l.withTracker(ctx, a, address, func(to external.TrackerAt) (err error) {
		fields, err = a.Fields(ctx, to, place)
		return err
	})
	return fields, err
}

// TryBoard reads where the card of an issue stands, as the section would. What leads to the columns may still be open.
func (l *Leader) TryBoard(ctx context.Context, at BoardAt, draft external.SectionDraft, issue string) (column string, err error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return "", err
	}
	draft.Policy, draft.Moves = external.Forward, external.BoardMoves{}
	if len(draft.Columns) > 0 {
		draft.Moves.Started = draft.Columns[0]
	}
	board, err := a.section(draft)
	if err != nil {
		return "", err
	}
	setup, err := external.BuildBoard(board, nil)
	if err != nil {
		return "", refusedBy(err)
	}
	err = l.withTracker(ctx, a, setup.HTTP.Address, func(to external.TrackerAt) (err error) {
		column, err = a.Try(ctx, to, setup, issue)
		return err
	})
	return column, err
}

// NumbersFit says why Reel would not know the issues of a place for those of a run, and which tasks it would take for
// work on an issue by a number that is none; "" where there is nothing to say.
// Where the connection of a folder begins the config, that names them.
func (l *Leader) NumbersFit(ctx context.Context, at BoardAt, short string) (string, error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return "", err
	}
	folder, err := l.boardFolder(ctx, at)
	if err != nil {
		return "", err
	}
	numbers := a.Numbers(short)
	if at.Folder != "" {
		sample, err := a.sample()
		if err != nil {
			return "", err
		}
		switch plan, err := l.Folder.Propose(ctx, folder, &attach.Tracker{Board: sample, Numbers: numbers}); {
		case err != nil:
			return "", err
		case plan.NoBoard != nil:
			return plan.NoBoard.Error(), nil
		case plan.Board.Pattern:
			return "", nil
		}
	}
	pattern, err := l.Engine.Tasks.IssuePattern(folder)
	if err != nil {
		return "", refusedBy(err)
	}
	line, place := "task.issue_pattern: "+numbers.Pattern, short
	if short == "" {
		// Unquoted, YAML reads a list there.
		line, place = "task.issue_pattern: '"+numbers.Pattern+"'", a.repository.Owner+"/"+a.repository.Name
	}
	var says string
	switch issue := numbers.Example; {
	case pattern.IsZero():
		says = "The project has no task.issue_pattern, so Reel knows no issue of a run and moves no card. Add this line to .ai/config.yaml: " + line
	case pattern.Of(issue) != issue:
		says = fmt.Sprintf("task.issue_pattern is %s, which %s does not fit, so no card of %s would move. Change that line of .ai/config.yaml, for example to %s",
			pattern, issue, place, line)
	}
	if short != "" {
		return says, nil
	}
	taken, err := l.numbered(folder, numbers.Pattern)
	if err != nil || len(taken) == 0 {
		return says, err
	}
	const most = 5
	more := ""
	if over := len(taken) - most; over > 0 {
		taken, more = taken[:most], fmt.Sprintf(" and %d more", over)
	}
	if says != "" {
		says += ". With it "
	}
	return says + "Reel takes these tasks for work on the issues their ids begin with: " + strings.Join(taken, ", ") + more, nil
}

// numbered are the tasks of the folder whose ids a pattern would read an issue from.
func (l *Leader) numbered(folder, pattern string) (ids []string, err error) {
	as, err := jigformat.ParseIssuePattern(pattern)
	if err != nil {
		return nil, err
	}
	tasks, err := l.Engine.Tasks.List(folder)
	if err != nil {
		return nil, refusedBy(err)
	}
	for _, t := range tasks {
		if as.Of(t.ID) != "" {
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
}

// BoardStart is what a setup begins with.
type BoardStart struct {
	// Stages are the external stages of the project's process, which may lead to columns too.
	Stages []string
	// Level is how far the section would go.
	Level reach.Level
	// Trackers are those there are for the repository of the folder.
	Trackers []external.TrackerWords
}

// StartBoard says what a setup begins with, or why no section could be sent from here now. It is asked before anything
// is made in a tracker. With an external.UnwrittenError the start is given too: the section can still be made, for the
// person to put into the file. A folder that is no project has no such way.
func (l *Leader) StartBoard(ctx context.Context, at BoardAt) (BoardStart, error) {
	if err := l.setsUp(); err != nil {
		return BoardStart{}, err
	}
	// The file takes the section of one tracker as it takes that of another.
	at.Kind = cmp.Or(at.Kind, l.BoardSetup[0].Words(forge.Repository{}).Kind)
	a, err := l.chosen(ctx, at)
	if err != nil {
		return BoardStart{}, err
	}
	var start BoardStart
	if at.Folder != "" {
		plan, err := l.sampled(ctx, a, sampleShort)
		if err != nil {
			return BoardStart{}, err
		}
		file, err := l.BoardSource.BoardFile(ctx, at.Folder, plan.Base)
		if err != nil {
			return BoardStart{}, err
		}
		start = BoardStart{Stages: file.Outside, Level: reach.PullRequest}
	} else {
		c, file, base := l.boardBase(ctx, at.Project)
		if base != nil {
			return BoardStart{}, base
		}
		sample, tried := a.sample()
		if tried == nil {
			_, _, tried = l.BoardSource.WithBoard(file, sample)
		}
		if start = (BoardStart{Stages: file.Outside, Level: c.to}); tried != nil {
			err = refusedBy(tried)
		}
	}
	for _, c := range l.BoardSetup {
		at.Kind = c.Words(forge.Repository{}).Kind
		// One that is for another forge, or for an origin nobody can read, is not offered.
		if a, err := l.chosen(ctx, at); err == nil {
			start.Trackers = append(start.Trackers, a.words)
		}
	}
	return start, err
}

// boardBase is the file a section would be added to, once the team's rules, the level and what is under way let one be
// sent.
func (l *Leader) boardBase(ctx context.Context, project string) (c changing, file external.BoardFile, err error) {
	if c, err = l.teamBase(ctx, project); err != nil {
		return c, file, err
	}
	// The cards follow the branch of the forge, which nothing was asked about at this level.
	if c.to == reach.Commit {
		if now, err := l.ReadBoard(ctx, project); err != nil {
			return c, file, fmt.Errorf("the cards move by the default branch of the forge, which cannot be had: %w", err)
		} else if now.Found {
			return c, file, errDescribed
		}
	}
	if c, err = l.ruledSet(ctx, c); err != nil {
		return c, file, err
	}
	var sent []nodes.FileChange
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { sent, err = tx.FileChanges(project, nodes.BoardText); return err }); err != nil {
		return c, file, err
	}
	if slices.ContainsFunc(sent, func(s nodes.FileChange) bool { return s.State.UnderWay() }) {
		return c, file, fmt.Errorf("%w: the text of the board that was sent is still under way: wait until it is merged or left open", nodes.ErrRefused)
	}
	file, err = l.BoardSource.BoardFile(ctx, c.project.Path, c.base)
	if errors.Is(err, process.ErrInvalid) {
		err = refusedBy(err)
	}
	c.before, c.had = file.Content, file.Had
	return c, file, err
}

// BoardPreview is what a press would send and allow.
type BoardPreview struct {
	Old, New string
	// Created says that there is no file yet.
	Created bool
	// Digest names what is shown, for SendBoard; Setup is the board as it is read back from New.
	Digest string
	Setup  external.Setup
	Level  reach.Level
}

// boardChange works out the change of the process file. What a person can put right is nodes.ErrRefused; where the
// section cannot be added to the file, that holds an external.UnwrittenError.
func (l *Leader) boardChange(ctx context.Context, at BoardAt, draft external.SectionDraft) (c changing, setup external.Setup, err error) {
	a, err := l.chosen(ctx, at)
	if err != nil {
		return c, setup, err
	}
	c, file, err := l.boardBase(ctx, at.Project)
	if err != nil {
		return c, setup, err
	}
	board, err := a.section(draft)
	if err != nil {
		return c, setup, err
	}
	if c.after, setup, err = l.BoardSource.WithBoard(file, board); err != nil {
		return c, setup, refusedBy(err)
	}
	return c, setup, nil
}

// PreviewBoard is what the choices of a person would send, or put into the connection of a folder. It changes nothing.
func (l *Leader) PreviewBoard(ctx context.Context, at BoardAt, draft external.SectionDraft) (BoardPreview, error) {
	if at.Folder != "" {
		with, err := l.ChosenTracker(ctx, at, draft, sampleShort)
		if err != nil {
			return BoardPreview{}, err
		}
		plan, err := l.withSection(ctx, at, with)
		if err != nil {
			return BoardPreview{}, err
		}
		return BoardPreview{Old: string(plan.Board.Old), New: string(plan.Board.New), Created: !plan.Board.Had, Setup: plan.Board.Setup, Level: reach.PullRequest}, nil
	}
	c, setup, err := l.boardChange(ctx, at, draft)
	if err != nil {
		return BoardPreview{}, err
	}
	return BoardPreview{Old: string(c.before), New: string(c.after), Created: !c.had, Digest: c.seen(), Setup: setup, Level: c.to}, nil
}

// SendBoard sends the section that was shown, and is the person's yes to it: cards move once the default branch holds
// that very text. nodes.ErrFileChanged says that the file or the choice is another than the one shown, and then nothing
// is recorded.
func (l *Leader) SendBoard(ctx context.Context, at BoardAt, draft external.SectionDraft, digest string) (nodes.FileChange, error) {
	var none nodes.FileChange
	project := at.Project
	// Before the default branch is read: a section merged from here on is not in what is read.
	since := l.Engine.Now()
	c, setup, err := l.boardChange(ctx, at, draft)
	if err != nil {
		return none, err
	}
	if c.seen() != digest {
		return none, fmt.Errorf("%w: %s", nodes.ErrFileChanged, process.ProjectPath)
	}
	id := uuid.NewV7().String()
	branch, err := c.team.Branch("board-" + id[len(id)-8:])
	if err != nil {
		return none, refusedBy(err)
	}
	out := nodes.FileChange{ID: id, Project: project, Kind: nodes.BoardText, Branch: branch, Base: c.base, BaseBranch: c.baseBranch, Level: c.to,
		Keys: append([]string{boardAt(setup)}, setup.Columns...), Created: !c.had, Text: string(c.after),
		At: since.UTC().Truncate(time.Second), State: nodes.ChangeSending}
	if out.Commit, err = l.Publisher.Build(ctx, c.project.Path, boardCommit(out, c.before)); err != nil {
		return none, err
	}
	// One press is both, though the page is closed between them.
	ctx = context.WithoutCancel(ctx)
	if err := l.Engine.RecordFileChange(ctx, out, nodes.Anew{Since: since}); err != nil {
		return none, err
	}
	return out, l.Engine.AllowBoardAnew(ctx, project, setup)
}

const boardTitle = "Move the cards of the team's board"

// boardText is the title and the body of the pull request, from what is recorded alone: Keys are where the board is and
// then the columns.
func boardText(c nodes.FileChange) (title, body string) {
	return boardTitle, "This adds the section board to " + process.ProjectPath + " and changes no other file.\n\n" + cardsOf(c.Keys[0], c.Keys[1:])
}

// boardAt is where a team finds its board: the page of it, or else the tracker.
func boardAt(s external.Setup) string { return cmp.Or(s.HTTP.Page, s.HTTP.Address) }

// cardsOf says in a pull request whose cards move. The names are the tracker's, and stand there as no more than names.
// The address was checked to hold nothing that would end the link.
func cardsOf(board string, columns []string) string {
	names := make([]string, len(columns))
	for i, name := range columns {
		names[i] = inCode(name)
	}
	return string(artifacts.Redact(fmt.Appendf(nil, "The cards are those of <%s>. The columns, in their order: %s.\n", board, strings.Join(names, ", "))))
}

func boardCommit(c nodes.FileChange, before []byte) nodes.Commit {
	return nodes.Commit{Parent: c.Base, Message: boardTitle + "\n", At: c.At,
		Files: []nodes.FileEdit{{Path: process.ProjectPath, Had: !c.Created, Before: before, After: []byte(c.Text)}}}
}

// unseenBoard is unseen for the section of the board.
func (l *Leader) unseenBoard(ctx context.Context, p nodes.Project, c nodes.FileChange, tip string) (reason string, later bool) {
	unread := func(err error) (string, bool) {
		l.log().Warn("the default branch cannot be read before a merge", "change", c.ID, "error", err)
		return "", true
	}
	const changed = process.ProjectPath + " has changed on the default branch since you saw it, so it was not merged"
	old, err := l.BoardSource.BoardFile(ctx, p.Path, c.Base)
	if err != nil {
		return unread(err)
	}
	now, err := l.BoardSource.BoardFile(ctx, p.Path, tip)
	switch {
	case errors.Is(err, process.ErrInvalid):
		return changed, false
	case err != nil:
		return unread(err)
	case now.Had && string(now.Content) == c.Text:
		return "", true
	case now.Had != old.Had || !bytes.Equal(now.Content, old.Content):
		return changed, false
	}
	return l.unruled(ctx, p, c, tip)
}

// PlaceEnd is how the making of a place stands after a request or a look: State is "" where none is asked for any more.
type PlaceEnd struct {
	nodes.TrackerPlace
	// Unnamed says that a place of that id and name is there, and the tracker does not say who made it: the person does.
	Unnamed bool
	// Why is what there is to say of it, "" for a place that is made.
	Why string
}

// PlaceWord is what a person says of a place that was asked for and is not known to be made.
type PlaceWord string

const (
	// PlaceLook asks the tracker once more. PlaceAbsent says that the place is not there, which the tracker is asked
	// about too.
	PlaceLook   PlaceWord = "look"
	PlaceAbsent PlaceWord = "absent"
	// PlaceMine and PlaceTheirs answer whether one that nobody is named as the maker of is the one asked for.
	PlaceMine   PlaceWord = "mine"
	PlaceTheirs PlaceWord = "theirs"
)

// placing holds the others back while a place is asked for or looked for, counts the work, and frees it from the page:
// what was pressed goes on to its end. A folder that is no project is held too, so that it is not connected, forgotten
// or added meanwhile. folder is the one the place is of.
func (l *Leader) placing(ctx context.Context, at BoardAt, named string) (_ context.Context, folder string, done func(), err error) {
	if err := l.setsUp(); err != nil {
		return ctx, "", nil, err
	}
	if folder, err = l.boardFolder(ctx, at); err != nil {
		return ctx, "", nil, err
	}
	release := func() {}
	if at.Folder != "" {
		if release, err = l.HoldFolder(folder); err != nil {
			return ctx, "", nil, err
		}
	}
	l.places.Lock()
	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkPlace, Project: at.Project, Folder: at.Folder, What: named})
	if err != nil {
		l.places.Unlock()
		release()
		return ctx, "", nil, err
	}
	return context.WithoutCancel(ctx), folder, func() { leave(); l.places.Unlock(); release() }, nil
}

func (l *Leader) placeOf(ctx context.Context, folder string) (place nodes.TrackerPlace, err error) {
	err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { place, err = nodes.PlaceOf(tx, folder); return err })
	return place, err
}

// CreatePlace makes a place for the cards by one request, once it is known that a section can be sent and that the
// short id, or the name where there is none, is free. It is recorded before it goes. An error says that nothing was
// asked for; how it ended else is in PlaceEnd and in the records.
func (l *Leader) CreatePlace(ctx context.Context, at BoardAt, address string, draft external.PlaceDraft) (end PlaceEnd, err error) {
	ctx, folder, done, err := l.placing(ctx, at, cmp.Or(draft.Short, draft.Name))
	if err != nil {
		return end, err
	}
	defer done()
	a, err := l.chosen(ctx, at)
	if err != nil {
		return end, err
	}
	if err := a.Check(draft); err != nil {
		return end, refusedBy(err)
	}
	if at.Folder != "" {
		_, err = l.sampled(ctx, a, draft.Short)
	} else {
		_, err = l.StartBoard(ctx, at)
	}
	if err != nil {
		return end, err
	}
	if was, err := l.placeOf(ctx, folder); err != nil {
		return end, err
	} else if was.State == nodes.PlaceAsked {
		return end, fmt.Errorf("%w: it is not known yet whether %s was made at %s: settle that first", nodes.ErrRefused, was.Named(), was.Address)
	}
	err = l.withTracker(ctx, a, address, func(to external.TrackerAt) error {
		as, err := a.Who(ctx, to)
		if err != nil {
			return err
		}
		asked := nodes.TrackerPlace{Kind: a.words.Kind, Owner: a.repository.Owner, Repository: a.repository.Name, Address: to.Address, Name: draft.Name, Short: draft.Short, Template: draft.Template,
			By: as.ID, Login: as.Login}
		if _, taken, err := a.Find(ctx, to, draft); err != nil {
			return err
		} else if taken {
			return fmt.Errorf("%w: %s is taken at %s: take that project from the list, or choose %s", nodes.ErrRefused, asked.Named(), to.Address, a.other())
		}
		draft.Leader = as.ID
		if err := l.Engine.AskPlace(ctx, folder, asked); err != nil {
			return err
		}
		place, err := l.placeOf(ctx, folder)
		if err != nil {
			return err
		}
		made, err := a.Create(ctx, to, draft)
		if err == nil {
			end, err = l.placeMade(ctx, folder, made, place, journal.Reel)
			return err
		}
		refusal := ""
		if e := (*external.TrackerError)(nil); errors.As(err, &e) {
			if !e.Left {
				end, err = l.placeGone(ctx, folder, place, e.Why, journal.Reel)
				return err
			}
			// A refusal the tracker gave itself. After any other answer the place may still come.
			if e.Status >= 400 && e.Status < 500 && e.Status != http.StatusRequestTimeout {
				refusal = e.Why
			}
		}
		end, err = l.lookForPlace(ctx, a, to, folder, place, PlaceLook, refusal)
		return err
	})
	return end, err
}

// SettlePlace is a person's word on the place that was asked for, named as the page showed it. The tracker and the
// owner are those it was asked of, whatever was chosen or whatever the origin is since.
func (l *Leader) SettlePlace(ctx context.Context, at BoardAt, named string, word PlaceWord) (end PlaceEnd, err error) {
	ctx, folder, done, err := l.placing(ctx, at, named)
	if err != nil {
		return end, err
	}
	defer done()
	place, err := l.placeOf(ctx, folder)
	if err != nil {
		return end, err
	}
	if place.State != nodes.PlaceAsked || place.Named() != named {
		return end, fmt.Errorf("%w: %s is not what is asked for any more; read the page again", nodes.ErrRefused, named)
	}
	a, err := l.of(at, place.Kind, forge.Repository{Owner: place.Owner, Name: place.Repository})
	if err != nil {
		return end, err
	}
	switch word {
	case PlaceTheirs:
		return l.placeGone(ctx, folder, place, named+" is another's, as you said. Take it from the list, or choose "+a.other(), journal.Person)
	case PlaceLook, PlaceAbsent, PlaceMine:
	default:
		return end, fmt.Errorf("%w: this is no answer about a project", nodes.ErrRefused)
	}
	err = l.withTracker(ctx, a, place.Address, func(to external.TrackerAt) (err error) {
		end, err = l.lookForPlace(ctx, a, to, folder, place, word, "")
		return err
	})
	return end, err
}

// lookForPlace asks the tracker once whether the place is there and whose it is. refusal is what the tracker refused to
// make it with. What cannot be told leaves the place asked for.
func (l *Leader) lookForPlace(ctx context.Context, a asking, to external.TrackerAt, folder string, place nodes.TrackerPlace, word PlaceWord, refusal string) (PlaceEnd, error) {
	by := journal.Person
	if word == PlaceLook {
		by = journal.Reel
	}
	found, there, err := a.Find(ctx, to, external.PlaceDraft{Name: place.Name, Short: place.Short, Leader: place.By})
	switch {
	case err != nil:
		return PlaceEnd{TrackerPlace: place, Why: err.Error()}, nil
	case !there && refusal != "":
		return l.placeGone(ctx, folder, place, refusal, by)
	case !there && word == PlaceAbsent:
		return l.placeGone(ctx, folder, place, place.Named()+" was not made: "+place.Address+" shows no such project. You can create it again", by)
	case !there:
		return PlaceEnd{TrackerPlace: place, Why: place.Address + " shows no project " + place.Named() + " now"}, nil
	case found.Name == place.Name && (found.By == place.By || found.By == "" && word == PlaceMine):
		return l.placeMade(ctx, folder, found, place, by)
	case found.Name == place.Name && found.By == "":
		return PlaceEnd{TrackerPlace: place, Unnamed: true, Why: place.Named() + " is there, but the tracker does not say who made it. Is it the one you asked for?"}, nil
	}
	return l.placeGone(ctx, folder, place, place.Named()+" is there now, but not as Reel asked for it. Take it from the list, or choose "+a.other(), by)
}

func (l *Leader) placeMade(ctx context.Context, folder string, found external.TrackerPlace, place nodes.TrackerPlace, by journal.Actor) (PlaceEnd, error) {
	if err := l.Engine.PlaceMade(ctx, folder, place, found.ID, found.Page, by); err != nil {
		return PlaceEnd{TrackerPlace: place}, err
	}
	made, err := l.placeOf(ctx, folder)
	return PlaceEnd{TrackerPlace: made}, err
}

func (l *Leader) placeGone(ctx context.Context, folder string, place nodes.TrackerPlace, why string, by journal.Actor) (PlaceEnd, error) {
	if err := l.Engine.DropPlace(ctx, folder, place, why, by); err != nil {
		return PlaceEnd{TrackerPlace: place}, err
	}
	return PlaceEnd{Why: why}, nil
}
