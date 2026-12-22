package runs

import (
	"context"
	"errors"
	"io/fs"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Waiting says what a run waits for the person to decide.
type Waiting struct {
	Need   string `json:"need"`
	Reason string `json:"reason"`
	// Stage is the stage of the node waited on.
	Stage string `json:"stage"`
	// Node and Stop name the stop, for an action to say what it answers.
	Node string `json:"node"`
	Stop int64  `json:"stop"`
	// Raised is the class the analysis asked for, Higher whether there is a route to start it along.
	Raised    string     `json:"raised"`
	Higher    bool       `json:"higher"`
	Questions []Question `json:"questions"`
	// Error says why the questions cannot be shown.
	Error string `json:"error"`

	// asked is the digest of the questions or of the specification that raised the class, read
	// after the snapshot; project and base say where a route for it is looked for.
	asked, project, base string
}

type Question struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
	Reason      string   `json:"reason"`
}

func loadWaiting(tx nodes.Tx, run nodes.Run, made []nodes.Node) (*Waiting, error) {
	if run.Status != nodes.RunWaiting {
		return nil, nil
	}
	w := &Waiting{Need: string(run.Need), Reason: run.Reason, Questions: []Question{}, project: run.Project, base: run.BaseCommit}
	at, err := stopOf(tx, run)
	if err != nil {
		return nil, err
	}
	w.Node, w.Stop = at.Node, at.Stop
	if len(made) == 0 {
		return w, nil
	}
	last := made[len(made)-1]
	w.Stage = last.Stage
	if run.Need != nodes.NeedAnswer && run.Need != nodes.NeedCircling && run.Need != nodes.NeedClass || last.Output == "" {
		return w, nil
	}
	out, err := tx.Artifact(last.Output)
	if err != nil {
		return nil, err
	}
	want := artifacts.Questions
	if run.Need == nodes.NeedClass {
		want = artifacts.Specification
	}
	if out.Kind == want {
		w.asked = out.Digest
	}
	return w, nil
}

// withContent reads what the stop is about.
func (h *Handler) withContent(ctx context.Context, w *Waiting) *Waiting {
	if w == nil || w.Need != string(nodes.NeedClass) {
		return h.withQuestions(ctx, w)
	}
	if w.asked == "" {
		return w
	}
	content, err := h.Content.Get(ctx, w.asked)
	if err != nil {
		h.Log.Warn("the specification of a run cannot be read", "digest", w.asked, "error", err)
		w.Error = "The specification that raised the class cannot be read."
		return w
	}
	w.Raised = artifacts.RaisedClass(content)
	proc, err := h.Engine.Process(ctx, w.project, w.base)
	if err != nil {
		w.Error = "The process of the project cannot be read, so no run of a higher class can be started."
		return w
	}
	_, w.Higher = proc.Routes[process.Class(w.Raised)]
	return w
}

// withQuestions reads what was asked. A file that cannot be read says so in its place: the run
// waits all the same.
func (h *Handler) withQuestions(ctx context.Context, w *Waiting) *Waiting {
	if w == nil || w.asked == "" {
		return w
	}
	content, err := h.Content.Get(ctx, w.asked)
	var questions []artifacts.Question
	if err == nil {
		questions, err = artifacts.ParseQuestions(content)
	}
	if err != nil {
		h.Log.Warn("the questions of a run cannot be read", "digest", w.asked, "error", err)
		w.Error = "The questions cannot be read: their file was changed on disk or cannot be opened."
		if errors.Is(err, fs.ErrNotExist) {
			w.Error = "The questions cannot be read: their file was removed outside Reel."
		}
		return w
	}
	for _, q := range questions {
		w.Questions = append(w.Questions, Question{ID: q.ID, Text: q.Text, Options: q.Options, Recommended: q.Recommended, Reason: q.Reason})
	}
	return w
}
