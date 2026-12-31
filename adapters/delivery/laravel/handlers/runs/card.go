package runs

import (
	"context"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Card is what Reel's records say of the card of the run's issue. The names of columns are the board's, and
// only the page shows them.
type Card struct {
	Issue string `json:"issue"`
	// Column is "" before the first reading. At is null then, and while it is not known since when it is there.
	Column string     `json:"column"`
	ByReel bool       `json:"byReel"`
	At     *time.Time `json:"at"`
	// Instead is the column an event led to while the card was let be, Left that the person let it be.
	Instead string `json:"instead"`
	Left    bool   `json:"left"`
	// Moving is where a move that has not ended leads, Order where the person said to move it; "" for none.
	Moving string   `json:"moving"`
	Order  string   `json:"order"`
	Ask    *CardAsk `json:"ask"`
	// Unclear says that the board answered and gave the card no place: Unread is the reason then, and not that of a silence.
	Unread  string     `json:"unread"`
	Since   *time.Time `json:"unreadAt"`
	Unclear bool       `json:"unclear"`
}

// CardAsk is a question about the card; Seq names it for the answer.
type CardAsk struct {
	Seq    int64  `json:"seq"`
	Why    string `json:"why"`
	Column string `json:"column"`
	To     string `json:"to"`
}

// loadCard leaves the card out where the person allowed no board, or the run has no issue.
func (l *loaded) loadCard(tx nodes.Tx, run nodes.Run) error {
	project, err := tx.Project(run.Project)
	if err != nil || project.BoardDigest == "" || run.Issue == "" {
		return err
	}
	card, _, err := nodes.CardOfRun(tx, project, run)
	if err != nil {
		return err
	}
	l.Card = CardOf(run.Issue, card)
	return nil
}

// CardOf is the card of an issue as a page shows it.
func CardOf(issue string, card external.Card) *Card {
	// What is asked, ordered or under way holds where the card was read last, which may be another column than
	// the one it was put in.
	for _, open := range []*external.Asked{card.Ask, card.Order, card.Moving} {
		if open != nil && open.Column != card.Column {
			card.Column, card.ByReel, card.At = open.Column, false, time.Time{}
		}
	}
	out := &Card{Issue: issue, Column: card.Column, ByReel: card.ByReel, Instead: card.Instead, Left: card.Left, Unread: card.Unread, Unclear: card.Unclear}
	if !card.At.IsZero() {
		out.At = &card.At
	}
	if card.Unread != "" {
		out.Since = &card.UnreadAt
	}
	if card.Moving != nil {
		out.Moving = card.Moving.To
	}
	if card.Order != nil {
		out.Order = card.Order.To
	}
	if a := card.Ask; a != nil {
		out.Ask = &CardAsk{Seq: a.Seq, Why: a.Why, Column: a.Column, To: a.To}
	}
	return out
}

type cardForm struct {
	// Ask is the question the page showed.
	Ask   int64 `json:"ask"`
	Leave bool  `json:"leave"`
}

// AnswerCard is the person's word on the card: to move it where the question said, or to leave it.
func (h *Handler) AnswerCard(r *web.Request) *web.Response {
	form, err := r.Bind[cardForm]()
	if err != nil {
		return web.Fail(err)
	}
	return h.act(r, nil, "", func(ctx context.Context, run string) error {
		return h.Engine.AnswerCard(ctx, run, form.Ask, form.Leave)
	})
}
