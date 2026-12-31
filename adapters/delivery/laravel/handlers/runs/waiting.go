package runs

import (
	"context"
	"errors"
	"io/fs"
	"slices"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Waiting says what a run waits for the person to decide.
type Waiting struct {
	Need   string `json:"need"`
	Reason string `json:"reason"`
	// Stage is the stage of the node waited on.
	Stage string `json:"stage"`
	// Node and Stop name the stop, for an action to say what it answers.
	Node string `json:"node"`
	Stop int64  `json:"stop"`
	// StillRuns says that the outcome is unknown because a lost process could not be proved stopped.
	StillRuns bool `json:"stillRuns"`
	// Cancel is the cancel that waits behind an unknown outcome, null when none was asked.
	Cancel *Said `json:"cancel"`
	// Raised is the class a stage asked for, Higher whether there is a route to start it along.
	Raised string `json:"raised"`
	Higher bool   `json:"higher"`
	// Lower says that the class asked for is below the run's, Why the reason given for it.
	Lower bool   `json:"lower"`
	Why   string `json:"why"`
	// Classes are those a run with no class can be started as, each having a route.
	Classes []string `json:"classes"`
	// ReReview says that the run records findings and reads a repair again.
	ReReview  bool       `json:"reReview"`
	Questions []Question `json:"questions"`
	// Gate is the design that waits, null for any other need and when it cannot be read.
	Gate *DesignGate `json:"gate"`
	// Hooks are the scripts of the project whose refusal waits and may be set aside.
	Hooks []Hook `json:"hooks"`
	// Unproven is what a verification could not prove here, Advice what a person can do about it, and Ports
	// says that the advice is about the ports of this Mac.
	Unproven []Unproven `json:"unproven"`
	Advice   string     `json:"advice"`
	Ports    bool       `json:"ports"`
	// Lowered says that the run waits at its verification because the level was lowered below the pull
	// request a criterion waits for.
	Lowered bool `json:"lowered"`
	// Fresh says whether the run may be continued on a newer commit of the default branch, and why that
	// comes first; "" where it may not.
	Fresh string `json:"fresh"`
	// Breakage is the task the run was said to wait for, null where nobody said.
	Breakage *Breakage `json:"breakage"`
	// Error says why the questions cannot be shown.
	Error string `json:"error"`

	// asked is the digest of the questions or of the document that asked for another class, of the
	// kind askedKind, read after the snapshot; project and base say where a route for it is looked for.
	asked, project, base string
	askedKind            artifacts.Kind
	class                process.Class
	depth                process.Depth
	gate                 nodes.Gate
	run                  nodes.Run
	// refused is the digest of the document that names the scripts, waived those set aside already.
	refused string
	waived  []nodes.Waiver
	// accepted is what a person accepted on the page.
	accepted []nodes.Pressed
}

// Unproven is one thing a verification could not prove here. Accepted says that a person accepted it on
// the page, in the words of Words.
type Unproven struct {
	What     string `json:"what"`
	Why      string `json:"why"`
	Accepted bool   `json:"accepted"`
	Words    string `json:"words"`
}

type Question struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
	Reason      string   `json:"reason"`
}

func loadWaiting(tx nodes.Tx, run nodes.Run, made []nodes.Node) (*Waiting, error) {
	at, err := acts.ReadWaiting(tx, run, made)
	if err != nil || at == nil {
		return nil, err
	}
	w := &Waiting{Need: at.Need, Reason: at.Reason, Stage: at.Stage, Node: at.Node, Stop: at.Stop, StillRuns: at.StillRuns,
		Questions: []Question{}, project: run.Project, base: run.BaseCommit, class: run.Class, depth: run.Route.Depth, Classes: []string{}, Hooks: []Hook{}, Unproven: []Unproven{}, ReReview: run.Route.HasReReview()}
	if at.Cancel != nil {
		cancel := word(*at.Cancel)
		w.Cancel = &cancel
	}
	if len(made) == 0 {
		return w, nil
	}
	if run.Need == nodes.NeedVerification {
		b, err := nodes.BreakageOf(tx, run, made[len(made)-1].ID)
		if err != nil {
			return nil, err
		}
		if b != nil {
			w.Breakage = new(Breakage(*b))
		}
	}
	last := made[len(made)-1]
	if _, lowered := nodes.LoweredAt(run, made); lowered {
		w.Lowered = true
		return w, nil
	}
	if run.Need == nodes.NeedGate {
		w.gate, err = nodes.GateOf(tx, run.ID)
		return w, err
	}
	if (run.Need == nodes.NeedVerification || run.Need == nodes.NeedHooks) && last.Output != "" {
		out, err := tx.Artifact(last.Output)
		if err != nil {
			return nil, err
		}
		w.refused, w.run = out.Digest, run
		if w.waived, err = nodes.Waivers(tx, run); err != nil {
			return w, err
		}
		w.accepted, err = nodes.AcceptedOf(tx, run)
		return w, err
	}
	switch run.Need {
	case nodes.NeedAnswer, nodes.NeedCircling:
		w.askedKind = artifacts.Questions
		w.asked, err = acts.Asked(tx, run, made)
		return w, err
	case nodes.NeedClass:
		if last.Output == "" {
			return w, nil
		}
		out, err := tx.Artifact(last.Output)
		if err != nil {
			return nil, err
		}
		want := []artifacts.Kind{artifacts.Discovery, artifacts.Design, artifacts.Specification, artifacts.Alternatives, artifacts.Plan, artifacts.Change, artifacts.Classification}
		if slices.Contains(want, out.Kind) {
			w.asked, w.askedKind = out.Digest, out.Kind
		}
	}
	return w, nil
}

