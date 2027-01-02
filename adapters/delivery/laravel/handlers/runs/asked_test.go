package runs_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

// readingRepairs is the environment of shipping whose route has a reader of repairs, as Reel's own does.
func readingRepairs(t *testing.T) (*reeltest.Env, *machine) {
	t.Helper()
	e, m := shipping(t, reach.Merge)
	gated := processtest.Gated()
	source := e.Engine.Source.(*processtest.Source)
	route := source.Proc.Routes[process.T1]
	route.ReReview = gated.Routes[process.T1].ReReview
	source.Proc.Routes[process.T1] = route
	source.Proc.Instructions[route.ReReview.InstructionVersion] = gated.Instructions[route.ReReview.InstructionVersion]
	return e, m
}

// resolutionOf takes up the conflict of a run whose request waits to be merged.
func resolutionOf(e *reeltest.Env, r nodes.Run, commit string) nodes.Run {
	e.Helper()
	line := func(to string) string {
		return "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-(\n+" + to + "\n"
	}
	seen, err := e.Engine.MayResolve(e.Ctx, r.ID)
	e.Must(err)
	next, err := e.Engine.Resolve(e.Ctx, seen, artifacts.ConflictContent{Branch: "b", Into: "main", Commit: commit, Main: strings.Repeat("2", 40),
		Parted: strings.Repeat("3", 40), Number: 2, URL: "https://example.invalid/pull/2", Files: []artifacts.ConflictFile{{Path: "a.go", Kind: "content"}},
		Both: []artifacts.BothChanged{{Path: "a.go", Task: line("(("), Main: line("()")}}}, "/work/trees/resolving", nodes.Begun{Level: reach.Merge})
	e.Must(err)
	return next
}

// resolved is a change of the tree whose report says what was kept.
func resolved(e *reeltest.Env, tree, kept string) []byte {
	e.Helper()
	content, err := artifacts.EncodeChange(artifacts.ChangeContent{Summary: "## Conflicts\n" + kept + "\n",
		Base: strings.Repeat("0", 40), Tree: strings.Repeat(tree, 40), Patch: "diff --git a/a.go b/a.go\n+" + tree + "\n"})
	e.Must(err)
	return content
}

// The question about the merge of a resolution says that there was a conflict and what was kept of each
// file, by the last report: a repair writes another.
func TestTheMergeQuestionNamesTheConflict(t *testing.T) {
	t.Parallel()
	e, _ := readingRepairs(t)
	commit, second := strings.Repeat("0", 40), strings.Repeat("1", 40)
	first := shippedForMerge(e, "a", commit)
	next := resolutionOf(e, first, commit)
	e.Finish(e.Claim(next.ID).ID, artifacts.Change, resolved(e, "1", "- a.go | nothing | the first try"))
	// The count of Reel has a finding of its own, on which this reading sends the change back.
	reviewed(e, next.ID, nil, "F1 | not repaired | an edit is lost")
	const kept = "- a.go | its <b>edit</b> | the task's edit"
	last := resolved(e, "2", kept)
	e.Finish(e.Claim(next.ID).ID, artifacts.Change, last)
	reviewed(e, next.ID, nil, "F1 | repaired | it is back")
	done(e, next.ID, "result: passed")
	e.Finish(e.Claim(next.ID).ID, artifacts.Knowledge, last)
	pull, err := artifacts.EncodePullRequest(artifacts.PullRequestContent{Branch: "b", Commit: second, URL: "https://example.invalid/pull/2", Number: 2})
	e.Must(err)
	e.Finish(e.Claim(next.ID).ID, artifacts.PullRequest, pull)
	e.Must(e.Engine.AskMerge(e.Ctx, next.ID, second))

	var run struct {
		Asked *struct {
			Commit   string
			Conflict bool
			Kept     []string
		}
	}
	page := e.Get("/projects/" + e.Project.ID + "/runs/" + next.ID)
	page.Prop(e, "run", &run)
	if got := run.Asked; got == nil || got.Commit != second || !got.Conflict || !slices.Equal(got.Kept, []string{kept}) {
		t.Errorf("%+v", got)
	}

	// A report that cannot be read leaves the question naming the conflict.
	var asked *runs.Asked
	var sent string
	e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
		r, err := tx.Run(next.ID)
		if err == nil {
			asked, sent, err = runs.ReadAsked(tx, r, time.Now())
		}
		return err
	}))
	runs.FillAsked(e.Ctx, unread{e.Engine.Content}, slog.New(slog.DiscardHandler), next.ID, asked, sent)
	if !asked.Conflict || len(asked.Kept) != 0 {
		t.Errorf("unread: %+v", asked)
	}
}

// unread is a store of contents that gives none.
type unread struct{ nodes.Content }

func (unread) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("the file is gone")
}

// Before "Send" the page is told that a conflict would be resolved, and of a run that resolves one that
// it does, whose commit goes into the request that is open.
func TestThePreviewSaysWhoResolvesAConflict(t *testing.T) {
	t.Parallel()
	e, m := readingRepairs(t)
	m.preview = forge.Preview{Branch: "b", Title: "t", Digest: yes}
	type said struct{ Resolves, Resolving bool }
	ask := func(r nodes.Run) (got said) {
		e.Helper()
		page := e.Get("/projects/" + e.Project.ID + "/runs/" + r.ID + "/preview")
		if err := json.Unmarshal([]byte(page.HTML), &got); err != nil {
			t.Fatalf("%d %s", page.Status, page.HTML)
		}
		return got
	}
	commit := strings.Repeat("0", 40)
	waiting := toShip(e, "b")
	if got := ask(waiting); got != (said{Resolves: true}) {
		t.Errorf("at the level merge: %+v", got)
	}
	// The autopilot's may be merged with no question: nothing is promised of it here.
	mode := func(m nodes.Mode) {
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error {
			r, err := tx.Run(waiting.ID)
			if err != nil {
				return err
			}
			r.Mode = m
			return tx.UpdateRun(r)
		}))
	}
	mode(nodes.AutopilotFree)
	if got := ask(waiting); got != (said{}) {
		t.Errorf("of the autopilot: %+v", got)
	}
	mode(nodes.Manual)
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.PullRequest))
	if got := ask(waiting); got != (said{}) {
		t.Errorf("below it: %+v", got)
	}
	e.Must(e.Engine.Cancel(e.Ctx, waiting.ID, "no"))
	e.Must(e.Engine.SetReach(e.Ctx, e.Project.ID, reach.Merge))
	next := resolutionOf(e, shippedForMerge(e, "a", commit), commit)
	if got := ask(next); got != (said{Resolving: true}) {
		t.Errorf("of a resolving run: %+v", got)
	}
}
