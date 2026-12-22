//go:build !darwin

package main

// newMachine: the sandbox, the trees and the keychain exist on macOS only, so elsewhere the daemon
// shows its runs and starts none.
var newMachine = func(string) (*machine, string) { return nil, "Runs need macOS." }
