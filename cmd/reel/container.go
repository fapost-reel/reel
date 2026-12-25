package main

import (
	"context"
	"errors"

	"github.com/fapost-reel/reel/adapters/container/docker"
	"github.com/fapost-reel/reel/domain/workspace"
)

// newDocker makes the adapter of Docker. A test puts one with no program there, so that no test
// reaches the Docker of this Mac.
var newDocker = docker.New

// stopsBoth is the sandbox whose Alive and Stop reach into the containers too, so that whatever
// stops an attempt stops its processes on this Mac and in the container it used. Nothing else of the
// sandbox changes.
type stopsBoth struct {
	workspace.Sandbox
	containers workspace.Containers
}

// Alive reports whether a process of the attempt runs in either.
func (s stopsBoth) Alive(ctx context.Context, attempt string) (bool, error) {
	inside, err := s.containers.Alive(ctx, attempt)
	if inside || err != nil {
		return inside, err
	}
	return s.Sandbox.Alive(ctx, attempt)
}

// Stop ends the attempt's processes in the container first, while its client still runs, and then
// on this Mac, whatever the first came to. It returns nil only when both did.
func (s stopsBoth) Stop(ctx context.Context, attempt string) error {
	inside := s.containers.Stop(ctx, attempt)
	return errors.Join(inside, s.Sandbox.Stop(ctx, attempt))
}
