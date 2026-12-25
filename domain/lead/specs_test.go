package lead_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/jigformat"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/process/processtest"
)

// speccing reads the specification whose spec.md is the commit's name.
type speccing struct{ *processtest.Source }

func (speccing) Specs(_ context.Context, _, commit string) ([]jigformat.SpecFiles, error) {
	return []jigformat.SpecFiles{{ID: "s", Spec: []byte(commit)}}, nil
}

func specsLeader(w *publishing) *lead.Leader {
	l := w.publisherLeader()
	l.Engine.Source = speccing{w.source}
	return l
}

func (w *publishing) readSpecs(t *testing.T, ctx context.Context) lead.Specs {
	t.Helper()
	read, err := specsLeader(w).ReadSpecs(ctx, w.project)
	w.must(err)
	if len(read.Files) != 1 || string(read.Files[0].Spec) != read.Commit {
		t.Errorf("%+v", read)
	}
	return read
}

// The specifications are read from the default branch as the forge has it now.
func TestSpecsOfTheFreshMain(t *testing.T) {
	w := newPublishing(t)
	w.bases = &bases{commit: moved}
	if read := w.readSpecs(t, w.ctx); read.Stale || read.Why != "" || read.Commit != moved {
		t.Errorf("%+v", read)
	}
}

// A silent forge leaves the main branch as it was last seen, and said to be so; one that hangs is
// waited for a minute and no longer.
func TestSpecsOfASilentForge(t *testing.T) {
	w := newPublishing(t)
	w.bases = &bases{commit: moved, err: fault{executors.Network}}
	if read := w.readSpecs(t, w.ctx); !read.Stale || read.Why == "" || read.Commit != base {
		t.Errorf("%+v", read)
	}
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.bases = &bases{commit: moved, slow: root}
		ctx, cancel := context.WithTimeout(w.ctx, 10*time.Minute)
		defer cancel()
		from := time.Now()
		read := w.readSpecs(t, ctx)
		if took := time.Since(from); took != time.Minute || !read.Stale || read.Why != "the default branch was not fetched within a minute" {
			t.Errorf("took %s: %+v", took, read)
		}
	})
}
