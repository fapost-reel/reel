package jigformat

import "regexp"

// private lists what a fixture must not hold. A token needs a word boundary on its left and some
// length, or every "task-..." would be an API key.
var private = []struct {
	kind  string
	match *regexp.Regexp
}{
	{"GitHub token", regexp.MustCompile(`\b(gh[pousr]_|github_pat_)[A-Za-z0-9_]{20,}`)},
	{"API key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`)},
	{"Slack token", regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{10,}`)},
	{"AWS key id", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`)},
	{"e-mail address", regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)},
	{"home path", regexp.MustCompile(`/(Users|home)/[A-Za-z0-9._-]+`)},
}

// allowed is the domain reserved for examples.
var allowed = regexp.MustCompile(`@example\.com$`)

// scan returns the kinds of private data found in b. It names the kind and never the text, so that a
// failing run does not copy a secret into a log.
func scan(b []byte) []string {
	var found []string
	for _, p := range private {
		for _, m := range p.match.FindAll(b, -1) {
			if !allowed.Match(m) {
				found = append(found, p.kind)
				break
			}
		}
	}
	return found
}
