package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// The cards of a team's board follow the runs of their issues. A card is read before it is moved and once
// more after, and no move is made twice: what became of one that was cut off only a reading says, and where
// that is not enough a person is asked. All of it stands on a loop of its own, one project at a time, so a
// board that hangs holds itself alone.

const (
	// boardTime bounds one conversation with the board of a project, for all its cards that are due.
	boardTime = 3 * time.Minute
	// boardMoves is how many moves may follow one reading: events may come while a card is moved.
	boardMoves = 3
)

// BoardSource reads what a commit says of the project's board, and writes a section for it.
type BoardSource interface {
	// Board is the board at a commit, false when the commit describes none. What cannot be taken wraps
	// external.ErrBoard.
	Board(ctx context.Context, root, commit string) (external.Setup, bool, error)
	// BoardFile is the file the section stands in, at a commit. One that stops the runs is process.ErrInvalid.
	BoardFile(ctx context.Context, root, commit string) (external.BoardFile, error)
	// WithBoard is that file with the section at its end, and the board as Board would read it there. Nothing else of
	// the file changes: where that cannot be, the error is an external.UnwrittenError. It writes no file.
	WithBoard(file external.BoardFile, board external.DeclaredBoard) (after []byte, setup external.Setup, err error)
}

// ProjectBoard is what a project's default branch says of its board.
type ProjectBoard struct {
	// Commit is where it was read.
	Commit string
	// Found says that a board is described; Problem why it cannot be taken, with what to put right.
	Found   bool
	Problem string
	Setup   external.Setup
}

func (l *Leader) boardOf(ctx context.Context, p nodes.Project) (ProjectBoard, error) {
	tip, err := l.Bases.Fresh(ctx, p.Path, p.Account)
	if err != nil {
		return ProjectBoard{}, err
	}
	setup, found, err := l.BoardSource.Board(ctx, p.Path, tip)
	if errors.Is(err, external.ErrBoard) {
		return ProjectBoard{Commit: tip, Found: true, Problem: err.Error()}, nil
	}
	setup.Account = p.Account
	if err == nil && found && setup.HTTP != nil && l.Tracker != nil {
		if why := l.Tracker.Takes(setup); why != nil {
			return ProjectBoard{Commit: tip, Found: true, Problem: why.Error(), Setup: setup}, nil
		}
	}
	return ProjectBoard{Commit: tip, Found: found, Setup: setup}, err
}

// ReadBoard reads the board from the default branch as the forge has it now.
func (l *Leader) ReadBoard(ctx context.Context, project string) (ProjectBoard, error) {
	if l.BoardSource == nil || l.Bases == nil {
		return ProjectBoard{}, fmt.Errorf("%w: this Reel moves no cards", nodes.ErrRefused)
	}
	var p nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		p, err = tx.Project(project)
		return err
	}); err != nil {
		return ProjectBoard{}, err
	}
	return l.boardOf(ctx, p)
}

// AllowBoard is a person's yes to the board the digest names, which the default branch has to describe
// still: a page that was left open shows another text.
func (l *Leader) AllowBoard(ctx context.Context, project, digest string) error {
	now, err := l.ReadBoard(ctx, project)
	if err != nil {
		return err
	}
	if !now.Found || now.Problem != "" || now.Setup.Digest != digest {
		return fmt.Errorf("%w: the board has changed since it was shown, so nothing was allowed; read it again", nodes.ErrRefused)
	}
	if now.Setup.HTTP != nil && l.Tracker == nil {
		return errNoTrackers
	}
	return l.Engine.AllowBoard(ctx, project, now.Setup)
}

// boardTurns is what the loop keeps of a project between two looks. It is kept in memory alone: after a
// restart each card that is not over is read once more.
type boardTurns struct {
	// other is the yes that the default branch had another text for, and again when it is asked anew.
	other string
	again time.Time
	// next is when a card is due, and seen its last event then.
	next map[string]time.Time
	seen map[string]int64
	// idle are the cards that nothing leads, once the failures before that are forgotten.
	idle map[string]bool
}

// opener is the port that reaches the board of a project, nil when this Reel has none for it. overHTTP says that the
// board the person allowed has an address.
func (l *Leader) opener(p nodes.Project) (port external.Board, overHTTP bool) {
	// The look itself says that the record cannot be read.
	if board, err := nodes.BoardOf(p); err == nil && board.Address != "" {
		return l.Tracker, true
	}
	return l.Board, false
}

