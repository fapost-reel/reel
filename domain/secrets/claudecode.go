package secrets

import "time"

// What is known of the token of Claude Code's nodes, for the runtime that uses it and for the page
// that says how it stands.
const (
	// ClaudeCodeLife is how long a saved token is taken for valid: it lives a year, and it may have
	// been saved some days after it was made.
	ClaudeCodeLife = 360 * 24 * time.Hour
	// ClaudeCodeMake makes a token, ClaudeCodeSave saves it where Reel reads it.
	ClaudeCodeMake = "claude setup-token"
	ClaudeCodeSave = "security add-generic-password -U -s reel.node-token -a claude-code -w"
)
