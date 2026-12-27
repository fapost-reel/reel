// Package proposals gives the pages what agents laid ready for the person's press. Each stands on the
// page of what it is about: a run's on the run, a task's and the switch's on the queue, a
// specification's on the specifications.
package proposals

import (
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Proposal is an agent's proposal as the page shows it.
type Proposal struct {
	ID       int64              `json:"id"`
	Kind     string             `json:"kind"`
	Run      string             `json:"run"`
	Task     string             `json:"task"`
	Reason   string             `json:"reason"`
	Client   string             `json:"client"`
	MadeAt   time.Time          `json:"madeAt"`
	Answers  []artifacts.Answer `json:"answers"`
	Position string             `json:"position"`
	// Spec is the draft of an edit of a specification.
	Spec *specDraft `json:"spec"`
}

type specDraft struct {
	ID     string            `json:"id"`
	Commit string            `json:"commit"`
	Files  []nodes.DraftFile `json:"files"`
}

// Of are the open proposals of a project that its pages at the place show, the oldest first. One whose
// state has passed asks for nothing and is left out.
func Of(tx nodes.Tx, project string, place acts.Place) ([]Proposal, error) {
	return pick(tx, project, func(p nodes.Proposal) bool { return acts.PlaceOf(p.Kind) == place })
}

// OfRun are those about one run.
func OfRun(tx nodes.Tx, project, run string) ([]Proposal, error) {
	return pick(tx, project, func(p nodes.Proposal) bool { return p.Run == run && acts.PlaceOf(p.Kind) == acts.OnRun })
}

func pick(tx nodes.Tx, project string, want func(nodes.Proposal) bool) ([]Proposal, error) {
	out := []Proposal{}
	open, err := tx.Proposals(nodes.ProposalFilter{Project: project, Open: true})
	if err != nil {
		return nil, err
	}
	for _, p := range open {
		if !want(p) {
			continue
		}
		why, err := nodes.ProposalStands(tx, p)
		if err != nil {
			return nil, err
		}
		if why == "" {
			out = append(out, shown(p))
		}
	}
	return out, nil
}

func shown(p nodes.Proposal) Proposal {
	out := Proposal{ID: p.ID, Kind: string(p.Kind), Run: p.Run, Task: p.Task, Reason: p.Reason, Client: acts.ClientName(p.Client),
		MadeAt: p.MadeAt, Answers: append([]artifacts.Answer{}, p.Body.Answers...), Position: string(p.Body.Position)}
	if d := p.Body.Spec; d != nil {
		out.Spec = &specDraft{ID: d.ID, Commit: d.Commit, Files: append([]nodes.DraftFile{}, d.Files...)}
	}
	return out
}
