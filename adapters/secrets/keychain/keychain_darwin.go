// Package keychain keeps the port of secrets on the macOS Keychain, through /usr/bin/security. A
// person saves a secret with it too, and any program of theirs may read it the same way; a node may
// not (adapters/sandbox/seatbelt).
package keychain

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"time"

	"github.com/fapost-reel/reel/domain/secrets"
)

const (
	tool = "/usr/bin/security"
	// notFound is the exit code of security for an item that is not there.
	notFound = 44
	// answerLimit is well over anything security prints for one item.
	answerLimit = 4 << 10
)

// modified is the line of an item's attributes that says when it was saved, in UTC.
var modified = regexp.MustCompile(`(?m)^ *"mdat"<timedate>=0x[0-9A-F]+ +"(\d{14})Z\\000"$`)

// services are where each secret stands, under the account of its name. A name that is not here is
// no secret of Reel's, but for the tokens of trackers.
var services = map[secrets.Name]string{secrets.ClaudeCode: "reel.node-token", secrets.TelegramBot: "reel.telegram-bot", secrets.Slack: "reel.slack"}

// trackers is the service of the tokens of trackers, each under the account of its address.
const trackers = "reel.board"

// place is where a secret stands, "" for a name that is none of Reel's.
func place(name secrets.Name) (service, account string) {
	if address, ok := name.TrackerAddress(); ok {
		return trackers, address
	}
	return services[name], string(name)
}

// Store reads the secrets a person saved. Its zero value asks the person's own keychains.
type Store struct {
	// Set only by tests: the keychain to ask, what stands for security, and how long it may take.
	keychain, program string
	bound             time.Duration
}

var _ secrets.Store = Store{}

// SavedAt asks for the attributes alone, which a locked keychain gives too.
func (s Store) SavedAt(ctx context.Context, name secrets.Name) (time.Time, error) {
	out, err := s.find(ctx, name)
	if err != nil {
		return time.Time{}, err
	}
	found := modified.FindSubmatch(out)
	if found == nil {
		return time.Time{}, errors.New("keychain: security told no date of the secret")
	}
	at, err := time.Parse("20060102150405", string(found[1]))
	if err != nil {
		return time.Time{}, fmt.Errorf("keychain: the date of the secret: %w", err)
	}
	return at, nil
}

// Read returns the value as it was saved. One that is not printable comes out as hex, which is no
// token.
func (s Store) Read(ctx context.Context, name secrets.Name) ([]byte, error) {
	out, err := s.find(ctx, name, "-w")
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out, []byte("\n")), nil
}

func (s Store) limit() time.Duration {
	if s.bound > 0 {
		return s.bound
	}
	return 10 * time.Second
}

// find runs security for one item and returns what it printed. Nothing it printed goes into an
// error: it may hold the value.
func (s Store) find(ctx context.Context, name secrets.Name, flags ...string) ([]byte, error) {
	// An empty name would match any item of a service.
	service, account := place(name)
	if service == "" {
		return nil, errors.New("keychain: there is no secret of this name")
	}
	program := s.program
	if program == "" {
		program = tool
	}
	args := append([]string{"find-generic-password", "-s", service, "-a", account}, flags...)
	if s.keychain != "" {
		args = append(args, s.keychain)
	}
	env, err := environment()
	if err != nil {
		return nil, fmt.Errorf("keychain: %w", err)
	}
	asking, cancel := context.WithTimeout(ctx, s.limit())
	defer cancel()
	// The pipe is read here: exec would copy through buffers of its own, which nobody clears.
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("keychain: %w", err)
	}
	defer read.Close()
	cmd := exec.CommandContext(asking, program, args...)
	cmd.Env, cmd.Stdout = env, write
	err = cmd.Start()
	write.Close()
	if err != nil {
		return nil, fmt.Errorf("keychain: %w", err)
	}
	// A child of security may hold the output open after it, so the bound ends the reading too.
	stop := context.AfterFunc(asking, func() { _ = read.SetReadDeadline(time.Now()) })
	defer stop()
	out := new([answerLimit]byte)
	defer clear(out[:])
	n, readErr := io.ReadFull(read, out[:])
	// An answer that fills the array is over the limit: whoever still writes it is stopped.
	if n == len(out) {
		cancel()
		_ = read.Close()
		_ = cmd.Wait()
		return nil, errors.New("keychain: security said more than an answer holds")
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("keychain: %w", ctx.Err())
	case asking.Err() != nil:
		return nil, fmt.Errorf("keychain: security did not answer in %s; the keychain may be locked", s.limit())
	case errors.As(err, &exit) && exit.ExitCode() == notFound:
		return nil, fmt.Errorf("keychain: %w", secrets.ErrMissing)
	// The error of an exit is not wrapped: only its code is certain to hold nothing.
	case errors.As(err, &exit):
		return nil, fmt.Errorf("keychain: security failed with code %d", exit.ExitCode())
	case err != nil:
		return nil, fmt.Errorf("keychain: %w", err)
	case !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF):
		return nil, fmt.Errorf("keychain: reading security: %w", readErr)
	}
	// The one copy that leaves: the caller's to clear.
	return bytes.Clone(out[:n]), nil
}

// environment is what security needs to find the person's keychains, and nothing else of Reel's.
func environment() ([]string, error) {
	home, name := os.Getenv("HOME"), os.Getenv("USER")
	if current, err := user.Current(); err == nil {
		name = current.Username
		if home == "" {
			home = current.HomeDir
		}
	}
	if home == "" {
		return nil, errors.New("the home directory is not known")
	}
	return []string{"HOME=" + home, "USER=" + name}, nil
}
