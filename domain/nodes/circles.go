package nodes

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

// circleLimit is how many refusals the same way stop a run, attempts left or not.
const circleLimit = 3

// circles begins the reason of a run that goes in them.
const circles = "going in circles: "

var digitRun = regexp.MustCompile(`[0-9]+`)

// signature is a failure with what differs from one try to the next taken out. Where a key stands
// is such a thing.
func signature(f executors.Failure) string {
	message := f.Message
	if before, _, found := strings.Cut(message, artifacts.HoldsSecret); found {
		message = before + artifacts.HoldsSecret
	}
	text := digitRun.ReplaceAllString(string(f.Kind)+" "+message, "#")
	return cutTo(oneLine(text), 200)
}

func cutTo(s string, characters int) string {
	for i := range s {
		if characters == 0 {
			return s[:i]
		}
		characters--
	}
	return s
}

// circling says why a run goes in circles with a stage that Reel refuses the same way for the third
// time since a person last decided, or "". A fault of the network, of a provider or of a process is
// no refusal.
func (c *change) circling(r *Run, n *Node, failure executors.Failure) (string, error) {
	if !r.Route.HasReReview() || failure.Kind != executors.Validation && failure.Kind != executors.MissingArtifact {
		return "", nil
	}
	events, err := c.RunEvents(EventFilter{Run: r.ID, Types: []string{"attempt.failed", "decision."}})
	if err != nil {
		return "", err
	}
	same := 0
	for _, ev := range events {
		if ev.Type != "attempt.failed" {
			if ev.Actor == journal.Person {
				same = 0
			}
			continue
		}
		a, err := c.Attempt(ev.Attempt)
		if err != nil {
			return "", err
		}
		node, err := c.Node(a.Node)
		if err != nil {
			return "", err
		}
		if node.Stage == n.Stage && signature(a.Failure) == signature(failure) {
			same++
		}
	}
	if same < circleLimit {
		return "", nil
	}
	return fmt.Sprintf(circles+"%s refused three times the same way: %s", n.Stage, failure.Message), nil
}

// signs are what shows, before another repair, that the last ones went round in circles, in Jig's
// words. There is none before the first repair.
func (c *change) signs(r *Run, steps history, repairs []Decision) (out []string, err error) {
	k := len(repairs)
	now := steps.wrote(r.ID)
	if k == 0 || now < 0 {
		return nil, nil
	}
	// A refused consolidation that tried itself wrote no change, so the change tells nothing of it, and
	// a change sent back only to read did not have to move.
	var changing []Decision
	for _, d := range repairs {
		self, err := c.triedItself(r, d)
		if err != nil {
			return nil, err
		}
		if !self && !forReading(d) {
			changing = append(changing, d)
		}
	}
	// treeAt is the tree of the change there was when the step at i was decided on.
	treeAt := func(i int) (string, error) {
		for ; i >= 0; i-- {
			if steps[i].made.Kind == artifacts.Change {
				content, err := c.changeOf(steps[i].made)
				return content.Tree + artifacts.SkipsText(content.Summary), err
			}
		}
		return "", nil
	}
	tree, err := treeAt(now)
	if err != nil {
		return nil, err
	}
	for j := len(changing); j > 0; j-- {
		was, err := treeAt(slices.IndexFunc(steps, func(s step) bool { return s.ID == changing[j-1].Node }))
		if err != nil {
			return nil, err
		}
		if was != tree {
			continue
		}
		if j == len(changing) {
			out = append(out, fmt.Sprintf("Nothing in the task's own files changed since repair %d: the last fix was undone or never written.", j))
		} else {
			out = append(out, fmt.Sprintf("The task's files are back to what they were at repair %d: an edit is going back and forth.", j))
		}
		break
	}
	runs, err := chain(c, *r)
	if err != nil {
		return nil, err
	}
	rows, err := c.Findings(r.Project, r.Task)
	if err != nil {
		return nil, err
	}
	reads, err := c.reads(steps)
	if err != nil {
		return nil, err
	}
	// A finding is found in the round of its first row.
	var found []Finding
	for _, f := range rows {
		if !f.Minor() && f.Round > 0 && slices.ContainsFunc(runs, func(x Run) bool { return x.ID == f.Run }) &&
			!slices.ContainsFunc(found, func(x Finding) bool { return x.ID == f.ID }) {
			found = append(found, f)
		}
	}
	file := func(f Finding) string { name, _, _ := strings.Cut(f.Where, ":"); return name }
	var files []string
	for _, f := range found {
		if f.Round == len(reads) && file(f) != "-" && !slices.Contains(files, file(f)) &&
			slices.ContainsFunc(found, func(x Finding) bool { return x.Round < f.Round && file(x) == file(f) }) {
			files = append(files, file(f))
			out = append(out, "Review found a P0 or a P1 in "+file(f)+" again.")
		}
	}
	return out, nil
}

// triedItself reports whether a repair was the consolidation's own next try.
func (c *change) triedItself(r *Run, d Decision) (bool, error) {
	n, err := c.Node(d.Node)
	if err != nil {
		return false, err
	}
	run, err := c.Run(n.Run)
	if err != nil {
		return false, err
	}
	if stage, _ := run.Route.Stage(n.Stage); stage.Output != artifacts.Knowledge {
		return false, nil
	}
	given, err := c.inputsOf(n, artifacts.Refusal)
	return len(given) == 0, err
}
