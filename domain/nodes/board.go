package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

// The events of a project whose board a person allowed Reel to move cards on. The reason of the first is
// the digest of what they saw.
const (
	BoardAllowed = "board.allowed"
	BoardOff     = "board.off"
)

// keptForm is the form in which the records hold the board a person allowed and a reading of the reviews. Its number
// stands beside the rest, so that a Reel from before it reads them as its own. What names no form is of the first.
type keptForm struct {
	Schema int `json:"schema"`
}

var thisForm = keptForm{Schema: 1}

func (f keptForm) known() error {
	if f.Schema > thisForm.Schema {
		return errors.New("a newer Reel kept it")
	}
	return nil
}

type keptBoard struct {
	keptForm
	external.Leads
}

func refusedBoard(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// AllowBoard records that the person lets Reel move cards as this board says. After the first yes only what
// happens later moves one; a yes to a changed text leaves that beginning as it is.
func (e *Engine) AllowBoard(ctx context.Context, project string, board external.Setup) error {
	return e.allowBoard(ctx, project, board, false)
}

// AllowBoardAnew is the yes to a text that was sent and is not on the default branch yet. An earlier yes ends with it,
// and only what happens later moves a card.
func (e *Engine) AllowBoardAnew(ctx context.Context, project string, board external.Setup) error {
	return e.allowBoard(ctx, project, board, true)
}

func (e *Engine) allowBoard(ctx context.Context, project string, board external.Setup, anew bool) error {
	if board.Digest == "" {
		return refusedBoard("there is nothing to allow")
	}
	leads, err := json.Marshal(keptBoard{thisForm, board.Leads()})
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.BoardDigest == board.Digest && !anew {
			return err
		}
		if err := c.event(journal.Scope{Project: project}, BoardAllowed, board.Digest); err != nil {
			return err
		}
		if p.BoardDigest == "" || anew {
			if p.BoardSince, err = c.LastEvent(); err != nil {
				return err
			}
		}
		p.BoardDigest, p.BoardLeads = board.Digest, string(leads)
		return c.UpdateProject(p)
	})
}

// BoardAllowedAt is when the person last allowed the project's board, zero when never.
func (e *Engine) BoardAllowedAt(ctx context.Context, project string) (time.Time, error) {
	return e.lastOf(ctx, project, BoardAllowed)
}

// TurnBoardOff takes the allowance back.
func (e *Engine) TurnBoardOff(ctx context.Context, project string) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		p, err := c.Project(project)
		if err != nil || p.BoardDigest == "" {
			return err
		}
		p.BoardDigest, p.BoardSince, p.BoardLeads = "", 0, ""
		if err := c.UpdateProject(p); err != nil {
			return err
		}
		return c.event(journal.Scope{Project: project}, BoardOff, "")
	})
}

// BoardFiles is what the task folders of a project say.
type BoardFiles struct {
	// Open are the tasks that are not closed, each with the issue it carries, "" for none.
	Open map[string]string
}

// closedTask are the statuses of a task on which nobody works any more.
var closedTask = []string{"consolidated", "abandoned", "archived"}

// BoardFiles reads the task folders of a project. One that a run was made from and that cannot be read counts
// as open: a card is not taken on past a task nobody can tell of.
func (e *Engine) BoardFiles(ctx context.Context, p Project) (BoardFiles, error) {
	out := BoardFiles{Open: map[string]string{}}
	tasks, err := e.Tasks.List(p.Path)
	if err != nil {
		return out, err
	}
	listed := map[string]bool{}
	for _, t := range tasks {
		if listed[t.ID] = true; !slices.Contains(closedTask, t.Status) {
			out.Open[t.ID] = issueOf(t.ID, t.Issue)
		}
	}
	var runs []Run
	if err := e.Store.Read(ctx, func(tx Tx) (err error) {
		runs, err = tx.Runs(RunFilter{Project: p.ID})
		return err
	}); err != nil {
		return out, err
	}
	for _, r := range runs {
		if r.Issue == "" || listed[r.Task] {
			continue
		}
		listed[r.Task] = true
		if _, err := e.Tasks.Read(p.Path, r.Task); !errors.Is(err, ErrNotFound) {
			out.Open[r.Task] = r.Issue
		}
	}
	return out, nil
}

