package acts

import (
	"context"
	"fmt"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
)

// ErrUnanswered refuses answers of which one says nothing.
var ErrUnanswered = fmt.Errorf("%w: give every question an answer", nodes.ErrRefused)

// Answered refuses answers of which one says nothing. That each question has one is the engine's to
// see.
func Answered(list []artifacts.Answer) error {
	for _, a := range list {
		if a.Choice == "" {
			return ErrUnanswered
		}
	}
	return nil
}

// Asked is the digest of the questions a run waits on, whose nodes are made, "" when it waits on
// none. The text is read after the transaction: contents never change.
func Asked(tx nodes.Tx, run nodes.Run, made []nodes.Node) (string, error) {
	if run.Status != nodes.RunWaiting || len(made) == 0 || made[len(made)-1].Output == "" {
		return "", nil
	}
	out, err := tx.Artifact(made[len(made)-1].Output)
	if err != nil || out.Kind != artifacts.Questions {
		return "", err
	}
	return out.Digest, nil
}

// ReadQuestions reads the questions of the digest Asked gave.
func ReadQuestions(ctx context.Context, content nodes.Content, digest string) ([]artifacts.Question, error) {
	if digest == "" {
		return nil, nil
	}
	text, err := content.Get(ctx, digest)
	if err != nil {
		return nil, err
	}
	return artifacts.ParseQuestions(text)
}

// Questions are those of the stop a run waits at.
func (a *Acts) Questions(ctx context.Context, run string) ([]artifacts.Question, error) {
	digest := ""
	err := a.Engine.Store.Read(ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(run)
		if err != nil {
			return err
		}
		made, err := tx.Nodes(r.ID)
		if err != nil {
			return err
		}
		digest, err = Asked(tx, r, made)
		return err
	})
	if err != nil {
		return nil, err
	}
	return ReadQuestions(ctx, a.Engine.Content, digest)
}