// withContent reads what the stop is about.
func (h *Handler) withContent(ctx context.Context, w *Waiting) *Waiting {
	if w != nil && w.Need == string(nodes.NeedGate) {
		return h.withDesign(ctx, w)
	}
	if w != nil && w.refused != "" {
		return h.withRefused(ctx, w)
	}
	if w == nil || w.Need != string(nodes.NeedClass) {
		return h.withQuestions(ctx, w)
	}
	if w.asked == "" {
		return w
	}
	content, err := h.Content.Get(ctx, w.asked)
	if err != nil {
		h.Log.Warn("the document that asked for another class cannot be read", "digest", w.asked, "error", err)
		w.Error = "The document that asked for another class cannot be read."
		if w.class == "" {
			w.Error = "The class the agent judged cannot be read. Cancel the run and start the task again."
		}
		return w
	}
	w.Raised, w.Why = artifacts.AskedClass(w.askedKind, content)
	w.Lower = w.Raised != "" && process.Class(w.Raised) < w.class
	proc, err := h.Engine.Process(ctx, w.project, w.base)
	if err != nil {
		w.Error = "The process of the project cannot be read, so no run of another class can be started."
		if w.class == "" {
			w.Error = "The process of the project cannot be read at the commit of this run, so it cannot go on. Cancel the run and start the task again from the current commit."
		}
		return w
	}
	_, w.Higher = proc.Route(process.Class(w.Raised), w.depth)
	if why := cannotStart(proc, process.Class(w.Raised)); why != "" {
		w.Higher, w.Error = false, "No run of "+w.Raised+" can start: "+why+"."
	}
	if w.class == "" {
		for _, class := range []process.Class{process.T0, process.T1, process.T2, process.T3, process.T4} {
			if _, ok := proc.Route(class, w.depth); ok && cannotStart(proc, class) == "" {
				w.Classes = append(w.Classes, string(class))
			}
		}
	}
	return w
}

// withQuestions reads what was asked. A file that cannot be read says so in its place: the run
// waits all the same.
func (h *Handler) withQuestions(ctx context.Context, w *Waiting) *Waiting {
	if w == nil || w.asked == "" {
		return w
	}
	questions, err := acts.ReadQuestions(ctx, h.Content, w.asked)
	if err != nil {
		h.Log.Warn("the questions of a run cannot be read", "digest", w.asked, "error", err)
		w.Error = "The questions cannot be read: their file was changed on disk or cannot be opened."
		if errors.Is(err, fs.ErrNotExist) {
			w.Error = "The questions cannot be read: their file was removed outside Reel."
		}
		return w
	}
	for _, q := range questions {
		w.Questions = append(w.Questions, Question{ID: q.ID, Text: q.Text, Options: q.Options, Recommended: q.Recommended, Reason: q.Reason})
	}
	return w
}

// Breakage is the task that mends what holds the run, as it stands.
type Breakage struct {
	Task string `json:"task"`
	// Run is the newest run of the task, "" while it has none.
	Run    string `json:"run"`
	Merged bool   `json:"merged"`
	// Open says that the newest run of the task is not finished, Earlier that the task was named at an
	// earlier verification of the run.
	Open    bool `json:"open"`
	Earlier bool `json:"earlier"`
}