func (l *Leader) movingCards(ctx context.Context) {
	ticker := time.NewTicker(orElse(l.WatchPoll, 30*time.Second))
	defer ticker.Stop()
	turns, swept := map[string]*boardTurns{}, false
	for ctx.Err() == nil {
		// A new token may do what the one before could not.
		if l.newTracker.Swap(false) {
			for _, t := range turns {
				clear(t.next)
			}
		}
		var stuck error
		if !swept && l.Board != nil {
			if stuck = l.Board.Sweep(ctx); stuck != nil && ctx.Err() == nil {
				l.log().Warn("what an earlier Reel left of a board's server may still run", "error", stuck)
			}
		}
		swept = l.lookAtBoards(ctx, turns, stuck) && stuck == nil
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// lookAtBoards reads the cards that are due, one project after another. It reports false when a server may
// still run. While stuck says that an earlier one does, none is started and no card is read, but over HTTP.
func (l *Leader) lookAtBoards(ctx context.Context, turns map[string]*boardTurns, stuck error) (ended bool) {
	var projects []nodes.Project
	if err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
		projects, err = tx.Projects()
		return err
	}); err != nil {
		if ctx.Err() == nil {
			l.log().Error("the projects cannot be read", "error", err)
		}
		return true
	}
	var closed []string
	for _, p := range projects {
		closed = append(closed, p.Path)
	}
	ended = true
	for _, p := range projects {
		if ctx.Err() != nil || p.BoardDigest == "" || p.Tampered != "" || p.Trust.Allows() != nil {
			continue
		}
		port, overHTTP := l.opener(p)
		if port == nil || !ended && !overHTTP {
			continue
		}
		if turns[p.ID] == nil {
			turns[p.ID] = &boardTurns{next: map[string]time.Time{}, seen: map[string]int64{}, idle: map[string]bool{}}
		}
		var why error
		if !overHTTP {
			why = stuck
		}
		if !l.lookAtBoard(ctx, port, p, closed, turns[p.ID], why) {
			ended = false
		}
	}
	return ended
}

