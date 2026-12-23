package main

import (
	"path/filepath"
	"testing"
)

// Daemons side by side each get the machine their own test made.
func TestEachDaemonHasItsOwnMachine(t *testing.T) {
	t.Parallel()
	one, two := filepath.Join(t.TempDir(), "data"), filepath.Join(t.TempDir(), "data")
	first, second := &machine{}, &machine{}
	machines(t, one, func(string) *machine { return first })
	machines(t, two, func(string) *machine { return second })
	for data, want := range map[string]*machine{one: first, two: second} {
		if got, why := newMachine(data); got != want {
			t.Errorf("the daemon on %s got another machine: %q", data, why)
		}
	}
}
