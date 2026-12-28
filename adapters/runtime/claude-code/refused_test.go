package claudecode

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

const (
	keptHost   = "api.anthropic.com"
	keptAsked  = "a command asked for " + keptHost + ", and only the agent itself reaches it"
	keptUnsure = "Reel could not tell that the agent itself asked for " + keptHost
)

// refusals is what the sandbox does with the proxy of a command: many goroutines, at any time.
func refusals(t *testing.T, refused func(host, why string)) (again func()) {
	t.Helper()
	if refused == nil {
		t.Fatal("the agent is started with nobody to tell of a refusal")
	}
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			refused(keptHost, keptAsked)
			refused(keptHost, keptUnsure)
		})
	}
	wait.Wait()
	// Sentences that were not told yet, so that each reaches for whoever listens.
	return func() {
		for n := range 100 {
			refused(keptHost, fmt.Sprint("late ", n))
		}
	}
}

// A stage tells each refusal once, and one that comes as it ends, or after, harms nothing.
func TestAStageTellsOfARefusal(t *testing.T) {
	t.Parallel()
	f := newRun(t, recording(t, "success"), artifacts.Specification)
	f.sandbox.hold = true
	execution := f.start(t)
	f.sandbox.mu.Lock()
	command, process := f.sandbox.command, f.sandbox.proc
	f.sandbox.mu.Unlock()
	late := refusals(t, command.Refused)

	var wait sync.WaitGroup
	wait.Go(late)
	process.end()
	result(t, execution)
	told := messages(observed(execution), "network")
	wait.Wait()
	late()

	told = slices.DeleteFunc(told, func(m string) bool { return strings.HasPrefix(m, "late ") })
	slices.Sort(told)
	if want := []string{keptUnsure, keptAsked}; !slices.Equal(told, want) {
		t.Errorf("told %q, want %q", told, want)
	}
}

// A conversation says it beside the terminal, once, and after its end nothing comes of it.
func TestAConversationTellsOfARefusal(t *testing.T) {
	t.Parallel()
	k := newTalking(t)
	c := k.start()
	k.box.mu.Lock()
	command := k.box.command
	k.box.mu.Unlock()
	late := refusals(t, command.Refused)

	got := []string{k.notice(c), k.notice(c)}
	slices.Sort(got)
	if want := []string{"Kept from the network: " + keptUnsure, "Kept from the network: " + keptAsked}; !slices.Equal(got, want) {
		t.Errorf("told %q, want %q", got, want)
	}
	k.goesOn(c)
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	late()
}
