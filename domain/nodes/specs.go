package nodes

import (
	"context"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// TaskStanding is what Jig's files say of a task a roadmap may name. There says that its folder has
// a state; a task housekeeping removed after its merge is Merged without one. Unreadable says why a
// state that is there cannot be read.
type TaskStanding struct {
	There            bool
	Unreadable       string
	Status           string
	Started, Paused  bool
	Autopilot        string
	Answered, Merged bool
}

// Spec is a specification with its roadmap counted and laid over the tasks.
type Spec struct {
	jigformat.SpecFiles
	Title, Summary string
	// Epic says that an open epic holds the progress, so nothing here counts it.
	Epic     bool
	Phases   []SpecPhase
	HasWaves bool
	// Waves are where the waves of the plan stand, lowest first.
	Waves    []SpecWave
	Problems []jigformat.Problem
}

type SpecWave struct {
	Number int
	// State is "merged", "open" or "waiting".
	State string
}

type SpecPhase struct {
	// Phase is -1 for a section that is no phase.
	Phase                   int
	Title                   string
	Done, Total, Filed, Fog int
	Items                   []SpecItem
}

// SpecItem is an item of a roadmap with what is known of its task.
type SpecItem struct {
	jigformat.Counted
	Title, Goal string
	// After are the names the item's "(after: …)" gives.
	After []string
	// Wave is -1 in no wave, and Next what jigformat.Plan.Decide says, "" without a wave list.
	Wave     int
	Next     string
	Standing TaskStanding
	// Run is the status of the unfinished run Reel has of the task, or RunCompleted when the last one
	// ended and its work is not known to have merged; "" for neither.
	Run RunStatus
}

// Specs counts the roadmaps and lays what Jig's files and Reel's records say over them. It reads the
// tasks' folders and the store, and neither git nor the forge.
func (e *Engine) Specs(ctx context.Context, project string, files []jigformat.SpecFiles) ([]Spec, error) {
	p, err := e.project(ctx, project)
	if err != nil {
		return nil, err
	}
	standing, err := e.Tasks.Standing(p.Path)
	if err != nil {
		return nil, err
	}
	live, reel := map[string]RunStatus{}, map[string]bool{}
	err = e.Store.Read(ctx, func(tx Tx) error {
		runs, err := tx.Runs(RunFilter{Project: project})
		if err != nil {
			return err
		}
		of := map[string][]Run{}
		for _, r := range runs {
			of[r.Task] = append(of[r.Task], r)
			if !r.Status.Finished() {
				live[r.Task] = r.Status
			}
		}
		named := map[string]bool{}
		for _, f := range files {
			for _, s := range jigformat.ParseRoadmap(f.Roadmap).Count(nil) {
				for _, i := range s.Items {
					named[i.Task] = true
				}
			}
		}
		for task, runs := range of {
			last, err := LastCounted(tx, runs)
			if err != nil {
				return err
			}
			if !named[task] || !last.Status.Finished() {
				continue
			}
			// As in the queue: the last run says whether the work is in, unless the person gave the task back.
			returned, err := (&change{Tx: tx}).returned(runs)
			if err != nil {
				return err
			}
			if returned {
				continue
			}
			events, err := tx.RunEvents(EventFilter{Run: last.ID, Types: []string{PullMerged}, Limit: 1})
			if err != nil {
				return err
			}
			if reel[task] = len(events) > 0; !reel[task] && last.Status == RunCompleted {
				live[task] = RunCompleted
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	merged := map[string]bool{}
	for id, s := range standing {
		merged[id] = s.Merged
		// A finished run says nothing of a task that Jig closed or gave up since.
		if live[id] == RunCompleted && (s.Merged || s.Status == "abandoned" || s.Status == "archived") {
			delete(live, id)
		}
	}
	for id, is := range reel {
		merged[id] = merged[id] || is
	}
	out := []Spec{}
	for _, f := range files {
		out = append(out, readSpec(f, standing, merged, live))
	}
	return out, nil
}

func readSpec(f jigformat.SpecFiles, standing map[string]TaskStanding, merged map[string]bool, live map[string]RunStatus) Spec {
	out := Spec{SpecFiles: f, Title: jigformat.SpecTitle(f.Spec), Summary: jigformat.SpecSummary(f.Spec)}
	if out.Broken != "" || f.Roadmap == nil || f.Spec == nil {
		return out
	}
	// A roadmap of an open epic is current on the epic alone.
	if state, _ := jigformat.Epic(f.Roadmap); state == "open" {
		out.Epic = true
		return out
	}
	roadmap := jigformat.ParseRoadmap(f.Roadmap)
	plan := roadmap.Plan()
	out.HasWaves, out.Problems = plan.HasWaves, plan.Problems
	at := map[int]int{}
	for i, item := range plan.Items {
		at[item.Line] = i
	}
	var next []string
	if plan.HasWaves {
		var waves map[int]string
		waves, next = plan.Decide(func(i jigformat.Planned) (string, bool) {
			task, state := standing[i.Task], ""
			switch {
			case i.Kind == "fog":
				state = "fog"
			case i.Task == "":
				state = "not-filed"
			case live[i.Task] != "":
				state = "running"
			case !task.There:
				state = "no-workspace"
			case task.Unreadable != "":
				state = "unreadable"
			case task.Status == "active" && !task.Started:
				state = "not-started"
			default:
				state = task.Status
			}
			return state, i.Task != "" && merged[i.Task]
		})
		for _, w := range plan.Waves {
			out.Waves = append(out.Waves, SpecWave{w, waves[w]})
		}
	}
	for _, s := range roadmap.Count(merged) {
		phase := SpecPhase{Phase: s.Phase, Title: s.Title, Done: s.Done, Total: s.Total, Filed: s.Filed, Fog: s.Fog}
		for _, c := range s.Items {
			item := SpecItem{Counted: c, Wave: -1, Standing: standing[c.Task], Run: live[c.Task]}
			item.Title, item.Goal, item.After = jigformat.Parts(c.Text)
			// An item the plan passes over, such as a placeholder, is in no wave.
			if i, planned := at[c.Line]; planned && next != nil {
				item.Wave, item.Next = plan.Items[i].Wave, next[i]
			}
			if c.Task != "" {
				item.Standing.Merged = merged[c.Task]
			} else {
				item.Standing, item.Run = TaskStanding{}, ""
			}
			phase.Items = append(phase.Items, item)
		}
		out.Phases = append(out.Phases, phase)
	}
	return out
}
