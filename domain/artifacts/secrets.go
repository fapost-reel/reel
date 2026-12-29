package artifacts

import (
	"bytes"
	"regexp"
	"slices"
)

// Secrets are found by the shape of known keys only: a key of a kind that is not listed here is
// not caught. Every class of characters leaves out quotes and lone backslashes, so that
// redacting inside a line of JSON leaves it valid.
var secretShapes = []struct {
	kind string
	// hint is a literal every match holds: most texts are done with after looking for it.
	hint  string
	shape *regexp.Regexp
	// real tells a key from a name that only looks like its beginning.
	real func([]byte) bool
}{
	// The header alone is not a key: code that reads keys names it. A body must follow, whose line
	// breaks may be real or written as \n, and a patch puts + before each line.
	{kind: "private key", hint: "PRIVATE KEY", shape: regexp.MustCompile(
		`(-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(?:[\sA-Za-z0-9+/=:,.()-]|\\+[nrt/])*?[A-Za-z0-9+/]{40,}(?:[\sA-Za-z0-9+/=]|\\+[nrt/])*(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----)?)`)},
	{kind: "Anthropic key", hint: "sk-ant-", shape: regexp.MustCompile(`(sk-ant-[A-Za-z0-9_-]{16,})`)},
	// "sk-" is short, so it must stand at the start of a word, which after \n in JSON a plain \b
	// would not see.
	{kind: "API key", hint: "sk-", shape: regexp.MustCompile(`(?:^|[^A-Za-z0-9_-]|\\[nrt])(sk-[A-Za-z0-9_-]{32,})`), real: random},
	{kind: "GitHub token", hint: "gh", shape: regexp.MustCompile(`(gh[pousr]_[A-Za-z0-9]{36,})`)},
	{kind: "GitHub token", hint: "github_pat_", shape: regexp.MustCompile(`(github_pat_[A-Za-z0-9_]{40,})`)},
	// The prefixes GitLab gives its tokens, each at the start of a word: "gl" alone begins many names.
	// A newer token holds parts after a dot, which say where it belongs.
	{kind: "GitLab token", hint: "gl", shape: regexp.MustCompile(
		`(?:^|[^A-Za-z0-9_-]|\\[nrt])(gl(?:pat|ptt|dt|rt|oas|cbt|imt|ft|soat|agent|ffct|wt|rtr)-[A-Za-z0-9_-]{20,}(?:\.[A-Za-z0-9_-]+){0,2})`)},
	{kind: "Slack token", hint: "xox", shape: regexp.MustCompile(`(xox[abposr]-[0-9]+-[A-Za-z0-9-]{10,})`)},
	{kind: "AWS access key", hint: "IA", shape: regexp.MustCompile(`(?:^|[^A-Z0-9]|\\[nrt])(A[KS]IA[0-9A-Z]{16})(?:[^A-Z0-9]|$)`)},
	// A bot token of Telegram: its whole form and nothing shorter, since this search also fails a stage
	// and "12:30" or "file.go:12:5" must pass. In the address of the Bot API "bot" stands before it.
	{kind: "Telegram bot token", hint: ":", shape: regexp.MustCompile(
		`(?:^|[^A-Za-z0-9_-]|\\[nrt]|bot)([0-9]{8,10}:[A-Za-z0-9_-]{35})(?:[^A-Za-z0-9_-]|$)`)},
	// The tokens of the trackers a board is moved on: YouTrack, ClickUp, Linear and Atlassian.
	{kind: "token of a tracker", hint: "perm", shape: regexp.MustCompile(
		`(?:^|[^A-Za-z0-9_-]|\\[nrt])(perm[:-][A-Za-z0-9+/=]{4,}\.[A-Za-z0-9+/=]{2,}\.[A-Za-z0-9]{20,})`)},
	{kind: "token of a tracker", hint: "pk_", shape: regexp.MustCompile(`(pk_[0-9]+_[A-Z0-9]{32,})`)},
	{kind: "token of a tracker", hint: "lin_", shape: regexp.MustCompile(`(lin_(?:api|oauth)_[A-Za-z0-9]{32,})`)},
	{kind: "token of a tracker", hint: "ATATT", shape: regexp.MustCompile(`(ATATT[A-Za-z0-9_=-]{50,})`)},
	{kind: "JSON web token", hint: "eyJ", shape: regexp.MustCompile(`(eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)},
}

// random tells a key from a long name of words: it mixes both cases with digits, or holds a long
// unbroken run with a digit in it, as hex keys do.
func random(key []byte) bool {
	digit := func(b []byte) bool { return bytes.ContainsAny(b, "0123456789") }
	if digit(key) && bytes.ContainsFunc(key, func(r rune) bool { return r >= 'A' && r <= 'Z' }) &&
		bytes.ContainsFunc(key, func(r rune) bool { return r >= 'a' && r <= 'z' }) {
		return true
	}
	return slices.ContainsFunc(bytes.FieldsFunc(key, func(r rune) bool { return r == '-' || r == '_' }),
		func(run []byte) bool { return len(run) >= 32 && digit(run) })
}

const redacted = "[redacted]"

// FindSecrets names the kinds of keys a content holds, and never the keys themselves.
func FindSecrets(content []byte) []string {
	_, kinds := redact(content, hidden)
	return kinds
}

// Redact replaces every key it knows.
func Redact(content []byte) []byte {
	clean, _ := redact(content, hidden)
	return clean
}

// hidden is what stands in the place of a key.
func hidden(string, int, int) []byte { return []byte(redacted) }

// redact puts what fill gives for a kind and its bounds in the place of each key.
func redact(content []byte, fill func(kind string, from, to int) []byte) (clean []byte, kinds []string) {
	clean = content
	for _, s := range secretShapes {
		if !bytes.Contains(clean, []byte(s.hint)) {
			continue
		}
		var out []byte
		done := 0
		for _, m := range s.shape.FindAllSubmatchIndex(clean, -1) {
			from, to := m[2], m[3]
			if s.real != nil && !s.real(clean[from:to]) {
				continue
			}
			out = append(append(out, clean[done:from]...), fill(s.kind, from, to)...)
			done = to
		}
		if done == 0 {
			continue
		}
		clean = append(out, clean[done:]...)
		if !slices.Contains(kinds, s.kind) {
			kinds = append(kinds, s.kind)
		}
	}
	return clean, kinds
}
