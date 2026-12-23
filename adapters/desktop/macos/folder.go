// Package macos asks the person at this Mac through the system's own windows.
package macos

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	tool = "/usr/bin/osascript"
	// A browser gives up on a request without an answer after about 5 minutes.
	answerWithin = 4 * time.Minute
	// waitDelay ends the reading when a child of the program holds its output open.
	waitDelay = time.Second
	// quoted is how much of what the program said goes into an error.
	quoted = 300
)

// script is constant: nothing is ever put into it. osascript shows the window itself, since asking
// Finder or System Events would need the person's permission and leave the window behind the
// process. -128 is a cancel.
const script = `try
	activate
	return POSIX path of (choose folder with prompt "Choose the folder of the repository")
on error number -128
	return ""
end try
`

// Folders opens the window that chooses a folder. Its zero value runs the system's osascript.
type Folders struct {
	// Set only by tests: what stands for osascript, and how long an answer is waited for.
	program string
	bound   time.Duration
}

// Choose returns the folder exactly as macOS names it, with its final "/", and "" when the person
// cancels. The window closes when ctx ends. An error for which nobody answered in time wraps
// context.DeadlineExceeded.
func (f Folders) Choose(ctx context.Context) (string, error) {
	program, bound := f.program, f.bound
	if program == "" {
		program = tool
	}
	if bound <= 0 {
		bound = answerWithin
	}
	asking, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	var out, said bytes.Buffer
	cmd := exec.CommandContext(asking, program, "-")
	cmd.Stdin = strings.NewReader(script)
	cmd.Stdout, cmd.Stderr = &out, &said
	cmd.WaitDelay = waitDelay
	// Run returns once the process is reaped.
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case asking.Err() != nil:
		return "", fmt.Errorf("macos: no folder was chosen in %s: %w", bound, asking.Err())
	case err != nil:
		why := said.String()
		return "", fmt.Errorf("macos: osascript: %w: %q", err, why[:min(len(why), quoted)])
	}
	// One line break is osascript's; any other is part of the name.
	return strings.TrimSuffix(out.String(), "\n"), nil
}
