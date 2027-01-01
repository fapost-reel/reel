package nodes

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
)

// A defect is something broken, found after a run's pull request was merged, that a person says the
// run brought. It is not a breakage, which is a red check that holds a run. The records are decisions
// of the run, which only add, so a mark taken back stays in the history. A mark is named by the
// number of its decision, and the records that follow it begin their reason with that number.
const (
	defectDecision     = "defect"
	defectTaskDecision = "defect_task"

	defectMarked    = "marked"
	defectTakenBack = "taken_back"
)

// Defect is one mark of a run.
type Defect struct {
	// Mark is the number that names it, Text what broke, in the person's words.
	Mark int64
	Text string
	By   journal.Actor
	At   time.Time
	// TakenBack is when the mark was withdrawn, nil while it stands. One withdrawn is no defect.
	TakenBack *time.Time
	// Task is the newest task filed to mend it, nil where none was.
	Task *DefectTask
}

// DefectTask is a task filed to mend a defect, as it stands.
type DefectTask struct {
	Task string
	// Run is the newest run of the task, "" while it has none.
	Run string
	// Merged says that the pull request of a run of the task is merged, Open that its newest run is not
	// finished.
	Open, Merged bool
}

// DefectsOf are the marks of a run, the taken back ones among them, the oldest first. merged says that
// its pull request is merged: only such a run takes a mark, and one without a mark is not said to have
// no defect.
func DefectsOf(tx Tx, run Run) (merged bool, list []Defect, err error) {
	if _, merged, err = eventOf(tx, run.ID, PullMerged); err != nil || !merged {
		return false, nil, err
	}
	said, err := tx.Decisions(run.ID)
	if err != nil {
		return false, nil, err
	}
	at := map[int64]int{}
	for _, d := range said {
		switch d.Kind {
		case defectDecision:
			if d.Choice == defectMarked {
				at[d.Seq] = len(list)
				list = append(list, Defect{Mark: d.Seq, Text: d.Reason, By: d.By, At: d.At})
				continue
			}
			if i, found := at[markOf(d.Reason)]; found {
				list[i].TakenBack = &d.At
			}
		case defectTaskDecision:
			if i, found := at[markOf(d.Reason)]; found {
				list[i].Task = &DefectTask{Task: d.Choice}
			}
		}
	}
	for _, d := range list {
		if t := d.Task; t != nil {
			if t.Run, t.Open, t.Merged, err = standingOf(tx, run.Project, t.Task); err != nil {
				return false, nil, err
			}
		}
	}
	return true, list, nil
}

// markOf is the mark a following record is of.
func markOf(reason string) int64 {
	number, _, _ := strings.Cut(reason, " ")
	n, _ := strconv.ParseInt(number, 10, 64)
	return n
}

// following is the reason of a record that follows a mark.
func following(d Defect) string { return strconv.FormatInt(d.Mark, 10) + " " + d.Text }

func notAPersons() error {
	return fmt.Errorf("%w: only a person marks what a run broke, on Reel's page", ErrRefused)
}

// mergedFor is the run and its marks, refused where its pull request is not known to be merged.
func mergedFor(tx Tx, id string) (Run, []Defect, error) {
	r, err := tx.Run(id)
	if err != nil {
		return r, nil, err
	}
	merged, list, err := DefectsOf(tx, r)
	if err == nil && !merged {
		err = fmt.Errorf("%w: only a run whose pull request is merged is marked", ErrRefused)
	}
	return r, list, err
}

// standingMark is the run and the mark of that number, refused where the mark is not there or was
// taken back.
func standingMark(tx Tx, run string, mark int64) (Run, Defect, error) {
	r, list, err := mergedFor(tx, run)
	if err != nil {
		return r, Defect{}, err
	}
	i := slices.IndexFunc(list, func(d Defect) bool { return d.Mark == mark })
	switch {
	case i < 0:
		return r, Defect{}, fmt.Errorf("%w: this run has no such mark: reload the page", ErrRefused)
	case list[i].TakenBack != nil:
		return r, Defect{}, fmt.Errorf("%w: the mark has been taken back", ErrRefused)
	}
	return r, list[i], nil
}

