package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// The CLI cannot save a renewed login from inside the sandbox, so an attempt is not started on
// one that may run out before it ends.
func (r *Runtime) checkLogin(ctx context.Context, program, home string) error {
	ask := r.login
	if ask == nil {
		// The CLI reads settings from where it stands, and Reel may stand in a checkout that a
		// node wrote. So it is asked in a directory made for the question.
		if err := os.MkdirAll(r.Data, 0o700); err != nil {
			return misconfigured("%w", err)
		}
		empty, err := os.MkdirTemp(r.Data, "login-")
		if err != nil {
			return misconfigured("%w", err)
		}
		defer os.RemoveAll(empty)
		ask = func(ctx context.Context, program, home string) (login, error) {
			return authStatus(ctx, program, home, empty)
		}
	}
	got, err := ask(ctx, program, home)
	switch {
	case err != nil:
		return misconfigured("%w", err)
	case !got.loggedIn:
		return unauthenticated("Claude Code is not logged in")
	case got.expires.IsZero():
		return unauthenticated("Claude Code does not say when its login expires")
	case got.expires.Before(r.now().Add(r.timeout())):
		return unauthenticated("the login of Claude Code expires before the attempt could end")
	}
	return nil
}

// authStatus runs outside the sandbox. The answer holds the person's e-mail, so two of its
// fields are read and nothing else of it goes anywhere.
func authStatus(ctx context.Context, program, home, dir string) (login, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "auth", "status", "--json")
	cmd.Env, cmd.Dir = personalEnv(program, home), dir
	// It may exit non-zero to say "not logged in": the answer counts, not the code.
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return login{}, fmt.Errorf("asking Claude Code about the login: %w", err)
	}
	var status struct {
		LoggedIn       *bool           `json:"loggedIn"`
		LoginExpiresAt json.RawMessage `json:"loginExpiresAt"`
	}
	if json.Unmarshal(out, &status) != nil || status.LoggedIn == nil {
		return login{}, errors.New("Claude Code did not say whether it is logged in")
	}
	return login{*status.LoggedIn, moment(string(status.LoginExpiresAt))}, nil
}

// moment reads a time written as RFC 3339, or as seconds or milliseconds since 1970; the zero
// time when it is none of these.
func moment(raw string) time.Time {
	raw = strings.Trim(raw, `"`)
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		if n > 1e11 {
			return time.UnixMilli(n)
		}
		return time.Unix(n, 0)
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return at
}
