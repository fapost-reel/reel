package runs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
)

// The card of a task's issue: kept with the form's reading, bound to the task, and compared with a
// new reading when a person asks. It holds other people's text, which is never logged.

const (
	notKept    = "What it said when this task was created was not kept, so Reel cannot tell whether it has changed."
	unreadCard = "What was read when this task was created cannot be read: its file was changed or removed outside Reel. So Reel cannot tell whether it has changed."
)

// keepCard keeps what was read of an issue, and gives its name, or why it is not kept.
func (h *Handler) keepCard(r *web.Request, issue tracker.Issue) (digest, lost string) {
	content := tracker.CardOf(issue, h.Now()).Encode()
	if kinds := artifacts.FindSecrets(content); len(kinds) > 0 {
		return "", fmt.Sprintf("What was read was not kept, since it holds what looks like a secret (%s). Reel will not be able to tell later whether the issue has changed.", strings.Join(kinds, ", "))
	}
	digest, err := h.Content.Put(r.Context(), content)
	if err != nil {
		h.Log.Warn("what was read of an issue cannot be kept", "issue", issue.Number, "error", err)
		return "", "What was read could not be kept, so Reel will not be able to tell later whether the issue has changed."
	}
	return digest, ""
}

// card reads a kept card by its name, which the page sends.
func (h *Handler) card(ctx context.Context, digest string) (tracker.Card, error) {
	if !artifacts.IsDigest(digest) {
		return tracker.Card{}, tracker.ErrNoCard
	}
	content, err := h.Content.Get(ctx, digest)
	if err != nil {
		return tracker.Card{}, err
	}
	return tracker.ParseCard(content)
}

// boundCard is the card a form names when it is that of the issue in the new task's id. One that
// cannot be bound refuses no task: the run's page says that nothing was kept.
func (h *Handler) boundCard(ctx context.Context, project, digest, task string) *tracker.Card {
	warn := func(why string, err error) *tracker.Card {
		h.Log.Warn("the card of an issue is not kept with a new task", "project", project, "task", task, "why", why, "error", err)
		return nil
	}
	card, err := h.card(ctx, digest)
	if err != nil {
		return warn("it cannot be read", err)
	}
	p, _, err := h.projectOf(ctx, project)
	if err != nil {
		return warn("the project cannot be read", err)
	}
	pattern, err := h.Engine.Tasks.IssuePattern(p.Path)
	if err != nil {
		return warn("the project's pattern cannot be read", err)
	}
	if pattern.Of(task) != card.Number {
		return warn("it is of another issue than the task's id names", nil)
	}
	return &card
}

// cardDigest names the newest card a task keeps, "" for none.
func cardDigest(tx nodes.Tx, project, task string) (digest string, err error) {
	all, err := tx.Artifacts(project, task)
	for _, a := range all {
		if a.Kind == artifacts.Issue {
			digest = a.Digest
		}
	}
	return digest, err
}

// keptCard is the card a task keeps under a digest, or why there is none to compare with.
func (h *Handler) keptCard(ctx context.Context, digest string) (tracker.Card, string) {
	if digest == "" {
		return tracker.Card{}, notKept
	}
	card, err := h.card(ctx, digest)
	if err != nil {
		h.Log.Warn("the card of a task cannot be read", "digest", digest, "error", err)
		return tracker.Card{}, unreadCard
	}
	return card, ""
}

// issueProp is what a run's page says of the issue of its task. ReadAt is null without a card, and
// Why then says why.
type issueProp struct {
	Number string     `json:"number"`
	ReadAt *time.Time `json:"readAt"`
	Why    string     `json:"why"`
}

func (h *Handler) issueOf(ctx context.Context, number, digest string) *issueProp {
	if number == "" {
		return nil
	}
	card, why := h.keptCard(ctx, digest)
	if why != "" {
		return &issueProp{Number: number, Why: why}
	}
	return &issueProp{Number: number, ReadAt: &card.ReadAt}
}

// checkAnswer is what came of pressing Check for changes. State is "same", "changed", "unsure",
// "consent" or "refused".
type checkAnswer struct {
	State   string        `json:"state"`
	Message string        `json:"message"`
	Changes []issueChange `json:"changes"`
	Unsure  []string      `json:"unsure"`
}

// issueChange is one tracker.Change as the page shows it.
type issueChange struct {
	What   string `json:"what"`
	Kind   string `json:"kind"`
	Then   string `json:"then"`
	Now    string `json:"now"`
	Hidden bool   `json:"hidden"`
}

// IssueNow reads the issue of a task again and says what changed since it was read for the task. It
// writes nothing but what every reading writes.
func (h *Handler) IssueNow(r *web.Request) *web.Response {
	answer := func(state, message string) *web.Response {
		return web.JSON(checkAnswer{State: state, Message: message, Changes: []issueChange{}, Unsure: []string{}})
	}
	var digest string
	if err := h.Store.Read(r, func(tx nodes.Tx) (err error) {
		digest, err = cardDigest(tx, r.PathValue("project"), r.PathValue("task"))
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	// Before the reading: with nothing to compare with, nothing is spent.
	card, why := h.keptCard(r.Context(), digest)
	if why != "" {
		return answer("refused", why)
	}
	read := h.readOne(r, card.Number)
	denied := ""
	if read.got.Denied {
		denied = " " + deniedMessage
	}
	switch {
	case read.failed != nil:
		return read.failed
	case read.state == "consent":
		return answer("consent", "Allow what "+tracker.File+" starts, then check again.")
	case read.state == "number":
		return answer("refused", fmt.Sprintf("%s, which was read for this task, is no issue number of this project now: they look like %s. Check task.issue_pattern.", card.Number, read.pattern))
	// What unread says of these is about the form.
	case read.got.Outcome == tracker.NotFound:
		return answer("refused", "The tracker has no issue "+card.Number+" now, or your login cannot see it. Look at it in the tracker."+denied)
	case read.got.Outcome == tracker.TooLong:
		return answer("refused", card.Number+" is too long to be read, so it cannot be compared. Look at it in the tracker."+denied)
	case read.got.Outcome == tracker.Malformed:
		return answer("refused", "The answer was not what Reel asks for. Check again."+denied)
	case read.state != "":
		return answer("refused", read.message)
	}
	got := tracker.Compare(card, tracker.CardOf(read.got.Issue, h.Now()))
	message := map[string]string{
		"same":    card.Number + " has not changed since it was read for this task.",
		"changed": card.Number + " has changed since it was read for this task.",
		"unsure":  "No change of " + card.Number + " was found, but not all of it could be compared.",
	}[got.State]
	changes := []issueChange{}
	for _, c := range got.Changes {
		changes = append(changes, issueChange{What: c.What, Kind: c.Kind, Then: c.Then, Now: c.Now, Hidden: c.Hidden})
	}
	return web.JSON(checkAnswer{State: got.State, Message: message + denied, Changes: changes, Unsure: got.Unsure})
}
