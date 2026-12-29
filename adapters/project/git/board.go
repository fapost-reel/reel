package git

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"slices"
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
	setup, err := external.BuildBoard(declared, outside(file))
	return setup, err == nil, err
}

func outside(file process.File) (names []string) {
	for name, stage := range file.Stages {
		if stage.Signal != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// BoardFile is the process file at a commit, for WithBoard. One that stops the runs is process.ErrInvalid.
func (s Source) BoardFile(ctx context.Context, root, commit string) (external.BoardFile, error) {
	var none external.BoardFile
	content, found, err := s.committed(ctx, root, commit, process.ProjectPath, process.ErrInvalid)
	if err != nil || !found {
		return none, err
	}
	file, err := decode(process.ProjectPath, content)
	if err != nil {
		return none, err
	}
	return external.BoardFile{Content: content, Had: true, Outside: outside(file)}, nil
}

// WithBoard is the file with the section at its end, and the board as it is read back from there. What the file said
// before is kept to the byte and in its meaning, or the error is an external.UnwrittenError.
func (Source) WithBoard(file external.BoardFile, board external.DeclaredBoard) (after []byte, setup external.Setup, err error) {
	defer func() {
		if fault := recover(); fault != nil {
			after, setup, err = nil, external.Setup{}, fmt.Errorf("%w: the section cannot be written: %v", external.ErrBoard, fault)
		}
	}()
	want, err := external.BuildBoard(board, file.Outside)
	if err != nil {
		return nil, external.Setup{}, err
	}
	before := file.Content
	if !file.Had {
		before = []byte("schema: 1\n")
	}
	var was, is map[string]any
	if err := yaml.Load(before, &was); err != nil {
		return nil, external.Setup{}, fmt.Errorf("%w: %s: %w", process.ErrInvalid, process.ProjectPath, err)
	}
	if _, has := was["board"]; has {
		return nil, external.Setup{}, fmt.Errorf("%w: %s describes a board already", external.ErrBoard, process.ProjectPath)
	}
	section, err := yaml.Dump(map[string]external.DeclaredBoard{"board": board})
	if err != nil {
		return nil, external.Setup{}, fmt.Errorf("%w: the section cannot be written: %w", external.ErrBoard, err)
	}
	unwritten := &external.UnwrittenError{Section: string(section)}
	gap := "\n"
	if !bytes.HasSuffix(before, []byte("\n")) {
		gap = "\n\n"
	}
	added := gap + string(section)
	if bytes.Contains(before, []byte("\r\n")) {
		added = strings.ReplaceAll(added, "\n", "\r\n")
	}
	after = append(slices.Clone(before), added...)
	// Read as the default branch will be.
	if _, err := decode(process.ProjectPath, after); err != nil {
		return nil, external.Setup{}, unwritten
	}
	read, found, err := decodeBoard(after)
	if err != nil || !found {
		return nil, external.Setup{}, unwritten
	}
	if setup, err = external.BuildBoard(read, file.Outside); err != nil || setup.Digest != want.Digest {
		return nil, external.Setup{}, unwritten
	}
	if err := yaml.Load(after, &is); err != nil {
		return nil, external.Setup{}, unwritten
	}
	delete(is, "board")
	if !reflect.DeepEqual(was, is) {
		return nil, external.Setup{}, unwritten
	}
	return after, setup, nil
}

func decodeBoard(content []byte) (external.DeclaredBoard, bool, error) {
	var file struct {
		Board external.DeclaredBoard `yaml:"board"`
		Rest  map[string]any         `yaml:",inline"`
	}
	found, err := decodeSection(content, "board", &file, func(why any) error {
		return fmt.Errorf("%w: %s: %v", external.ErrBoard, external.BoardSection, why)
	})
	return file.Board, found, err
}

// decodeSection reads one section strictly, as decode reads the rest of the file. file has a field for the section
// and takes the rest.
func decodeSection(content []byte, name string, file any, invalid func(why any) error) (found bool, err error) {
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			err = invalid(fault)
		}
	}()
	var tree map[string]any
	if err := yaml.Load(content, &tree); err != nil {
		return false, invalid(err)
	}
	section, found := tree[name]
	if !found {
		return false, nil
	}
	// One among the arguments or in a body is a mark that lost its quotes, which BuildBoard says better.
	if at, null := null(section, name); null && !strings.Contains(at, ".arguments.") && !strings.Contains(at, ".body.") {
		return false, invalid(at + " is null; leave the field out instead")
	}
	if err := yaml.Load(content, file, yaml.WithKnownFields()); err != nil {
		return false, invalid(err)
	}
	return true, nil
}
