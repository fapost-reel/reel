package git

import (
	"context"
	"fmt"
	"strings"

	yaml "go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/process"
)

// Board is the section board of the project's process file at a commit, false when there is none. It is
// read apart from the process, so that a fault in what it says stops no run.
func (s Source) Board(ctx context.Context, root, commit string) (external.Setup, bool, error) {
	var none external.Setup
	content, found, err := s.committed(ctx, root, commit, process.ProjectPath, external.ErrBoard)
	if err != nil || !found {
		return none, false, err
	}
	file, err := decode(process.ProjectPath, content)
	if err != nil {
		return none, false, err
	}
	declared, found, err := decodeBoard(content)
	if err != nil || !found {
		return none, false, err
	}
	var outside []string
	for name, stage := range file.Stages {
		if stage.Signal != nil {
			outside = append(outside, name)
		}
	}
	setup, err := external.BuildBoard(declared, outside)
	return setup, err == nil, err
}

// decodeBoard reads the section strictly, as decode reads the rest of the file.
func decodeBoard(content []byte) (declared external.DeclaredBoard, found bool, err error) {
	invalid := func(why any) error {
		return fmt.Errorf("%w: %s: %v", external.ErrBoard, external.BoardSection, why)
	}
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			err = invalid(fault)
		}
	}()
	var tree map[string]any
	if err := yaml.Load(content, &tree); err != nil {
		return declared, false, invalid(err)
	}
	section, found := tree["board"]
	if !found {
		return declared, false, nil
	}
	// One among the arguments is a mark that lost its quotes, which BuildBoard says better.
	if at, null := null(section, "board"); null && !strings.Contains(at, ".arguments.") {
		return declared, false, invalid(at + " is null; leave the field out instead")
	}
	var file struct {
		Board external.DeclaredBoard `yaml:"board"`
		Rest  map[string]any         `yaml:",inline"`
	}
	if err := yaml.Load(content, &file, yaml.WithKnownFields()); err != nil {
		return declared, false, invalid(err)
	}
	return file.Board, true, nil
}