// lookAtBoard reads the cards of one project that are due.
func (l *Leader) lookAtBoard(ctx context.Context, port external.Board, p nodes.Project, closed []string, turns *boardTurns, stuck error) (ended bool) {
	now := l.Engine.Now()
	log := l.log().With("project", p.ID)
	if turns.other == p.BoardDigest && now.Before(turns.again) {
		return true
	}
	files, err := l.Engine.BoardFiles(ctx, p)
	var cards []nodes.IssueCard
	if err == nil {
		err = l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) {
			cards, err = nodes.BoardCards(tx, p, files)
			return err
		})
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Error("where the cards are to go cannot be read", "error", err)
		}
		return true
	}
	due := slices.DeleteFunc(cards, func(c nodes.IssueCard) bool {
		// Without anything that leads the card, a reading says nothing but that the board is there again.
		if c.Over || c.Want.Column == "" && c.Card.Order == nil && c.Card.Moving == nil && c.Card.Unread == "" {
			// The time in which nobody read it is no silence of the board.
			if !turns.idle[c.Issue] {
				if err := l.Engine.Heard(ctx, cardSilence(p, c.Issue)); err == nil {
					turns.idle[c.Issue] = true
				} else if ctx.Err() == nil {
					log.Error("whether a card is read could not be written", "error", err)
				}
			}
			return true
		}
		delete(turns.idle, c.Issue)
		return c.Last <= turns.seen[c.Issue] && now.Before(turns.next[c.Issue])
	})
	if len(due) == 0 {
		return true
	}
	board, unread := l.boardOf(ctx, p)
	setup := board.Setup
	if unread != nil {
		// By its digest alone the records take the words that nobody can read it.
		setup = external.Setup{Digest: p.BoardDigest}
	}
	look := func(issue string) nodes.CardLook {
		return nodes.CardLook{Project: p.ID, Issue: issue, Setup: setup, Files: files}
	}
	// took ends the turn of a card, and says after a day of failures that it is not read: at once where the board answered
	// and only a person can put right what it said.
	took := func(c nodes.IssueCard, err error) {
		if ctx.Err() != nil {
			return
		}
		turns.seen[c.Issue], turns.next[c.Issue] = c.Last, now.Add(watched{shipped: c.LastAt}.every(now))
		if err == nil {
			return
		}
		log.Debug("a card cannot be read", "error", err)
		live, why := context.WithoutCancel(ctx), string(artifacts.Redact([]byte(err.Error())))
		if place := (external.Unclear{}); errors.As(err, &place) {
			if err = l.Engine.Heard(live, cardSilence(p, c.Issue)); err == nil {
				err = l.Engine.CardUnclear(live, look(c.Issue), why, place.Board)
			}
		} else {
			var long bool
			if long, err = l.Engine.Silent(live, cardSilence(p, c.Issue), readPatience); long {
				err = l.Engine.CardUnread(live, look(c.Issue), why)
			}
		}
		if err != nil && !errors.Is(err, nodes.ErrRefused) {
			log.Error("whether a card is read could not be written", "error", err)
		}
	}
	fail := func(err error) bool {
		for _, c := range due {
			took(c, err)
		}
		return true
	}
	if unread != nil {
		return fail(unread)
	}
	if board.Problem != "" && setup.Digest == p.BoardDigest {
		// The text the person allowed, which this Reel does not follow: they are told as of a board that is silent.
		return fail(errors.New(board.Problem))
	}
	if board.Problem != "" || setup.Digest != p.BoardDigest {
		turns.other, turns.again = p.BoardDigest, now.Add(watchSoonest)
		return true
	}
	if stuck != nil {
		return fail(stuck)
	}

	leave, err := l.Engine.Enter(ctx, nodes.Work{Kind: nodes.WorkBoard, Project: p.ID})
	if err != nil {
		return true
	}
	defer leave()
	allowed := func() bool {
		err := l.Engine.Store.Read(ctx, func(tx nodes.Tx) (err error) { p, err = tx.Project(p.ID); return err })
		return err == nil && p.BoardDigest == setup.Digest && p.Tampered == "" && p.Trust.Allows() == nil
	}
	// The branch was asked meanwhile, and other projects before.
	if !allowed() {
		return true
	}
	limit, cancel := context.WithTimeout(ctx, boardTime)
	defer cancel()
	talk, err := port.Open(limit, setup, closed)
	if err != nil {
		// It may not have been able to end what it began.
		return fail(err) && port.Sweep(context.WithoutCancel(ctx)) == nil
	}
	// Those that waited longest come first, so that each has its turn when the time is too short for all.
	slices.SortStableFunc(due, func(a, b nodes.IssueCard) int { return turns.next[a.Issue].Compare(turns.next[b.Issue]) })
	read, last := false, error(nil)
	for _, c := range due {
		late := limit.Err() != nil
		// A board that answered is not silent: the cards the time was too short for are due still.
		if !allowed() || read && late {
			break
		}
		// One that did not is silent for them too.
		if late && last != nil {
			took(c, last)
			continue
		}
		err := l.followCard(limit, talk, p, look(c.Issue))
		if errors.Is(err, nodes.ErrRefused) {
			// The yes was taken back meanwhile.
			break
		}
		took(c, err)
		read, last = read || err == nil || unclear(err), err
	}
	if err := talk.Close(context.WithoutCancel(ctx)); err != nil {
		log.Warn("the board's server may still run", "error", err)
		return false
	}
	return true
}

// unclear says that the board answered and gave the card no one place.
func unclear(err error) bool { return errors.As(err, new(external.Unclear)) }

// cardSilence names the count of the failures to read a card. Another yes begins another.
func cardSilence(p nodes.Project, issue string) string {
	return fmt.Sprintf("card %s %d %s", p.ID, p.BoardSince, issue)
}

// followCard reads one card and moves it where the records say, reading it again after each move. Its error
// is that of a reading, or of the records.
func (l *Leader) followCard(ctx context.Context, board external.Cards, p nodes.Project, look nodes.CardLook) (err error) {
	live := context.WithoutCancel(ctx)
	if look.Column, err = board.Column(ctx, look.Issue); err != nil {
		return err
	}
	// The board answered, whatever comes of a move.
	if err := l.Engine.Heard(live, cardSilence(p, look.Issue)); err != nil {
		return err
	}
	// After the last of them the next look says where the card came to.
	for moves := 0; moves < boardMoves && ctx.Err() == nil; moves++ {
		// A task of the issue may have begun while the server answered.
		if look.Files, err = l.Engine.BoardFiles(ctx, p); err != nil {
			return err
		}
		to, err := l.Engine.CardRead(live, look)
		if err != nil || to == "" {
			return err
		}
		if err := board.Move(ctx, look.Issue, to); err != nil {
			l.log().Warn("a card may not have been moved", "project", look.Project, "issue", look.Issue, "error", err)
		}
		// Whatever came back, only a reading says whether it went.
		if look.Column, err = board.Column(ctx, look.Issue); err != nil {
			return err
		}
		look.Moved = true
	}
	return ctx.Err()
}
