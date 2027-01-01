package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
)

// PullChecks is written when a look at a run's pull request found checks that say something: which
// of them are red and how long they took. Its reason is a record.
const PullChecks = "pull.checks"

// checksSchema is the form of what the event holds.
const checksSchema = 1

// The names of red checks are words of others: so many of them are kept, and so much of each.
const (
	checkNames = 20
	checkName  = 100
)

type checksRecord struct {
	Schema int    `json:"schema"`
	Commit string `json:"commit"`
	Failed int    `json:"failed"`
	// Names are of red checks, each once: several checks may have one name. More counts what is red
	// and not named here, the names past the limit and the checks without one.
	Names   []string `json:"names,omitempty"`
	More    int      `json:"more,omitempty"`
	Pending int      `json:"pending"`
	// Seconds is absent when the forge does not say.
	Seconds *float64 `json:"seconds,omitempty"`
}

// SawChecks records the checks of a run's pull request as a look found them, and how long they took.
// The same as the run's last record writes nothing.
func (e *Engine) SawChecks(ctx context.Context, run string, seen forge.State) error {
	record := checksRecord{Schema: checksSchema, Commit: seen.Head, Failed: seen.Failed, Pending: seen.Pending}
	names, untold := checkSaid(seen.Red)
	record.Names = names[:min(len(names), checkNames)]
	record.More = len(names) - len(record.Names) + untold + seen.Unnamed
	took := journal.Measurement{Metric: "ci.time", Unit: "s", Source: "forge", Availability: journal.Unavailable, MethodVersion: "1"}
	if said := seen.Took.Said(); !said.Done.IsZero() {
		seconds := said.Done.Sub(said.Began).Seconds()
		record.Seconds, took.Value, took.Availability = &seconds, &seconds, journal.Measured
		// A check that has not ended may end later than all that have.
		if seen.Pending > 0 {
			took.Availability = journal.Estimated
		}
	}
	reason, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return e.write(ctx, journal.Reel, func(c *change) error {
		r, err := c.Run(run)
		if err != nil {
			return err
		}
		last, err := c.RunEvents(EventFilter{Run: run, Types: []string{PullChecks}, Limit: 1})
		if err != nil || len(last) > 0 && last[0].Reason == string(reason) {
			return err
		}
		if err := c.event(runScope(&r), PullChecks, string(reason)); err != nil {
			return err
		}
		return c.AppendObservation(journal.Observation{Scope: runScope(&r), Measurement: took, OccurredAt: c.now, RecordedAt: c.now})
	})
}

// checkSaid are the names as they are kept: each on one line, without what could hide or move other
// text, with no secret, short, sorted and each once. untold counts the checks no name stands for: those
// of which nothing is left, and those whose names the cut made one with another's.
func checkSaid(names []string) (out []string, untold int) {
	for _, name := range names {
		name = oneLine(strings.Map(func(r rune) rune {
			if !unicode.IsSpace(r) && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				return -1
			}
			return r
		}, strings.ToValidUTF8(name, "\ufffd")))
		// Before the cut, which could leave a part of a secret that no longer looks like one.
		if name = string(artifacts.Redact([]byte(name))); name == "" {
			untold++
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	// Several checks may have one name. Two names that only the cut makes one are still two.
	out = slices.Compact(out)
	for i, name := range out {
		runes := []rune(name)
		out[i] = string(runes[:min(len(runes), checkName)])
	}
	whole := len(out)
	out = slices.Compact(out)
	return out, untold + whole - len(out)
}

// ChecksSaid is what an event of the checks says in words; every other one says its reason.
func ChecksSaid(e journal.Event) string {
	var r checksRecord
	if e.Type != PullChecks || json.Unmarshal([]byte(e.Reason), &r) != nil || r.Schema != checksSchema {
		return e.Reason
	}
	said := "no check failed"
	switch names := slices.Clone(r.Names); {
	case len(names) > 0:
		if r.More > 0 {
			names = append(names, fmt.Sprintf("%d more", r.More))
		}
		said = "failed: " + strings.Join(names, ", ")
	case r.Failed > 0:
		said = fmt.Sprintf("%d failed", r.Failed)
	}
	if r.Pending > 0 {
		said += fmt.Sprintf("; %d not ended", r.Pending)
	}
	if r.Seconds == nil {
		return said + "; time: no data"
	}
	said += "; took " + (time.Duration(*r.Seconds) * time.Second).String()
	// A check that has not ended may end later than all that have.
	if r.Pending > 0 {
		said += " so far, estimated"
	}
	return said
}
