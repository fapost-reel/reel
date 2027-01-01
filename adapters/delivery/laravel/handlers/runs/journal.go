package runs

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
)

// journalShown is how many events one answer carries at most.
const journalShown = 200

// Journal is a part of the journal of the run on the page.
type Journal struct {
	Run    string  `json:"run"`
	Events []Event `json:"events"`
	// Cursor is where the journal ended when the page was read.
	Cursor int64 `json:"cursor"`
	// Before is set on a part that was asked for as older than it.
	Before int64 `json:"before"`
	// Older says that the run has events before these.
	Older bool `json:"older"`
	// Replaced says that more came since the cursor than one answer carries: the page drops
	// what it had, or it would show a gap as if there were none.
	Replaced bool `json:"replaced"`
	// Root is the folder of the run's tree, which the page cuts from the paths the agent names.
	Root string `json:"root"`
	// Repairs is how often Reel sends a change back by itself.
	Repairs int `json:"repairs"`
	// verifications are the digests of those among the events, by their place, read afterwards.
	verifications map[int]string
}

type Event struct {
	Seq     int64     `json:"seq"`
	Type    string    `json:"type"`
	Actor   string    `json:"actor"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
	Node    string    `json:"node"`
	Attempt string    `json:"attempt"`
	// Result and Checks are what a published verification says of the work and of the checks that Reel
	// ran, "" for one that cannot be read.
	Result string `json:"result,omitempty"`
	Checks string `json:"checks,omitempty"`
	// Failed are what a published verification calls failed, More that there may be others.
	Failed []string `json:"failed,omitempty"`
	// Waits are the checks of the pull request that a published verification waits for, where nothing else is
	// open in it.
	Waits []string `json:"waits,omitempty"`
	More  bool     `json:"more,omitempty"`
}

func loadJournal(tx nodes.Tx, a ask) (j Journal, err error) {
	j = Journal{Run: a.run, Events: []Event{}, Before: a.before}
	if j.Cursor, err = tx.LastEvent(); err != nil || a.run == "" {
		return j, err
	}
	run, err := tx.Run(a.run)
	if err != nil {
		return j, err
	}
	j.Root, j.Repairs, j.verifications = run.Tree, nodes.RepairLimit, map[int]string{}
	// One more than is shown tells whether there are more.
	f := nodes.EventFilter{Run: a.run, Before: a.before, Limit: journalShown + 1}
	if a.before == 0 {
		f.After = a.after
	}
	events, err := tx.RunEvents(f)
	if err != nil {
		return j, err
	}
	if len(events) > journalShown {
		events = slices.Delete(events, 0, 1)
		j.Older, j.Replaced = true, f.After > 0
	}
	for _, e := range events {
		why := nodes.ScriptSaid(e)
		if e.Type == nodes.PullChecks {
			why = nodes.ChecksSaid(e)
		}
		if e.Type == nodes.MergeUnchecked {
			why = nodes.UncheckedSaid(e)
		}
		if strings.HasPrefix(e.Type, external.CardEvents) {
			why = external.CardSaid(e)
		}
		if strings.HasPrefix(e.Type, external.ChannelEvents) {
			why = external.MessageSaid(e)
		}
		// A record of up to two thousand files, for Reel to read.
		if e.Type == nodes.RunFiles {
			why = ""
		}
		if e.Type == "artifact.published" && e.Reason == string(artifacts.Verification) && e.Node != "" {
			digest, err := outputOf(tx, e.Node)
			if err != nil {
				return j, err
			}
			if digest != "" {
				j.verifications[len(j.Events)] = digest
			}
		}
		j.Events = append(j.Events, Event{
			Seq: e.Seq, Type: e.Type, Actor: string(e.Actor), Reason: why, At: e.OccurredAt, Node: e.Node, Attempt: e.Attempt,
		})
	}
	return j, nil
}

// outputOf is the digest of what a node wrote, "" for one that wrote nothing.
func outputOf(tx nodes.Tx, node string) (string, error) {
	n, err := tx.Node(node)
	if err != nil || n.Output == "" {
		return "", err
	}
	a, err := tx.Artifact(n.Output)
	return a.Digest, err
}

// withFailed reads the verifications of the events for how they ended and what they call failed. One
// that cannot be read says nothing, and the journal stands.
func (h *Handler) withFailed(ctx context.Context, j Journal) Journal {
	for i, digest := range j.verifications {
		content, err := h.Content.Get(ctx, digest)
		if err != nil {
			h.Log.Warn("a verification cannot be read", "run", j.Run, "digest", digest, "error", err)
			continue
		}
		j.Events[i].Result, j.Events[i].Checks = artifacts.ResultOf(content), artifacts.ChecksOf(content)
		j.Events[i].Failed, j.Events[i].More = artifacts.FailedNames(content)
		if j.Events[i].Result == "unproven" && !artifacts.DidNotPass(artifacts.Verification, content) && len(artifacts.UnprovenOf(content)) == 0 {
			for _, row := range artifacts.CIRows(content) {
				if !slices.Contains(j.Events[i].Waits, row.Check) {
					j.Events[i].Waits = append(j.Events[i].Waits, row.Check)
				}
			}
		}
	}
	return j
}