// MarkDefect writes down that the run brought what the person names. A run may bring several.
func (e *Engine) MarkDefect(ctx context.Context, run, text string) error {
	if byAgent(ctx) {
		return notAPersons()
	}
	if text = oneLine(text); text == "" {
		return fmt.Errorf("%w: say what is broken", ErrRefused)
	}
	// It is shown, and goes into the goal of the task that mends it.
	if kinds := artifacts.FindSecrets([]byte(text)); len(kinds) > 0 {
		return fmt.Errorf("%w: the text holds what looks like a secret (%s): leave the key out, then try again", ErrRefused, strings.Join(kinds, ", "))
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, list, err := mergedFor(c, run)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(list, func(d Defect) bool { return d.TakenBack == nil && d.Text == text }) {
			return fmt.Errorf("%w: this is marked already", ErrRefused)
		}
		return c.decide(Decision{Scope: runScope(&r), Kind: defectDecision, Question: "What did this run break?",
			Options: []string{defectMarked}, Choice: defectMarked, Reason: text})
	})
}

// TakeDefectBack withdraws a mark made by mistake. It stays in the history.
func (e *Engine) TakeDefectBack(ctx context.Context, run string, mark int64) error {
	if byAgent(ctx) {
		return notAPersons()
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, d, err := standingMark(c, run, mark)
		if err != nil {
			return err
		}
		return c.decide(Decision{Scope: runScope(&r), Kind: defectDecision, Question: "Take the mark back?",
			Options: []string{defectTakenBack}, Choice: defectTakenBack, Reason: following(d)})
	})
}

// Mending is the task filed to mend the mark, "" where none was.
func (d Defect) Mending() string {
	if d.Task == nil {
		return ""
	}
	return d.Task.Task
}

// FilledFor refuses the form of a task that was filled in when the mark had another task than it has now,
// mending, or none: the new task would take its place without a word.
func (d Defect) FilledFor(mending string) error {
	if task := d.Mending(); task != mending {
		return fmt.Errorf("%w: the task %s was filed to mend this mark since this form was filled in: open the run and file from there", ErrRefused, task)
	}
	return nil
}

// mendable refuses a second task beside one that is under way or merged.
func mendable(d Defect) error {
	switch t := d.Task; {
	case t != nil && t.Merged:
		return fmt.Errorf("%w: the task %s mends this mark and is merged: if it is still broken, mark that anew in other words", ErrRefused, t.Task)
	case t != nil && t.Open:
		return fmt.Errorf("%w: the task %s mends this mark and is under way: follow it from the page of the run you marked", ErrRefused, t.Task)
	}
	return nil
}

// MayMendDefect is the run of the project and the standing mark for which a task may be filed: none is
// while the mark's task is under way or merged. Only a person files one.
func (e *Engine) MayMendDefect(ctx context.Context, project, run string, mark int64) (r Run, d Defect, err error) {
	if byAgent(ctx) {
		return r, d, notAPersons()
	}
	err = e.Store.Read(ctx, func(tx Tx) error {
		// Another project's run is not told apart from none.
		found, err := tx.Run(run)
		if err == nil && found.Project != project {
			err = fmt.Errorf("%w: the run %s is of another project", ErrNotFound, run)
		}
		if err != nil {
			return err
		}
		if r, d, err = standingMark(tx, run, mark); err != nil {
			return err
		}
		return mendable(d)
	})
	return r, d, err
}

// NameDefectTask writes down which task mends a defect. The newest one holds. mending is the task the
// mark had when the new one was filed, "" for none.
func (e *Engine) NameDefectTask(ctx context.Context, run string, mark int64, mending, task string) error {
	if byAgent(ctx) {
		return notAPersons()
	}
	return e.write(ctx, journal.Person, func(c *change) error {
		r, d, err := standingMark(c, run, mark)
		if err == nil {
			err = mendable(d)
		}
		if err == nil {
			err = d.FilledFor(mending)
		}
		if err != nil {
			return err
		}
		return c.decide(Decision{Scope: runScope(&r), Kind: defectTaskDecision, Question: "Which task mends what this run broke?",
			Options: []string{task}, Choice: task, Reason: following(d)})
	})
}
