package claudecode

import (
	"bytes"
	"context"
	"errors"
	"os"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	// tokenLife is how long a saved token is taken for valid: it lives a year, and it may have been
	// saved some days after it was made.
	tokenLife = 360 * 24 * time.Hour
	// tokenPrefix is how a token of `claude setup-token` begins.
	tokenPrefix = "sk-ant-oat01-"
	// tokenShortest is under the length of a token, about 108, and over that of a half: one pasted
	// in two lines is saved cut, and would end in a 401.
	tokenShortest = 90
	// tokenLimit is well over the length of a token and no more than any pipe takes while nobody
	// reads.
	tokenLimit = 512
	// tokenVariable tells the CLI which descriptor holds the token: the first extra file.
	tokenVariable = "CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR"
	howToSaveIt   = "run `claude setup-token`, then `security add-generic-password -U -s reel.node-token -a claude-code -w`"
)

// checkToken asks when the token was saved, and never for its value. The CLI cannot tell how long
// a token still lives, so its age is all there is to go by.
func (r *Runtime) checkToken(ctx context.Context) error {
	saved, err := r.Secrets.SavedAt(ctx, secrets.ClaudeCode)
	if err != nil {
		return noToken(err)
	}
	now := r.now()
	switch {
	// Such a date says nothing about the age; an hour is left for a clock that was set back.
	case saved.After(now.Add(time.Hour)):
		return unauthenticated("the token of Claude Code's nodes is dated in the future: %s", howToSaveIt)
	case saved.Add(tokenLife).Before(now.Add(r.timeout())):
		return unauthenticated("the token of Claude Code's nodes expires before the attempt could end: %s", howToSaveIt)
	}
	return nil
}

func noToken(err error) error {
	if errors.Is(err, secrets.ErrMissing) {
		return unauthenticated("no token for Claude Code's nodes is saved: %s (%w)", howToSaveIt, err)
	}
	return misconfigured("the token of Claude Code's nodes cannot be read: %w", err)
}

// tokenFile reads the token into a pipe whose writing end is closed already: the CLI reads it once,
// and it stands in no environment, argument or file. Its error is an *Error, or one of the pipe.
func (r *Runtime) tokenFile(ctx context.Context) (*os.File, error) {
	token, err := r.Secrets.Read(ctx, secrets.ClaudeCode)
	defer clear(token)
	if err != nil {
		return nil, noToken(err)
	}
	// The search for secrets must know it whole: that is what keeps it out of the stream, the errors
	// and the artifacts, with no value to remember.
	if len(token) < tokenShortest || len(token) > tokenLimit || !bytes.HasPrefix(token, []byte(tokenPrefix)) ||
		!bytes.Equal(artifacts.Redact(token), []byte("[redacted]")) {
		return nil, unauthenticated("what is saved as the token of Claude Code's nodes is not one, or is cut short (paste it as one line): %s", howToSaveIt)
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	_, err = write.Write(token)
	if err = errors.Join(err, write.Close()); err != nil {
		return nil, errors.Join(err, read.Close())
	}
	return read, nil
}