// IssueCard is the card of an issue of a project, and where it is to go.
type IssueCard struct {
	Issue string
	// Run is the newest run of the issue. What happens to the card is recorded under it.
	Run  Run
	Card external.Card
	Want external.Want
	// Last numbers the newest event that may lead the card anywhere, a person's answer too, and LastAt is
	// when it was written.
	Last   int64
	LastAt time.Time
	// Over says that nothing is left to lead the card further.
	Over bool
}

var cardEvents = []string{"run.started", PullOpened, PullMerged, external.Waiting, external.Ended, external.CardEvents}

// BoardOf is the board of a project as the person allowed it, empty for none.
func BoardOf(p Project) (external.Leads, error) {
	var kept keptBoard
	if p.BoardLeads != "" {
		err := json.Unmarshal([]byte(p.BoardLeads), &kept)
		if err == nil {
			err = kept.known()
		}
		if err != nil {
			return external.Leads{}, fmt.Errorf("the board a person allowed cannot be read: %w", err)
		}
	}
	return kept.Leads, nil
}

// BoardCards are the cards of the issues that the runs of a project carry, in the order the issues first
// came, and where each belongs by the board the person allowed.
func BoardCards(tx Tx, p Project, files BoardFiles) ([]IssueCard, error) {
	board, err := BoardOf(p)
	if err != nil {
		return nil, err
	}
	runs, err := tx.Runs(RunFilter{Project: p.ID})
	if err != nil {
		return nil, err
	}
	of := map[string][]Run{}
	var issues []string
	for _, r := range runs {
		if r.Issue == "" {
			continue
		}
		if _, known := of[r.Issue]; !known {
			issues = append(issues, r.Issue)
		}
		of[r.Issue] = append(of[r.Issue], r)
	}
	if len(issues) == 0 {
		return nil, nil
	}
	all, err := tx.RunEvents(EventFilter{Every: true, Types: cardEvents})
	if err != nil {
		return nil, err
	}
	by := map[string][]journal.Event{}
	for _, e := range all {
		by[e.Run] = append(by[e.Run], e)
	}
	// The run of each task that says where its work stands.
	tasks, counted := map[string][]Run{}, map[string]Run{}
	for _, r := range runs {
		tasks[r.Task] = append(tasks[r.Task], r)
	}
	for task, list := range tasks {
		if counted[task], err = LastCounted(tx, list); err != nil {
			return nil, err
		}
	}
	var out []IssueCard
	for _, issue := range issues {
		one, err := issueCard(p, board, files, issue, of[issue], counted, by)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, nil
}

// issueCard is the card of one issue. runs are those that carry it, oldest first, by are the events of each.
func issueCard(p Project, board external.Leads, files BoardFiles, issue string, runs []Run, counted map[string]Run, by map[string][]journal.Event) (IssueCard, error) {
	out := IssueCard{Issue: issue, Run: runs[len(runs)-1]}
	var events []journal.Event
	tasks := map[string][]Run{}
	for _, r := range runs {
		events = append(events, by[r.ID]...)
		tasks[r.Task] = append(tasks[r.Task], r)
	}
	slices.SortFunc(events, bySeq)
	for _, e := range events {
		if !strings.HasPrefix(e.Type, external.CardEvents) || e.Type == external.CardAnswered {
			out.Last, out.LastAt = e.Seq, e.RecordedAt
		}
	}
	var err error
	if out.Card, err = external.CardOf(events, p.BoardSince); err != nil {
		return out, err
	}
	// left: a task is still to be merged or closed. ahead: a stage outside that has a column is not over.
	// held: where one of the tasks is, nobody told since the yes.
	var left, ahead, held, merges bool
	for id, carries := range files.Open {
		left = left || carries == issue && tasks[id] == nil
	}
	first := len(board.Columns)
	for id, of := range tasks {
		t := partOf(board.Moves, p.BoardSince, of, counted[id], by)
		if !t.merged {
			if _, open := files.Open[id]; !open {
				continue
			}
			left = true
		}
		ahead, held = ahead || t.ahead, held || t.held
		at := slices.Index(board.Columns, t.want.Column)
		if at < 0 || at > first {
			continue
		}
		if at < first {
			first, merges, out.Want = at, false, external.Want{Column: t.want.Column}
		}
		merges, out.Want.Event = merges || t.byMerge, max(out.Want.Event, t.want.Event)
	}
	if held || merges && left {
		out.Want = external.Want{}
	}
	c := out.Card
	// Words that the board is silent stand until a reading takes them back.
	out.Over = !left && !ahead && !held && c.Ask == nil && c.Order == nil && c.Moving == nil && c.Unread == "" && (out.Want.Column == "" || c.Done(out.Want))
	return out, nil
}

func bySeq(a, b journal.Event) int { return int(a.Seq - b.Seq) }

// part is what one task has to say of where the card of its issue goes.
type part struct {
	want external.Want
	// byMerge says that the merge leads there.
	byMerge             bool
	merged, ahead, held bool
}

// partOf reads it off the runs of a task: a stage outside that waits, then the merge once no such stage is
// to come, then the newest of the rest. Only what happened after since counts.
func partOf(moves external.BoardMoves, since int64, runs []Run, newest Run, by map[string][]journal.Event) (p part) {
	var events []journal.Event
	for _, r := range runs {
		events = append(events, by[r.ID]...)
		// What came after the run that counts sent nothing, and moved the work nowhere.
		if r.ID == newest.ID {
			break
		}
	}
	slices.SortFunc(events, bySeq)
	merge := int64(0)
	var last external.Want
	for _, e := range events {
		column := ""
		switch e.Type {
		case "run.started":
			column, merge = moves.Started, 0
		case PullOpened:
			column = moves.Opened
		case PullMerged:
			merge = e.Seq
		case external.Waiting:
			column = moves.Stages[e.Reason].Waiting
		case external.Ended:
			column = moves.Stages[e.Reason].Ended
		}
		if column != "" && e.Seq > since {
			last = external.Want{Column: column, Event: e.Seq}
		}
	}
	p.merged = merge > 0
	waits := external.Waits(newest.Route.External, by[newest.ID])
	// A stage that has not begun is to come while the run goes on or an earlier one waits.
	coming := !newest.Status.Finished() || slices.ContainsFunc(waits, external.Wait.Open)
	var open *external.Wait
	for i, w := range waits {
		if m := moves.Stages[w.Name]; m == (external.StageMoves{}) || !w.Open() && (w.Seq != 0 || !coming) {
			continue
		} else if p.ahead = true; w.Open() && m.Waiting != "" {
			open = &waits[i]
		}
	}
	switch {
	case open != nil && open.Seq > since:
		p.want = external.Want{Column: moves.Stages[open.Name].Waiting, Event: open.Seq}
	case open != nil:
		p.held = true
	case merge > since && !p.ahead && moves.Merged != "":
		p.want, p.byMerge = external.Want{Column: moves.Merged, Event: merge}, true
	case last.Column != "":
		p.want = last
	default:
		p.held = !p.merged || p.ahead
	}
	return p
}

// CardLook is one look at a card.
type CardLook struct {
	Project, Issue string
	// Setup is the board as the project describes it now.
	Setup external.Setup
	Files BoardFiles
	// Column is where the card was read, by its name there. Moved says that this reading follows a move,
	// in the same conversation.
	Column string
	Moved  bool
}

// theCard is the card a look is at, false when no run of the project carries its issue. It refuses a board
// the person did not allow as it is now.
func (c *change) theCard(look CardLook) (IssueCard, bool, error) {
	p, err := c.Project(look.Project)
	if err != nil {
		return IssueCard{}, false, err
	}
	if p.BoardDigest == "" || p.BoardDigest != look.Setup.Digest {
		return IssueCard{}, false, refusedBoard("moving cards as the project says now is not allowed: look at it in the settings")
	}
	cards, err := BoardCards(c, p, look.Files)
	at := slices.IndexFunc(cards, func(card IssueCard) bool { return card.Issue == look.Issue })
	if err != nil || at < 0 {
		return IssueCard{}, false, err
	}
	return cards[at], true, nil
}

func (c *change) cardEvent(card IssueCard, kind string, record external.CardRecord) error {
	record.Issue = card.Issue
	reason, err := record.Reason()
	if err != nil {
		return err
	}
	return c.event(runScope(&card.Run), kind, reason)
}

// CardRead records where a card was read and what follows. The column it gives is the one the card is to be
// moved to now, "" for none: that move is recorded already, and the caller makes it once.
func (e *Engine) CardRead(ctx context.Context, look CardLook) (to string, err error) {
	err = e.write(ctx, journal.Reel, func(c *change) error {
		to = ""
		// A reading says a few things at the most: that the board answers, that a move landed, where the
		// card is, and what is to be done.
		for range 8 {
			card, found, err := c.theCard(look)
			if err != nil || !found {
				return err
			}
			if m := card.Card.Moving; look.Moved && m != nil && look.Setup.Named(look.Column) == m.Column {
				return c.cardEvent(card, external.CardFailed, m.Failed())
			}
			d := external.Decide(look.Setup, card.Card, look.Column, card.Want)
			if d.Event == "" {
				return nil
			}
			if err := c.cardEvent(card, d.Event, d.Record); err != nil {
				return err
			}
			if d.Event == external.CardMoving {
				to = d.Record.To
			}
			if !d.Again {
				return nil
			}
		}
		return errors.New("nodes: the records of a card do not come to an end")
	})
	return to, err
}

// CardUnread records why the board was not read for long, once until it is or the reason is another.
func (e *Engine) CardUnread(ctx context.Context, look CardLook, why string) error {
	return e.unread(ctx, look, external.CardRecord{Why: why})
}

// CardUnclear records in the same way that the board answered and gave the card no place, board that this is so for every
// card of it.
func (e *Engine) CardUnclear(ctx context.Context, look CardLook, why string, board bool) error {
	return e.unread(ctx, look, external.CardRecord{Why: why, Unclear: true, Board: board})
}

func (e *Engine) unread(ctx context.Context, look CardLook, r external.CardRecord) error {
	return e.write(ctx, journal.Reel, func(c *change) error {
		card, found, err := c.theCard(look)
		// What is wrong with this card alone is not the same as what was so for the whole board: that may have been told
		// of another card.
		r.Same = found && card.Card.Unread != "" && card.Card.Unclear == r.Unclear && (r.Board || !card.Card.Board)
		if err != nil || !found || r.Same && external.SameWhy(card.Card.Unread, r.Why) {
			return err
		}
		return c.cardEvent(card, external.CardUnread, r)
	})
}

// AnswerCard is a person's answer to the question about the card of a run's issue: it stays where it is, or
// goes where the question says once the board is read again. seq numbers the question, so that an old page
// answers no later one.
func (e *Engine) AnswerCard(ctx context.Context, run string, seq int64, leave bool) error {
	return e.write(ctx, journal.Person, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		p, err := c.Project(r.Project)
		if err != nil {
			return err
		}
		if p.BoardDigest == "" {
			return refusedBoard("moving cards is turned off for this project")
		}
		card, newest, err := CardOfRun(c, p, r)
		if err != nil {
			return err
		}
		if card.Ask == nil || card.Ask.Seq != seq {
			return refusedBoard("that question about the card is over")
		}
		return c.cardEvent(IssueCard{Issue: r.Issue, Run: newest}, external.CardAnswered, card.Ask.Answer(leave))
	})
}

