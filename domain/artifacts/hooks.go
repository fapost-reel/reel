package artifacts

import "regexp"

// RefusedHook is a script of the project that refused at a gate.
type RefusedHook struct{ Gate, Path string }

// verdict is a line of a script or a check up to its state. The first state ends the name: what follows
// may be a person's reason, which could read as another.
var verdict = regexp.MustCompile(`^(?:hooks\.(ready|consolidate|ship)|[^:\s][^:]*): (.+?): (pass|skip|waived|incomplete|fail|blocked)(?: \(|$)`)

// red are the parts of a line that did not pass; gate is "" for one that is no script's.
func red(line string) (gate, name string, ok bool) {
	m := verdict.FindStringSubmatch(line)
	if m == nil || m[3] != "fail" && m[3] != "blocked" {
		return "", "", false
	}
	return m[1], m[2], true
}

// RefusedHooks are the scripts that refused, in the section of a verification or a refusal that Reel
// writes.
func RefusedHooks(content []byte) (out []RefusedHook) {
	for _, line := range section(content) {
		if gate, path, ok := red(line); ok && gate != "" {
			out = append(out, RefusedHook{gate, path})
		}
	}
	return out
}

// OnlyHooks reports whether scripts refused and nothing else is red, so that setting them aside
// would leave nothing.
func OnlyHooks(content []byte) bool {
	refused := false
	for _, line := range section(content) {
		gate, _, ok := red(line)
		if !ok {
			continue
		}
		if gate == "" {
			return false
		}
		refused = true
	}
	return refused
}
