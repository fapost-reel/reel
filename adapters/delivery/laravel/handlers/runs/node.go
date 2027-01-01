package runs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// textShown is how much of an artifact the page gets.
const textShown = 200 << 10

// Node is the node the page looks at.
type Node struct {
	ID                 string     `json:"id"`
	Stage              string     `json:"stage"`
	Status             string     `json:"status"`
	From               string     `json:"from"`
	Inputs             []Artifact `json:"inputs"`
	Output             *Artifact  `json:"output"`
	Executor           Executor   `json:"executor"`
	InstructionVersion string     `json:"instructionVersion"`
	MaxAttempts        int        `json:"maxAttempts"`
	Attempts           []Attempt  `json:"attempts"`
	Sums               []Sum      `json:"sums"`
	Discuss            *Discuss   `json:"discuss"`
}

type Artifact struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
	Text   string `json:"text"`
	// Error says why there is no text.
	Error     string `json:"error"`
	Truncated bool   `json:"truncated"`
	// Binary says that the bytes are not UTF-8 and are not shown.
	Binary bool `json:"binary"`
	// Gone says that the file is not there, rather than not what it was.
	Gone bool `json:"gone"`
	// Pull is what a pull request artifact says, when it is in its form: its address becomes a link.
	Pull *Pull `json:"pull"`
}

// Pull is where the ship stage sent the work.
type Pull struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	// Local says that the branch is in the project's own repository and nothing was sent.
	Local bool `json:"local"`
	// LeftOut are new files that were not sent.
	LeftOut []string `json:"leftOut"`
	Version Version  `json:"version"`
}

type Executor struct {
	Runtime  string `json:"runtime"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type Attempt struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Status string `json:"status"`
	// Requested is what was asked for; Model and RuntimeVersion are what ran.
	Requested      Executor `json:"requested"`
	Model          string   `json:"model"`
	RuntimeVersion string   `json:"runtimeVersion"`
	Failure        *Failure `json:"failure"`
	// Unfinished is the change that was kept of an attempt before its files were put back; without a
	// digest the files differed in nothing from the run's base commit.
	Unfinished *Artifact `json:"unfinished"`
}

type Failure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// loadNode takes the node asked for, or the newest of the run.
func loadNode(tx nodes.Tx, run loaded, id string) (*Node, error) {
	var n *nodes.Node
	for i := range run.nodes {
		if id == "" || run.nodes[i].ID == id {
			n = &run.nodes[i]
		}
	}
	if n == nil {
		if id == "" {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: the run has no such node", nodes.ErrNotFound)
	}
	out := &Node{
		ID: n.ID, Stage: n.Stage, Status: run.shown(*n), From: n.From, Inputs: []Artifact{},
		Executor: Executor(n.Executor), InstructionVersion: n.InstructionVersion, MaxAttempts: n.MaxAttempts,
		Attempts: []Attempt{}, Sums: sums(run.attempts[n.ID], run.observations),
	}
	for _, a := range run.attempts[n.ID] {
		attempt := Attempt{
			ID: a.ID, Number: a.Number, Status: string(a.Status), Requested: Executor(a.Requested),
			Model: a.Model, RuntimeVersion: a.RuntimeVersion,
		}
		if a.Failure.Kind != "" {
			attempt.Failure = &Failure{Kind: string(a.Failure.Kind), Message: a.Failure.Message}
		}
		digest, _, kept, err := nodes.KeptChange(tx, run.ID, a.ID)
		if err != nil {
			return nil, err
		}
		if kept {
			attempt.Unfinished = &Artifact{Digest: digest}
		}
		out.Attempts = append(out.Attempts, attempt)
	}
	var err error
	if out.Discuss, err = talksOf(tx, run, n.ID); err != nil {
		return nil, err
	}
	artifact := func(id string) (Artifact, error) {
		e, err := tx.Artifact(id)
		return Artifact{ID: e.ID, Kind: string(e.Kind), Digest: e.Digest, Size: e.Size}, err
	}
	for _, id := range n.Inputs {
		a, err := artifact(id)
		if err != nil {
			return nil, err
		}
		out.Inputs = append(out.Inputs, a)
	}
	if n.Output != "" {
		a, err := artifact(n.Output)
		if err != nil {
			return nil, err
		}
		out.Output = &a
	}
	return out, nil
}

// withTexts reads the contents of a node's artifacts. One that cannot be read says so in its
// place; the rest of the page stands.
func (h *Handler) withTexts(ctx context.Context, n *Node) *Node {
	if n == nil {
		return nil
	}
	for i := range n.Inputs {
		h.readText(ctx, &n.Inputs[i])
	}
	if n.Output != nil {
		h.readText(ctx, n.Output)
	}
	for _, a := range n.Attempts {
		u := a.Unfinished
		if u == nil || u.Digest == "" {
			continue
		}
		h.readText(ctx, u)
		// What readText says is of an input a stage received, which this is not.
		if u.Error != "" {
			u.Error = "The file of this change was removed or changed outside Reel, so it is not shown."
		}
	}
	return n
}

func (h *Handler) readText(ctx context.Context, a *Artifact) {
	content, err := h.Content.Get(ctx, a.Digest)
	switch {
	case err != nil:
		h.Log.Warn("an artifact cannot be read", "artifact", a.ID, "error", err)
		a.Gone = errors.Is(err, fs.ErrNotExist)
		what := "It was changed on disk or cannot be read"
		if a.Gone {
			what = "It was removed outside Reel"
		}
		a.Error = what + ", so its text is not shown. The run keeps its record of what the stage received."
	// Checked here: JSON would quietly replace bytes that are not text.
	case !utf8.Valid(content):
		a.Binary = true
	default:
		if len(content) > textShown {
			end := textShown
			for !utf8.RuneStart(content[end]) {
				end--
			}
			content, a.Truncated = content[:end], true
		}
		a.Text = string(content)
		if a.Kind == string(artifacts.PullRequest) && !a.Truncated {
			if p, err := artifacts.ParsePullRequest(content); err == nil {
				a.Pull = &Pull{URL: p.URL, Number: p.Number, Branch: p.Branch, Commit: p.Commit, Local: p.Local, LeftOut: p.LeftOut, Version: Version(p.Version)}
			}
		}
	}
}
