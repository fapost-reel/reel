package nodes

import (
	"context"
	"errors"
	"fmt"
)

// ErrElsewhere says that the other Reel on this Mac keeps a project from this one. It comes with
// ErrRefused and the other line's words.
var ErrElsewhere = errors.New("nodes: the other Reel on this Mac has the project")

// elsewhere is why the other line keeps a project from this one, in its words.
type elsewhere string

func (w elsewhere) Error() string        { return string(w) }
func (w elsewhere) Is(target error) bool { return target == ErrElsewhere }

// Elsewhere is what MayAdd and MayDrive of an Engine answer with.
func Elsewhere(why string) error { return elsewhere(why) }

// Drivable says why the autopilot may not work on the project in this folder, nil when it may.
func (e *Engine) Drivable(ctx context.Context, path string) error {
	return notTaken(ctx, e.MayDrive, path)
}

// Addable says why this Reel may not take the folder up as a project, nil when it may.
func (e *Engine) Addable(ctx context.Context, path string) error {
	return notTaken(ctx, e.MayAdd, path)
}

func notTaken(ctx context.Context, may func(context.Context, string) error, path string) error {
	if may == nil {
		return nil
	}
	if err := may(ctx, path); err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return nil
}
