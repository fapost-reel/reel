package keychain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/fapost-reel/reel/domain/notices"
	"github.com/fapost-reel/reel/domain/secrets"
)

// Keeper is the port secrets.Keeper: it writes the tokens of forms and nothing else. Its zero value writes into the
// person's own keychain.
type Keeper struct {
	Store
}

var _ secrets.Keeper = Keeper{}

// forms are the secrets Reel writes, each with what says that a value has not its form.
var forms = map[secrets.Name]func(value []byte) error{
	secrets.TelegramBot: func(value []byte) error {
		if !notices.TokenOK(value) {
			return errors.New("the value has not the form of a bot token")
		}
		return nil
	},
	secrets.Slack: secrets.CheckSlack,
}

// form is what says that a value has not the form of the secret, nil for a name Reel does not write.
func form(name secrets.Name) func(value []byte) error {
	if _, ok := name.TrackerAddress(); ok {
		return secrets.CheckTracker
	}
	return forms[name]
}

// Save gives the value to `security -i` on its standard input, so that it is in no argument. security
// does not reliably end with an error when a command of it fails, so the value is read back.
func (k Keeper) Save(ctx context.Context, name secrets.Name, value []byte) error {
	check := form(name)
	if check == nil {
		return errors.New("keychain: Reel writes no secret of this name")
	}
	// Before anything: what has its form cannot be a second command or another argument.
	if err := check(value); err != nil {
		return fmt.Errorf("keychain: %w", err)
	}
	service, account := place(name)
	command := fmt.Appendf(nil, "add-generic-password -U -s %s -a %s -w ", service, account)
	command = append(command, value...)
	if k.keychain != "" {
		command = fmt.Appendf(command, " %q", k.keychain)
	}
	command = append(command, '\n')
	defer clear(command)
	if err := k.tell(ctx, command, "-i"); err != nil {
		return err
	}
	saved, err := k.Read(ctx, name)
	defer clear(saved)
	switch {
	case err != nil:
		return fmt.Errorf("keychain: what was saved cannot be read: %w", err)
	case !bytes.Equal(saved, value):
		return errors.New("keychain: what can be read is not what was to be saved")
	}
	return nil
}

// Remove takes the token out, and asks whether it is gone.
func (k Keeper) Remove(ctx context.Context, name secrets.Name) error {
	if form(name) == nil {
		return errors.New("keychain: Reel removes no secret of this name")
	}
	service, account := place(name)
	args := []string{"delete-generic-password", "-s", service, "-a", account}
	if k.keychain != "" {
		args = append(args, k.keychain)
	}
	// What it came to is told by asking: an item that was never there is an exit of its own.
	told := k.tell(ctx, nil, args...)
	_, err := k.SavedAt(ctx, name)
	switch {
	case errors.Is(err, secrets.ErrMissing):
		return nil
	case err != nil:
		return errors.Join(told, err)
	}
	return errors.New("keychain: the token is still there")
}

// tell runs security for what changes a keychain. What it prints is read by nobody: it may hold the value.
func (k Keeper) tell(ctx context.Context, stdin []byte, args ...string) error {
	program := k.program
	if program == "" {
		program = tool
	}
	env, err := environment()
	if err != nil {
		return fmt.Errorf("keychain: %w", err)
	}
	asking, cancel := context.WithTimeout(ctx, k.limit())
	defer cancel()
	cmd := exec.CommandContext(asking, program, args...)
	cmd.Env, cmd.Stdin, cmd.WaitDelay = env, bytes.NewReader(stdin), time.Second
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("keychain: %w", ctx.Err())
	case asking.Err() != nil:
		return fmt.Errorf("keychain: security did not answer in %s; the keychain may be locked", k.limit())
	case errors.As(err, &exit):
		return fmt.Errorf("keychain: security failed with code %d", exit.ExitCode())
	case err != nil:
		return fmt.Errorf("keychain: %w", err)
	}
	return nil
}
