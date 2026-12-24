package nodes_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/tracker"
)

const cardWords = "The card's own words."

func cardOf(text string) *tracker.Card {
	c := tracker.CardOf(tracker.Issue{Number: "SRD-12", Title: "Fix the login", Text: text}, time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC))
	return &c
}

func (h *harness) published(task string) (out []artifacts.Envelope) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) {
		out, err = tx.Artifacts(h.project, task)
		return err
	}))
	return out
}

func (h *harness) cards(task string) (out []artifacts.Envelope) {
	for _, a := range h.published(task) {
		if a.Kind == artifacts.Issue {
			out = append(out, a)
		}
	}
	return out
}

// The card is an artifact beside the brief: it is no brief, changes none, and no process can name it.
func TestACardIsKeptBesideTheBrief(t *testing.T) {
	h := newHarness(t, nodes.Off)
	task := newTask("SRD-12-login")
	task.Card = cardOf(cardWords)
	h.must(h.engine.CreateTask(h.ctx, h.project, task))
	got := h.cards(task.ID)
	if len(got) != 1 || got[0].Producer.Actor != journal.Reel || len(got[0].Inputs) != 0 {
		t.Fatalf("%+v", got)
	}
	content, err := h.engine.Content.Get(h.ctx, got[0].Digest)
	h.must(err)
	if !bytes.Equal(content, task.Card.Encode()) {
		t.Errorf("%s", content)
	}
	if brief := string(h.files[task.ID].Brief); strings.Contains(brief, cardWords) {
		t.Errorf("%q", brief)
	}
	if artifacts.Issue.Known() {
		t.Error("a process can name the card")
	}
	plain := newTask("b")
	h.must(h.engine.CreateTask(h.ctx, h.project, plain))
	if got := h.cards("b"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	// A card with a key is not kept, and the task is created all the same.
	secret := newTask("SRD-12-key")
	secret.Card = cardOf("Use gh" + "p_" + strings.Repeat("aB3d", 10))
	h.must(h.engine.CreateTask(h.ctx, h.project, secret))
	if got := h.cards(secret.ID); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

// full is a disk that takes nothing.
type full struct{ contents }

func (full) Put(context.Context, []byte) (string, error) { return "", errors.New("the disk is full") }

// noCard is a database that takes everything but a card.
type noCard struct{ nodes.Store }

type refusingCard struct{ nodes.Tx }

func (s noCard) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	return s.Store.Write(ctx, func(tx nodes.Tx) error { return fn(refusingCard{tx}) })
}

func (t refusingCard) InsertArtifact(a artifacts.Envelope) error {
	if a.Kind == artifacts.Issue {
		return errors.New("the database is locked")
	}
	return t.Tx.InsertArtifact(a)
}

func TestACardThatCannotBeKept(t *testing.T) {
	// The content is put before the folder: nothing is left.
	h := newHarness(t, nodes.Off)
	h.engine.Content = full{contents{}}
	task := newTask("SRD-12-login")
	task.Card = cardOf(cardWords)
	err := h.engine.CreateTask(h.ctx, h.project, task)
	if err == nil || errors.Is(err, nodes.ErrTaskSaved) || len(h.files) != 0 {
		t.Errorf("%v %v", err, h.files)
	}
	// A failure after the folder is made is said as one.
	h = newHarness(t, nodes.Off)
	h.engine.Store = noCard{h.store}
	err = h.engine.CreateTask(h.ctx, h.project, task)
	if !errors.Is(err, nodes.ErrTaskSaved) || len(h.files) != 1 {
		t.Errorf("%v %v", err, h.files)
	}
}
