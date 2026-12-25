package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fapost-reel/reel/domain/workspace"
)

func TestTheContainerHasToSeeThatVeryTree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, placed := range []bool{true, false} {
		f := newFake(t)
		d := f.docker()
		rel, name := "shop", "index"
		if placed {
			rel, name = placedTree, "reel-probe"
		}
		folder, box := f.tree(d, rel)
		if err := d.Sees(ctx, box, folder, placed); err != nil {
			t.Errorf("placed %v: %v", placed, err)
		}
		// The container reads another copy under the same name.
		other := real(t)
		put(t, filepath.Join(other, filepath.FromSlash(rel), ".git", name), "another copy")
		f.set("share", other)
		if err := d.Sees(ctx, box, folder, placed); !errors.Is(err, workspace.ErrOtherCode) {
			t.Errorf("placed %v, another copy: %v", placed, err)
		}
		if err := os.Remove(filepath.Join(other, filepath.FromSlash(rel), ".git", name)); err != nil {
			t.Fatal(err)
		}
		if err := d.Sees(ctx, box, folder, placed); !errors.Is(err, workspace.ErrOtherCode) {
			t.Errorf("placed %v, no file there: %v", placed, err)
		}
		f.set("share", f.share)
		f.box(boxID, described{state: "paused"})
		if err := d.Sees(ctx, box, folder, placed); !errors.Is(err, workspace.ErrDockerSilent) {
			t.Errorf("placed %v, paused: %v", placed, err)
		}
		f.box(boxID, described{})
		// A link in place of the file is not followed.
		at := filepath.Join(folder, ".git", name)
		if err := errors.Join(os.Rename(at, at+".real"), os.Symlink(at+".real", at)); err != nil {
			t.Fatal(err)
		}
		if err := d.Sees(ctx, box, folder, placed); !errors.Is(err, workspace.ErrOtherCode) {
			t.Errorf("placed %v, a link: %v", placed, err)
		}
	}
}
