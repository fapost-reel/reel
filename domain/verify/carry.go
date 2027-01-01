package verify

// A green result is carried over an edit of documents (Jig's verify/carry.ts): the checks do not run
// again where Reel saw them pass and only documents none of them reads changed since. The proof of that
// is the one of a change no check reads, asked of what differs since and not of the whole change.

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Carried is a green run that was seen: when, and the documents that differ since.
type Carried struct {
	At    time.Time
	Since []string
}

// carry is the line in place of checks that need not run again, nil when they do. tried says that
// commands of the plans may have run: nothing may search the tree after that.
func (c *checks) carry(ctx context.Context, names []string) (out *result, tried bool, err error) {
	seen := c.req.Carried
	if seen == nil || c.stack == nil || c.req.Search == nil {
		return nil, false, nil
	}
	text := "nothing changed since"
	if len(seen.Since) > 0 {
		// A cover may be held back in the run and not in a plan of the documents alone.
		if slices.ContainsFunc(c.req.Changed, c.judges) {
			c.tell("the checks run: the change touches what decides the checks")
			return nil, false, nil
		}
		if c.asked == nil {
			c.asked = map[string]Done{}
		}
		proof, told := *c, false
		proof.req.Changed = seen.Since
		if tell := c.req.Tell; tell != nil {
			proof.req.Tell = func(line string) { told = true; tell(line) }
		}
		unread, _, err := proof.unread(ctx, names)
		c.late = c.late || proof.late
		if err != nil || unread == nil {
			if err == nil && !told {
				c.tell("the checks run: a check may read what changed since they passed")
			}
			return nil, true, err
		}
		text = "since then only documents changed: " + listed(seen.Since)
	}
	note := "carried the green run of " + seen.At.UTC().Format(time.RFC3339) + ": " + text
	return &result{profile: "verify", carried: true, lines: []line{{state: "pass", text: "verify: " + note, note: note}}}, true, nil
}

// listed are paths as a line names them.
func listed(names []string) string {
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = "`" + quoted(name) + "`"
	}
	return strings.Join(paths, ", ")
}

// Carried reports whether the checks were not run again.
func (r Report) Carried() bool {
	return slices.ContainsFunc(r.results, func(p *result) bool { return p.carried })
}

// Green reports whether a later run may carry the result over: every check ran here and passed, or
// had nothing to do, and something of a profile passed.
func (r Report) Green() bool {
	if r.Verdict != Passed || r.late || r.unchecked {
		return false
	}
	passed := false
	for _, p := range r.results {
		if p.carried || p.unread || p.unknown || p.needsTool || p.dropped {
			return false
		}
		for _, l := range p.lines {
			if l.state != "pass" && !strings.Contains(l.text, ": skip (scope:") || strings.Contains(l.text, "left to CI") {
				return false
			}
			passed = passed || l.state == "pass" && !p.hook && p.profile != riskProfile && p.profile != bugProfile
		}
	}
	return passed
}
