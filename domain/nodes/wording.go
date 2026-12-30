package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/reach"
)

// A person's words for a pull request are a decision of the run, kept with the digest of the words.
// The last one holds.
const (
	wordingDecision = "wording"
	wordingWritten  = "write"
	wordingDropped  = "own"
)

// Reword keeps a person's title and text for the pull request of a run that waits to be seen, or
// drops them where w is nil. They are no yes to sending: that is given to what is shown after.
func (e *Engine) Reword(ctx context.Context, run string, w *executors.Wording) error {
	choice, digest := wordingDropped, ""
	if w != nil {
		switch keys := artifacts.FindSecrets([]byte(w.Title + "\n" + w.Text)); {
		case strings.TrimSpace(w.Title) == "":
			return fmt.Errorf("%w: the title is empty: write one", ErrRefused)
		case utf8.RuneCountInString(w.Title) > executors.TitleLimit:
			return fmt.Errorf("%w: the title is longer than %d characters", ErrRefused, executors.TitleLimit)
		case utf8.RuneCountInString(w.Text) > executors.TextLimit:
			return fmt.Errorf("%w: the text is longer than %d characters", ErrRefused, executors.TextLimit)
		case len(keys) > 0:
			return fmt.Errorf("%w: what you wrote holds %s: take it out", ErrRefused, strings.Join(keys, ", "))
		case !artifacts.IsDigest(w.Over):
			return fmt.Errorf("%w: %q names no text that was shown", ErrRefused, w.Over)
		}
		content, err := json.Marshal(w)
		if err != nil {
			return err
		}
		if digest, err = e.Content.Put(ctx, content); err != nil {
			return err
		}
		choice = wordingWritten
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, n, err := c.waiting(run, NeedSend)
		if err != nil {
			return err
		}
		to, _, _, err := c.sending(r)
		if err != nil {
			return err
		}
		if to != reach.PullRequest && to != reach.Merge {
			return fmt.Errorf("%w: nothing is opened on the forge at this level", ErrRefused)
		}
		return c.decide(Decision{Scope: nodeScope(&r, &n), Kind: wordingDecision, Question: "Use your title and text?",
			Options: []string{wordingWritten, wordingDropped}, Choice: choice, Reason: digest})
	})
}

// WordingOf is the title and text a person wrote for the run's pull request, nil for Reel's own.
func (e *Engine) WordingOf(ctx context.Context, run string) (*executors.Wording, error) {
	digest := ""
	if err := e.Store.Read(ctx, func(tx Tx) error {
		list, err := tx.Decisions(run)
		for _, d := range list {
			if d.Kind == wordingDecision {
				digest = d.Reason
			}
		}
		return err
	}); err != nil || digest == "" {
		return nil, err
	}
	content, err := e.Content.Get(ctx, digest)
	if err != nil {
		return nil, err
	}
	w := &executors.Wording{}
	return w, json.Unmarshal(content, w)
}
