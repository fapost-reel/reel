package runs

import (
	"context"
	"errors"
	"io/fs"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Waiting says what a run waits for the person to decide.
type Waiting struct {
	Need   string `json:"need"`
	Reason string `json:"reason"`
	// Stage is the stage of the node waited on.
	Stage     string     `json:"stage"`
	Questions []Question `json:"questions"`
	// Error says why the questions cannot be shown.
	Error string `json:"error"`

	// asked is the digest of the questions artifact, read after the snapshot.
	asked string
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
	w := &Waiting{Need: string(run.Need), Reason: run.Reason, Questions: []Question{}}
	if len(made) == 0 {
		return w, nil
	}
	last := made[len(made)-1]
	w.Stage = last.Stage
	if run.Need != nodes.NeedAnswer && run.Need != nodes.NeedCircling || last.Output == "" {
		return w, nil
	}
	out, err := tx.Artifact(last.Output)
	if err != nil {
		return nil, err
	}
	if out.Kind == artifacts.Questions {
		w.asked = out.Digest
	}
	return w, nil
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
