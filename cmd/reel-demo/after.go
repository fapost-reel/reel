package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// What the demo shows of a run after it was cut off and after its pull request was sent.

// cutTwice is a stage under which Reel stopped two times: it was repeated by itself once, and then waits.
// What the first attempt left is kept. Every attempt at work is lost at a start, so this is the first scene.
func (d *demo) cutTwice(r repository) error {
	run, err := d.auto(r, nodes.Free, "water-plan", "Plan the watering by the weather")
	if err != nil {
		return err
	}
	if err := d.stages(run.ID, done(artifacts.Specification, specification)); err != nil {
		return err
	}
	for _, kept := range []bool{true, false} {
		if err := d.attempt(run.ID, nil, "Writing the plan."); err != nil {
			return err
		}
		if kept {
			if err := d.keep(run.ID); err != nil {
				return err
			}
		}
		if err := d.engine.Recover(d.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof {
			return nodes.Proof{ProcessStopped: true, CleanTree: kept}
		}); err != nil {
			return err
		}
	}
	return nil
}

// keep records what the attempt at work has written so far, as Reel does before it puts the files back.
func (d *demo) keep(run string) error {
	patch := "--- a/internal/watering/plan.go\n+++ b/internal/watering/plan.go\n@@ -10,4 +10,9 @@ func Plan(beds []Bed, days []Forecast) []Visit {\n" +
		" \tvar out []Visit\n \tfor _, bed := range beds {\n-\t\tout = append(out, Visit{Bed: bed.Name, Litres: 10})\n" +
		"+\t\tfor _, day := range days {\n+\t\t\t// Rain counts for two days.\n+\t\t\tif day.Rain < bed.Needs && !rainedTheDayBefore(days, day, bed.Needs) && !bed.Covered {\n" +
		"+\t\t\t\tout = append(out, Visit{Bed: bed.Name, Day: day.Date, Litres: bed.Needs - day.Rain})\n+\t\t\t}\n+\t\t}\n \t}\n \treturn out\n"
	digest, err := d.engine.Content.Put(d.ctx, []byte(patch))
	if err != nil {
		return err
	}
	n, err := d.node(run)
	if err != nil {
		return err
	}
	var attempt string
	if err := d.store.Read(d.ctx, func(tx nodes.Tx) error {
		made, err := tx.Attempts(n.ID)
		if err == nil && len(made) == 0 {
			err = nodes.ErrNotFound
		}
		if err == nil {
			attempt = made[len(made)-1].ID
		}
		return err
	}); err != nil {
		return err
	}
	return d.engine.KeepChange(d.ctx, attempt, digest, sentCommit)
}

// notStarted fails before its agent starts, so that no tokens could be spent.
func (d *demo) notStarted(r repository) error {
	run, err := d.auto(r, nodes.Stops, "seed-list", "List the seeds that are left")
	if err != nil {
		return err
	}
	result := failed(executors.Configuration, "nothing was started: no runtime of this name is set up")
	result.Usage = executors.Unused()
	// No agent started, so no model or version of a runtime can be told.
	result.Model, result.RuntimeVersion = "", ""
	return d.attempt(run.ID, result)
}

// leftOpen is a pull request whose checks are red, which Reel stopped leading.
func (d *demo) leftOpen(r repository) error {
	run, err := d.sentToMerge(r, "frost-alarm", "Warn of frost the evening before")
	if err != nil {
		return err
	}
	began := time.Now().UTC().Add(-7 * time.Minute)
	if err := d.engine.SawChecks(d.ctx, run, forge.State{
		Head: sentCommit, Passed: 4, Failed: 2, Pending: 1, Red: []string{"lint", "test (ubuntu-latest)"},
		Took: forge.Span{Began: began, Done: began.Add(90 * time.Second)},
	}); err != nil {
		return err
	}
	return d.engine.Pull(d.ctx, run, false, "2 checks failed: lint, test (ubuntu-latest)")
}

// brokeLater are merged runs: one marked with two defects, one of which has a task, and one whose only mark was
// taken back.
func (d *demo) brokeLater(r repository) error {
	merged := func(id, title string) (string, error) {
		run, err := d.sentToMerge(r, id, title)
		if err != nil {
			return "", err
		}
		if err := d.engine.SawChecks(d.ctx, run, forge.State{Head: sentCommit, Passed: 5}); err != nil {
			return "", err
		}
		return run, d.engine.Pull(d.ctx, run, true, "")
	}
	mark := func(run, text string) (int64, error) {
		if err := d.engine.MarkDefect(d.ctx, run, text); err != nil {
			return 0, err
		}
		var at int64
		err := d.store.Read(d.ctx, func(tx nodes.Tx) error {
			r, err := tx.Run(run)
			if err != nil {
				return err
			}
			_, list, err := nodes.DefectsOf(tx, r)
			if err == nil {
				at = list[len(list)-1].Mark
			}
			return err
		})
		return at, err
	}
	run, err := merged("harvest-journal-by-bed-and-by-year", "Keep a journal of the harvest")
	if err != nil {
		return err
	}
	first, err := mark(run, "the journal of last year is empty for every bed that was renamed since")
	if err != nil {
		return err
	}
	if err := d.task(r, "mend-journal", "Show the harvest of renamed beds", ""); err != nil {
		return err
	}
	if err := d.engine.NameDefectTask(d.ctx, run, first, "", "mend-journal"); err != nil {
		return err
	}
	if _, err := mark(run, "the export counts a harvest twice"); err != nil {
		return err
	}
	if run, err = merged("bed-map", "Draw a map of the beds"); err != nil {
		return err
	}
	only, err := mark(run, "the map is upside down")
	if err != nil {
		return err
	}
	return d.engine.TakeDefectBack(d.ctx, run, only)
}

// sentToMerge carries a run of a new task to its end, with a pull request that Reel is to merge.
func (d *demo) sentToMerge(r repository, id, title string) (string, error) {
	if err := d.engine.SetReach(d.ctx, r.ID, reach.Merge); err != nil {
		return "", err
	}
	run, err := d.auto(r, nodes.Stops, id, title)
	if err != nil {
		return "", err
	}
	if err := d.stages(run.ID, d.rest()...); err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(r.Path), err)
	}
	return run.ID, nil
}
