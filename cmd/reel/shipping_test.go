package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/nodes/nodestest"
)

// The stage that sends asks right before it pushes whether the project is still trusted.
func TestTheStageThatSendsAsksWhetherTheProjectIsTrusted(t *testing.T) {
	ctx, store := context.Background(), &nodestest.Memory{}
	if err := store.Write(ctx, func(tx nodes.Tx) error {
		if err := tx.InsertProject(nodes.Project{ID: "p", Path: "/work/p", Trust: nodes.TrustNo}); err != nil {
			return err
		}
		return tx.InsertRun(nodes.Run{ID: "r", Project: "p", Task: "a", Status: nodes.RunRunning})
	}); err != nil {
		t.Fatal(err)
	}
	s := newStarter(&nodes.Engine{Store: store}, t.TempDir(), &machine{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, _, _, err := s.shipping.Sending(ctx, "r"); !errors.Is(err, nodes.ErrUntrusted) {
		t.Errorf("%v", err)
	}
}
