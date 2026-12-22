// Package secrets says which secrets Reel has and how it gets them. A person saves a secret;
// Reel only reads it.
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
