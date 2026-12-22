// Package frame is what stands around every page of a project: the projects to switch between,
// the autopilot, the runs and what was decided without the person. Its props are the page's own,
// never the domain's records.
package frame

import (
	"errors"
	"path/filepath"
	"slices"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/domain/nodes"
)

const (
	// runsShown is how many of the newest runs the list has; those that wait are in it too.
	runsShown = 50
	// decidedShown is how many of the autopilot's decisions stand by the list.
	decidedShown = 3
)

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Autopilot struct {
	Position string `json:"position"`
	// Suspended is why the autopilot takes no new task, or "".
	Suspended string `json:"suspended"`
}

type Run struct {
	ID         string    `json:"id"`
	Task       string    `json:"task"`
	Class      string    `json:"class"`
	Mode       string    `json:"mode"`
	Status     string    `json:"status"`
	Need       string    `json:"need"`
	Reason     string    `json:"reason"`
	Evaluation string    `json:"evaluation"`
	Acceptance string    `json:"acceptance"`
	CreatedAt  time.Time `json:"createdAt"`
	// Strip says of each stage of the route how far it is: "", "running", "done", "waiting",
	// "failed" or "cancelled".
	Strip []string `json:"strip"`
}

// Decision is something the autopilot chose.
type Decision struct {
	Seq      int64     `json:"seq"`
	Run      string    `json:"run"`
	Task     string    `json:"task"`
	Kind     string    `json:"kind"`
	Question string    `json:"question"`
	Options  []string  `json:"options"`
	Choice   string    `json:"choice"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

type Frame struct {
	Projects  []Project
	Project   Project
	Autopilot Autopilot
	// Runs come newest first. Newest is the id of the newest one, or "".
	Runs   []Run
	Newest string
	// Decided are the autopilot's newest decisions, DecidedCount all it ever made.
	Decided      []Decision
	DecidedCount int
	// Now is when this was read, by the server's clock.
	Now time.Time
}

// Props are the props every page of a project has.
func (f Frame) Props() inertia.Props {
	return inertia.Props{
		"projects": f.Projects, "project": f.Project, "autopilot": f.Autopilot, "runs": f.Runs,
		"decided": f.Decided, "decidedCount": f.DecidedCount, "now": f.Now,
	}
}

func NewProject(p nodes.Project) Project {
	return Project{ID: p.ID, Name: filepath.Base(p.Path), Path: p.Path}
}

func Projects(tx nodes.Tx) ([]Project, error) {
	all, err := tx.Projects()
	if err != nil {
		return nil, err
	}
	out := make([]Project, len(all))
	for i, p := range all {
		out[i] = NewProject(p)
	}
	return out, nil
}

// Load reads the frame of a project, inside the transaction of the page it stands around.
func Load(tx nodes.Tx, project string, now time.Time) (Frame, error) {
	f := Frame{Runs: []Run{}, Now: now}
	p, err := tx.Project(project)
	if err != nil {
		return f, err
	}
	f.Project, f.Autopilot = NewProject(p), Autopilot{Position: string(p.Autopilot), Suspended: p.Suspended}
	if f.Projects, err = Projects(tx); err != nil {
		return f, err
	}
	all, err := tx.Runs(nodes.RunFilter{Project: project})
	if err != nil {
		return f, err
	}
	for _, r := range slices.Backward(all) {
		if f.Newest == "" {
			f.Newest = r.ID
		}
		if len(f.Runs) >= runsShown && r.Status != nodes.RunWaiting {
			continue
		}
		run, err := NewRun(tx, r)
		if err != nil {
			return f, err
		}
		f.Runs = append(f.Runs, run)
	}
	// The count takes reading them all: the store has no count of its own.
	decisions, err := tx.AutopilotDecisions(project, 0)
	if err != nil {
		return f, err
	}
	f.DecidedCount = len(decisions)
	f.Decided = Decisions(decisions[:min(len(decisions), decidedShown)])
	return f, nil
}

// Decisions are the records as the page gets them.
func Decisions(list []nodes.Decision) []Decision {
	out := make([]Decision, len(list))
	for i, d := range list {
		out[i] = Decision{
			Seq: d.Seq, Run: d.Run, Task: d.Task, Kind: d.Kind, Question: d.Question,
			Options: append([]string{}, d.Options...), Choice: d.Choice, Reason: d.Reason, At: d.At,
		}
	}
	return out
}

func NewRun(tx nodes.Tx, r nodes.Run) (Run, error) {
	out := Run{
		ID: r.ID, Task: r.Task, Class: string(r.Class), Mode: string(r.Mode), Status: string(r.Status),
		Need: string(r.Need), Reason: r.Reason, Evaluation: string(r.Evaluation()), CreatedAt: r.CreatedAt,
	}
	acceptance, err := tx.Acceptance(r.ID)
	if err != nil {
		return out, err
	}
	out.Acceptance = string(acceptance)
	made, err := tx.Nodes(r.ID)
	if err != nil {
		return out, err
	}
	out.Strip = strip(r, made)
	return out, nil
}

// strip reads each stage off its newest node. The node a waiting run is at is the one waited on,
// though it may have finished with its question.
func strip(r nodes.Run, made []nodes.Node) []string {
	out := make([]string, len(r.Route.Stages))
	for i, stage := range r.Route.Stages {
		for j, n := range made {
			if n.Stage != stage.Name {
				continue
			}
			switch {
			case r.Status == nodes.RunWaiting && j == len(made)-1:
				out[i] = "waiting"
			case n.Status == nodes.NodeCompleted:
				out[i] = "done"
			case n.Status == nodes.NodeFailed:
				out[i] = "failed"
			case n.Status == nodes.NodeCancelled:
				out[i] = "cancelled"
			case n.Status == nodes.NodeRunning, n.Status == nodes.NodeWaiting:
				out[i] = "running"
			default:
				out[i] = ""
			}
		}
	}
	return out
}

// Fail answers for an error of the store: what is not there is a page that is not there.
func Fail(err error) *web.Response {
	if errors.Is(err, nodes.ErrNotFound) {
		return web.Abort(404)
	}
	return web.Fail(err)
}
