// Package artifacts holds what stages exchange: a result, its envelope and the check of its form.
package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
)

// Kind is what an artifact is.
type Kind string

const (
	Brief         Kind = "brief"
	Specification Kind = "specification"
	Change        Kind = "change"
	Verification  Kind = "verification"
	Knowledge     Kind = "knowledge"
	// PullRequest is where the ship stage sent the work.
	PullRequest Kind = "pull_request"
	// Discovery is what a task of T3 found out, Design what is built once a person said yes to it.
	Discovery Kind = "discovery"
	Design    Kind = "design"
	Plan      Kind = "plan"
	PlanCheck Kind = "plan_check"
	Review    Kind = "review"
	// Questions is what a stage writes instead of its output when it needs a decision, and Answers
	// is the decision.
	Questions Kind = "questions"
	Answers   Kind = "answers"
	// Findings is what review found so far. Reel writes it, and no stage does.
	Findings Kind = "findings"
	// Classification is the risk class of a task and why, the first thing done for one without.
	Classification Kind = "classification"
	// Refusal is what Reel writes instead of a stage's output when a script of the project refused.
	Refusal Kind = "refusal"
	// Alternatives are the ways there are to the goal of a task of T4.
	Alternatives Kind = "alternatives"
	// Issue is the card of the tracker's issue as it was read for a task. Reel writes it. It is not
	// Known on purpose: no process can name it, so it never reaches a stage.
	Issue Kind = "issue"
	// Release is what a run that prepares a release is told, written by Reel at its start.
	Release Kind = "release"
	// Conflict is written by Reel for a run that resolves a conflict of its pull request with its base.
	Conflict Kind = "conflict"
)

// SchemaVersion is the version of the forms Check knows.
const SchemaVersion = 1

// Producer says who made an artifact. Node and Attempt are empty when no stage did.
type Producer struct {
	Actor         journal.Actor
	Node, Attempt string
}

// IsDigest reports whether s has the form of a digest.
func IsDigest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == sha256.Size && s == strings.ToLower(s)
}

// Envelope describes a published artifact. The content lives elsewhere, under Digest.
type Envelope struct {
	ID, Project, Task string
	Kind              Kind
	SchemaVersion     int
	Producer          Producer
	Inputs            []string
	Digest            string
	Size              int64
	CreatedAt         time.Time
}

// Digest is the name of a content: its SHA-256 in hex.
func Digest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// Known reports whether k is one of the kinds.
func (k Kind) Known() bool {
	return slices.Contains([]Kind{Brief, Discovery, Design, Specification, Plan, PlanCheck, Change, Review, Verification, Knowledge, PullRequest, Questions, Answers, Findings, Classification, Refusal, Alternatives, Release, Conflict}, k)
}
