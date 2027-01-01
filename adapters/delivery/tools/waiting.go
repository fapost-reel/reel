package tools

import (
	"fmt"
	"net/url"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

type proposalLine struct {
	ID       int64              `json:"id"`
	Kind     string             `json:"kind"`
	State    string             `json:"state"`
	Run      string             `json:"run,omitempty"`
	Task     string             `json:"task,omitempty"`
	Reason   string             `json:"reason"`
	Answers  []artifacts.Answer `json:"answers,omitempty"`
	Position string             `json:"position,omitempty"`
	// Spec, Commit and Files are of an edit of a specification: never the texts.
	Spec   string    `json:"spec,omitempty"`
	Commit string    `json:"commit,omitempty"`
	Files  []string  `json:"files,omitempty"`
	Client string    `json:"client"`
	MadeAt time.Time `json:"madeAt"`
	// Outcome is why it was refused, "edited" or the number of the one that replaced it, By who
	// settled it.
	Outcome string `json:"outcome,omitempty"`
	By      string `json:"by,omitempty"`
	// Outdated is why an open one no longer stands.
	Outdated string `json:"outdated,omitempty"`
}

func lineOf(p nodes.Proposal) proposalLine {
	out := proposalLine{ID: p.ID, Kind: string(p.Kind), State: string(p.State), Run: p.Run, Task: p.Task, Reason: p.Reason,
		Answers: p.Body.Answers, Position: string(p.Body.Position), Client: acts.ClientName(p.Client), MadeAt: p.MadeAt,
		Outcome: p.Outcome, By: string(p.SettledBy)}
	if d := p.Body.Spec; d != nil {
		out.Spec, out.Commit, out.Files = d.ID, d.Commit, d.Paths()
	}
	return out
}

type waitingLine struct {
	Kind   string `json:"kind"`
	Run    string `json:"run,omitempty"`
	Task   string `json:"task,omitempty"`
	Need   string `json:"need,omitempty"`
	Reason string `json:"reason,omitempty"`
	// URL and Do are of a left pull request: its address, and what the person can do.
	URL       string         `json:"url,omitempty"`
	Do        string         `json:"do,omitempty"`
	Proposals []proposalLine `json:"proposals"`
}

// waiting is the list the person has, as Reel's pages show it.
func (c call) waiting() (any, error) {
	var in target
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.of(in.Project)
	if err != nil {
		return nil, err
	}
	waits, outdated, decided := []waitingLine{}, []proposalLine{}, []proposalLine{}
	count := 0
	err = c.h.Acts.Engine.Store.Read(c.ctx, func(tx nodes.Tx) error {
		list, err := acts.ForPerson(tx, p.ID)
		if err != nil {
			return err
		}
		count = list.Count()
		for _, item := range append(list.Important, list.Rest...) {
			line := waitingLine{Kind: string(item.Kind), Run: item.Run, Task: item.Task, Need: item.Need, Reason: told(item.Need, item.Reason), URL: item.URL, Do: item.Do, Proposals: []proposalLine{}}
			if item.Kind == acts.ItemLeft {
				line.URL = urlOf(item.URL)
			}
			for _, proposal := range item.Proposals {
				line.Proposals = append(line.Proposals, lineOf(proposal))
			}
			waits = append(waits, line)
		}
		for _, o := range list.Outdated {
			line := lineOf(o.Proposal)
			line.Outdated = o.Why
			outdated = append(outdated, line)
		}
		settled, err := tx.Proposals(nodes.ProposalFilter{Project: p.ID, Settled: true, Limit: acts.SettledShown})
		for _, proposal := range settled {
			decided = append(decided, lineOf(proposal))
		}
		return err
	})
	c.own = p
	return map[string]any{"project": p.ID, "count": count, "waits": waits, "outdated": outdated, "decided": decided, "page": c.pageOf("", "")}, err
}

// pageOf is where the person presses what was proposed: the page of what it is about, the project's
// own without a kind.
func (c call) pageOf(kind nodes.ProposalKind, run string) string {
	at := c.h.Origin + "/projects/" + url.PathEscape(c.own.ID)
	switch place := acts.PlaceOf(kind); {
	case kind == "":
		return at
	case place == acts.OnRun:
		return at + "/runs/" + url.PathEscape(run)
	default:
		return at + "/" + string(place)
	}
}

// propose lays a proposal ready for the person's press.
func (c call) propose() (any, error) {
	var in struct {
		Kind     string             `json:"kind"`
		Run      string             `json:"run"`
		Task     string             `json:"task"`
		Node     string             `json:"node"`
		Stop     int64              `json:"stop"`
		Answers  []artifacts.Answer `json:"answers"`
		Position string             `json:"position"`
		Spec     string             `json:"spec"`
		Edits    []nodes.SpecEdit   `json:"edits"`
		Reason   string             `json:"reason"`
	}
	if err := c.read(&in); err != nil {
		return nil, err
	}
	p, err := c.h.Acts.Propose(c.ctx, c.own.ID, acts.ProposeInput{Kind: nodes.ProposalKind(in.Kind), Run: in.Run, Task: in.Task,
		Node: in.Node, Stop: in.Stop, Answers: in.Answers, Position: nodes.Switch(in.Position), Spec: in.Spec, Edits: in.Edits, Reason: in.Reason})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"proposal": p.ID, "page": fmt.Sprintf("%s#proposal-%d", c.pageOf(p.Kind, p.Run), p.ID),
		"said": "Nothing changes until the person presses on Reel's page.",
	}, nil
}
