package git

import (
	"context"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/fapost-reel/reel/domain/hooks"
)

// Hooks is the project's hooks.File with the files of hooks.Folder at a commit, false when the commit
// has no list. It is read apart from the process, so that a fault here stops no run.
func (s Source) Hooks(ctx context.Context, root, commit string) (hooks.Set, bool, error) {
	var none hooks.Set
	listed, found, err := s.committed(ctx, root, commit, hooks.File, hooks.ErrInvalid)
	if err != nil || !found {
		return none, false, err
	}
	declared, err := decodeHooks(listed)
	if err != nil {
		return none, false, err
	}
	if root, err = s.Copies.Holding(ctx, root, commit); err != nil {
		return none, false, err
	}
	folder, err := list(ctx, root, commit, "--", hooks.Folder)
	if err != nil {
		return none, false, err
	}
	// A link or a file in place of the folder would otherwise leave nothing to list.
	if len(folder) > 0 && folder[0].mode != "040000" {
		return none, false, fmt.Errorf("%w: %s is not a folder; commit the scripts as files in it", hooks.ErrInvalid, hooks.Folder)
	}
	entries, err := list(ctx, root, "-r", commit, "--", hooks.Folder+"/")
	if err != nil {
		return none, false, err
	}
	for _, e := range entries {
		if !e.regular() {
			return none, false, fmt.Errorf("%w: %s is not a regular file; commit the file itself", hooks.ErrInvalid, e.path)
		}
	}
	contents, err := read(ctx, root, entries)
	if err != nil {
		return none, false, err
	}
	files := make([]hooks.Source, 0, len(entries))
	for _, e := range entries {
		if !strings.HasPrefix(e.path, hooks.Folder+"/") {
			continue
		}
		files = append(files, hooks.Source{Path: e.path, Mode: e.mode, Content: contents[e.path]})
	}
	set, err := hooks.Build(declared, files)
	if err != nil {
		return none, false, err
	}
	return set, true, nil
}

// decodeHooks reads the list strictly, as decode reads the process file.
func decodeHooks(content []byte) (declared hooks.Declared, err error) {
	invalid := func(why any) error { return fmt.Errorf("%w: %s: %v", hooks.ErrInvalid, hooks.File, why) }
	// The file is a repository's: a fault of the library on it must not end the daemon.
	defer func() {
		if fault := recover(); fault != nil {
			err = invalid(fault)
		}
	}()
	var tree any
	if err := yaml.Load(content, &tree); err != nil {
		return declared, invalid(err)
	}
	if at, found := null(tree, ""); found {
		if at == "" {
			at = "the document"
		}
		return declared, invalid(at + " is null; leave the field out instead")
	}
	if err := yaml.Load(content, &declared, yaml.WithKnownFields()); err != nil {
		return declared, invalid(err)
	}
	return declared, nil
}
