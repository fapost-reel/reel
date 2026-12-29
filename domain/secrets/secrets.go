// Package secrets says which secrets Reel has and how it gets them. A person saves a secret: the
// token of the nodes by a command of their own, which Reel only reads, and the tokens of the Telegram
// bot, of Slack and of trackers on the page, which Reel writes through Keeper.
package secrets

import (
	"context"
	"errors"
	"time"
)

// Name says which secret is meant.
type Name string

// ClaudeCode is the long-lived token of Claude Code's nodes, made by `claude setup-token`.
const ClaudeCode Name = "claude-code"

// TelegramBot is the token of the person's Telegram bot, which they type on the page.
const TelegramBot Name = "telegram-bot"

// Slack is the token by which Slack takes Reel for the person, which they paste on the page.
const Slack Name = "slack"

// ErrMissing reports a secret that was never saved.
var ErrMissing = errors.New("the secret is not saved")

// Store gives the saved secrets.
//
// It may refuse when what holds them is locked or does not answer in 10 seconds. It reads a value
// only in Read, tells a secret that is not saved (ErrMissing) from one it could not read, and puts
// no value into an error. It never writes, changes or searches secrets, passes a value in no
// argument or environment, and gives no secret under another name.
type Store interface {
	// SavedAt is when the value was last saved. It does not read the value.
	SavedAt(context.Context, Name) (time.Time, error)
	// Read returns the value. The caller clears it when done.
	Read(context.Context, Name) ([]byte, error)
}

// Keeper writes the secrets a person types into Reel: TelegramBot, Slack and the Tracker of each address.
//
// Save checks the form of the value for that name before anything, and answers nil only when the value that can be
// read afterwards is the one it was given. Remove of what is not there is nil. Both refuse every other
// name, put no value into an argument, an environment or an error, and take at most 10 seconds for each
// thing they ask of what holds the secrets.
type Keeper interface {
	Save(ctx context.Context, name Name, value []byte) error
	Remove(ctx context.Context, name Name) error
}
