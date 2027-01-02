package runs

import (
	"context"
	"log/slog"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ReadAsked is what a person is asked about merging a finished run, nil when nothing, and the digest
// of what the run sent, for FillAsked after the transaction.
func ReadAsked(tx nodes.Tx, run nodes.Run, now time.Time) (*Asked, string, error) {
	l, err := loadRun(tx, run, now)
	return l.Run.Asked, l.sent, err
}

// FillAsked adds to a merge question the address of the pull request and what it does to the
// version. They are in what the run sent, a file read after the snapshot. A question without it
// still says which commit it is about, and leaves the version as not known.
func FillAsked(ctx context.Context, content nodes.Content, log *slog.Logger, run string, asked *Asked, sent string) {
	fillKept(ctx, content, log, run, asked)
	if sent == "" {
		return
	}
	text, err := content.Get(ctx, sent)
	var pull artifacts.PullRequestContent
	if err == nil {
		pull, err = artifacts.ParsePullRequest(text)
	}
	if err != nil {
		log.Warn("what a run sent cannot be read", "run", run, "error", err)
	}
	asked.Number, asked.URL, asked.Version = pull.Number, pull.URL, Version(pull.Version)
	// What was sent says nothing of a later commit: a raise that only that one may make is not known.
	if asked.held && !pull.Version.Holds() {
		asked.Version = Version{}
	}
}

// fillKept adds what a resolution kept. The question says that there was a conflict without it.
func fillKept(ctx context.Context, content nodes.Content, log *slog.Logger, run string, asked *Asked) {
	if asked.change == "" {
		return
	}
	text, err := content.Get(ctx, asked.change)
	var change artifacts.ChangeContent
	if err == nil {
		change, err = artifacts.ParseChange(text)
	}
	if err != nil {
		log.Warn("what a resolution kept cannot be read", "run", run, "error", err)
	}
	asked.Kept = artifacts.ConflictLines(change.Summary)
}