// AskedCard is an open question about the card of an issue, and the newest run that carries it.
type AskedCard struct {
	Run Run
	Ask external.Asked
}

// AskedCards are the open questions about the cards of a project.
func AskedCards(tx Tx, p Project) (out []AskedCard, err error) {
	if p.BoardDigest == "" {
		return nil, nil
	}
	all, err := tx.RunEvents(EventFilter{Every: true, Types: []string{external.CardEvents}})
	if err != nil || len(all) == 0 {
		return nil, err
	}
	runs, err := tx.Runs(RunFilter{Project: p.ID})
	if err != nil {
		return nil, err
	}
	of, newest, events := map[string]string{}, map[string]Run{}, map[string][]journal.Event{}
	for _, r := range runs {
		of[r.ID], newest[r.Issue] = r.Issue, r
	}
	for _, e := range all {
		if issue := of[e.Run]; issue != "" {
			events[issue] = append(events[issue], e)
		}
	}
	for _, issue := range slices.Sorted(maps.Keys(events)) {
		card, err := external.CardOf(events[issue], p.BoardSince)
		if err != nil {
			return nil, err
		}
		if card.Ask != nil {
			out = append(out, AskedCard{Run: newest[issue], Ask: *card.Ask})
		}
	}
	return out, nil
}

// CardOfRun is what the records say of the card of a run's issue, and the newest run of that issue.
func CardOfRun(tx Tx, p Project, r Run) (card external.Card, newest Run, err error) {
	runs, err := tx.Runs(RunFilter{Project: p.ID})
	if err != nil || r.Issue == "" {
		return card, r, err
	}
	var events []journal.Event
	for _, one := range runs {
		if one.Issue != r.Issue {
			continue
		}
		list, err := tx.RunEvents(EventFilter{Run: one.ID, Types: []string{external.CardEvents}})
		if err != nil {
			return card, r, err
		}
		newest, events = one, append(events, list...)
	}
	slices.SortFunc(events, bySeq)
	card, err = external.CardOf(events, p.BoardSince)
	return card, newest, err
}
