package sqlite

import (
	"encoding/json"
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// What a column holds as JSON is read for as long as the database lives, and a frozen row cannot be
// migrated. So the shapes here have names of their own, apart from the code's, and a version: a
// version this code does not know is not read.
const storedSchema = 1

type storedRoute struct {
	NoKnowledge bool   `json:"no_knowledge,omitempty"`
	Schema      int    `json:"schema"`
	Class       string `json:"class"`
	// Depth is absent from a full route, as from every route kept before there was a depth.
	Depth   string        `json:"depth,omitempty"`
	Version string        `json:"version"`
	Stages  []storedStage `json:"stages"`
	// ReReview is absent from a route without repairs, as from every route kept before there were any.
	ReReview *storedStage `json:"re_review,omitempty"`
	// External is absent from a route that ends in Reel, as from every route kept before.
	External []storedExternal `json:"external,omitempty"`
}

type storedExternal struct {
	Name   string `json:"name"`
	Signal string `json:"signal"`
}

type storedStage struct {
	Name               string         `json:"name"`
	Inputs             []string       `json:"inputs"`
	Output             string         `json:"output"`
	MaxAttempts        int            `json:"max_attempts"`
	Executor           storedExecutor `json:"executor"`
	InstructionVersion string         `json:"instruction_version"`
	ActsOutside        bool           `json:"acts_outside"`
	Checks             bool           `json:"checks,omitempty"`
	Evidence           bool           `json:"evidence,omitempty"`
	Stacks             bool           `json:"stacks,omitempty"`
	Inert              bool           `json:"inert,omitempty"`
	Access             bool           `json:"access,omitempty"`
	Covers             bool           `json:"covers,omitempty"`
	Proves             bool           `json:"proves,omitempty"`
	Carries            bool           `json:"carries,omitempty"`
	Place              bool           `json:"place,omitempty"`
	Compares           bool           `json:"compares,omitempty"`
	Grounds            bool           `json:"grounds,omitempty"`
	Named              bool           `json:"named,omitempty"`
	Hooks              bool           `json:"hooks,omitempty"`
	Settles            bool           `json:"settles,omitempty"`
	Knowledge          bool           `json:"knowledge,omitempty"`
}

type storedExecutor struct {
	Runtime  string `json:"runtime"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type storedList struct {
	Schema int      `json:"schema"`
	Items  []string `json:"items"`
}

type storedTrackers struct {
	Schema int             `json:"schema"`
	Items  []storedTracker `json:"items"`
}

type storedTracker struct {
	Address string `json:"address"`
	As      string `json:"as"`
}

func encodeTrackers(trackers []nodes.TrackerToken) string {
	out := storedTrackers{Schema: storedSchema, Items: []storedTracker{}}
	for _, t := range trackers {
		out.Items = append(out.Items, storedTracker(t))
	}
	return encode(out)
}

func decodeTrackers(column string) (trackers []nodes.TrackerToken, err error) {
	var in storedTrackers
	err = decode(column, &in)
	for _, t := range in.Items {
		trackers = append(trackers, nodes.TrackerToken(t))
	}
	return trackers, err
}

// encode writes one of the shapes above. None of them can fail to encode.
func encode(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func decode(column string, into any) error {
	var head struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal([]byte(column), &head); err != nil {
		return err
	}
	if head.Schema != storedSchema {
		return fmt.Errorf("sqlite: a stored value has the unknown schema version %d", head.Schema)
	}
	return json.Unmarshal([]byte(column), into)
}

func encodeList(items []string) string { return encode(storedList{storedSchema, items}) }

func decodeList(column string) ([]string, error) {
	var l storedList
	err := decode(column, &l)
	return l.Items, err
}

func encodeRoute(r process.Route) string {
	out := storedRoute{Schema: storedSchema, Class: string(r.Class), Depth: string(r.Depth), Version: r.Version, NoKnowledge: r.NoKnowledge}
	for _, s := range r.Stages {
		out.Stages = append(out.Stages, stageStored(s))
	}
	if r.HasReReview() {
		again := stageStored(r.ReReview)
		out.ReReview = &again
	}
	for _, s := range r.External {
		out.External = append(out.External, storedExternal{s.Name, string(s.Signal)})
	}
	return encode(out)
}

func stageStored(s process.Stage) storedStage {
	var inputs []string
	for _, in := range s.Inputs {
		inputs = append(inputs, string(in))
	}
	return storedStage{
		Name: s.Name, Inputs: inputs, Output: string(s.Output), MaxAttempts: s.MaxAttempts,
		Executor:           storedExecutor{s.Executor.Runtime, s.Executor.Provider, s.Executor.Model},
		InstructionVersion: s.InstructionVersion, ActsOutside: s.ActsOutside, Checks: s.Checks, Evidence: s.Evidence, Stacks: s.Stacks, Inert: s.Inert, Access: s.Access, Covers: s.Covers, Proves: s.Proves, Carries: s.Carries, Place: s.Place, Compares: s.Compares, Grounds: s.Grounds, Named: s.Named, Hooks: s.Hooks,
		Settles: s.Settles, Knowledge: s.Knowledge,
	}
}

func decodeRoute(column string) (process.Route, error) {
	var in storedRoute
	if err := decode(column, &in); err != nil {
		return process.Route{}, err
	}
	r := process.Route{Class: process.Class(in.Class), Depth: process.Depth(in.Depth), Version: in.Version, NoKnowledge: in.NoKnowledge}
	for _, s := range in.Stages {
		r.Stages = append(r.Stages, s.stage())
	}
	if in.ReReview != nil {
		r.ReReview = in.ReReview.stage()
	}
	for _, s := range in.External {
		r.External = append(r.External, external.Stage{Name: s.Name, Signal: external.Signal(s.Signal)})
	}
	return r, nil
}

func (s storedStage) stage() process.Stage {
	var inputs []artifacts.Kind
	for _, kind := range s.Inputs {
		inputs = append(inputs, artifacts.Kind(kind))
	}
	return process.Stage{
		Name: s.Name, Inputs: inputs, Output: artifacts.Kind(s.Output), MaxAttempts: s.MaxAttempts,
		Executor:           executors.Executor{Runtime: s.Executor.Runtime, Provider: s.Executor.Provider, Model: s.Executor.Model},
		InstructionVersion: s.InstructionVersion, ActsOutside: s.ActsOutside, Checks: s.Checks, Evidence: s.Evidence, Stacks: s.Stacks, Inert: s.Inert, Access: s.Access, Covers: s.Covers, Proves: s.Proves, Carries: s.Carries, Place: s.Place, Compares: s.Compares, Grounds: s.Grounds, Named: s.Named, Hooks: s.Hooks,
		Settles: s.Settles, Knowledge: s.Knowledge,
	}
}
