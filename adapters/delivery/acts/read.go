package acts

import (
	"context"
	"slices"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

// Named says what an action answers: the node the run waited at and the number of the event by
// which it began to wait. A later stop at the same node has another.
type Named struct {
	Node string `json:"node"`
	Stop int64  `json:"stop"`
}

// Said is who asked something of a run, when, and why. Client is the program of an agent's
// conversation.
type Said struct {
	By     string    `json:"by"`
	Client string    `json:"client,omitempty"`
	At     time.Time `json:"at"`
	Why    string    `json:"why"`
}

// Word is a decision as who said it.
func Word(d nodes.Decision) Said {
	return Said{By: string(d.By), Client: ClientName(d.Client), At: d.At, Why: d.Reason}
}

// ClientName is what a person calls the program of an agent's conversation.
func ClientName(client string) string {
	switch client {
	case "claude-code":
		return "Claude Code"
	case "codex-mcp-client":
		return "Codex"
	}
	return client
}

// Waiting is where a run waits and why.
type Waiting struct {
	Need   string `json:"need"`
	Reason string `json:"reason"`
	// Stage is the stage of the node waited on.
	Stage string `json:"stage"`
	Named
	// StillRuns says that the outcome is unknown because a lost process could not be proved stopped.
	StillRuns bool `json:"stillRuns"`
	// Cancel is the cancel that waits behind an unknown outcome, null when none was asked.
	Cancel *Said `json:"cancel"`
}

// Pause is a request to begin nothing more. Honoured says that the run waits for it now.
type Pause struct {
	Said
	Honoured bool `json:"honoured"`
}

// Stoppable is the attempt at work, which a stop names, and whether a stop of it was asked for.
type Stoppable struct {
	Attempt string `json:"attempt"`
	Node    string `json:"node"`
	Asked   bool   `json:"asked"`
}

// Control is what was asked of a run: to pause it, or to stop its stage.
type Control struct {
	Pause     *Pause     `json:"pause"`
	Stoppable *Stoppable `json:"stoppable"`
	// Stopped is the stop a run that waits for one was asked.
	Stopped *Said `json:"stopped"`
}

// StopOf is where a run waits, or nothing when it does not.
func StopOf(tx nodes.Tx, run nodes.Run) (Named, error) {
	node, stop, err := nodes.StoppedAt(tx, run)
	return Named{Node: node, Stop: stop}, err
}

// ReadWaiting is where and why a run whose nodes are made waits, nil when it does not.
func ReadWaiting(tx nodes.Tx, run nodes.Run, made []nodes.Node) (*Waiting, error) {
	if run.Status != nodes.RunWaiting {
		return nil, nil
	}
	reason, err := ReasonOf(tx, run)
	if err != nil {
		return nil, err
	}
	w := &Waiting{Need: string(run.Need), Reason: reason, StillRuns: run.Need == nodes.NeedUnknown && run.Reason == nodes.StillRuns}
	at, err := StopOf(tx, run)
	if err != nil {
		return nil, err
	}
	w.Named = at
	if run.Need == nodes.NeedUnknown {
		asked, requested, err := nodes.CancelAsked(tx, run.ID)
		if err != nil {
			return nil, err
		}
		if requested {
			cancel := Word(asked)
			w.Cancel = &cancel
		}
	}
	// The gate is no stage: the last node is of the check of the design, not where the run waits.
	if len(made) > 0 && run.Need != nodes.NeedGate {
		w.Stage = made[len(made)-1].Stage
	}
	// A run held at ship for a lowered level waits at its verification.
	if n, ok := nodes.LoweredAt(run, made); ok {
		w.Stage = n.Stage
	}
	return w, nil
}

// ReasonOf is why a run stands as it does, as a page and a tool give it: where Reel itself stopped
// under its stage that is said before what the record holds.
func ReasonOf(tx nodes.Tx, run nodes.Run) (string, error) {
	why, err := nodes.LostWhy(tx, run)
	if err != nil || why == "" {
		return run.Reason, err
	}
	// The engine gives the need itself as the reason when it has no more to say.
	if run.Reason != string(run.Need) {
		why += " " + run.Reason
	}
	return why, nil
}

// ReadControl is what a person or an agent asked of a run.
func ReadControl(tx nodes.Tx, run nodes.Run, made []nodes.Node, attempts map[string][]nodes.Attempt) (out Control, err error) {
	if run.Status.Finished() {
		return out, nil
	}
	asked, stands, err := nodes.PauseOf(tx, run)
	if err != nil {
		return out, err
	}
	// The pause of a conversation is nothing a person resumes: the page shows the conversation.
	talk, err := nodes.TalkOf(tx, run.ID)
	if err != nil {
		return out, err
	}
	if stands && !talk.Holds {
		out.Pause = &Pause{Said: Word(asked), Honoured: run.Status == nodes.RunWaiting && run.Need == nodes.NeedPaused}
	}
	if len(made) == 0 {
		return out, nil
	}
	last := made[len(made)-1]
	of := attempts[last.ID]
	if len(of) == 0 {
		return out, nil
	}
	a := of[len(of)-1]
	asked, stop, err := nodes.StopOf(tx, run.ID, a.ID)
	switch {
	case err != nil:
		return out, err
	case run.Status == nodes.RunRunning && !a.Status.Finished():
		out.Stoppable = &Stoppable{Attempt: a.ID, Node: last.ID, Asked: stop}
	case run.Status == nodes.RunWaiting && run.Need == nodes.NeedStopped && stop:
		stopped := Word(asked)
		out.Stopped = &stopped
	}
	return out, nil
}

// Times are how long a run worked and waited for the person. Unknown counts the spans of which the
// journal does not say how long they took.
type Times struct {
	WorkMs    int64 `json:"workMs"`
	WaitingMs int64 `json:"waitingMs"`
	Running   bool  `json:"running"`
	Unknown   int   `json:"unknown"`
}

// TimesFrom are the times of a run as the page and a tool give them.
func TimesFrom(t nodes.Times) Times {
	return Times{WorkMs: t.Work.Milliseconds(), WaitingMs: t.Waiting.Milliseconds(), Running: t.Running, Unknown: t.Unknown}
}

// Sum is one metric over some attempts. Value is null when none of them reported it.
type Sum struct {
	Metric   string   `json:"metric"`
	Unit     string   `json:"unit"`
	Value    *float64 `json:"value"`
	Attempts int      `json:"attempts"`
	// Missing are the attempts of which the metric, or a part of it, is not known.
	Missing int `json:"missing"`
	// Running is how many attempts have not finished, so have not reported.
	Running   int  `json:"running"`
	Estimated bool `json:"estimated"`
}

var metrics = []struct{ name, unit string }{
	{"tokens.input", "token"}, {"tokens.output", "token"},
	{"tokens.cache_read", "token"}, {"tokens.cache_write", "token"},
	{"cost", "usd"},
}

// Sums adds up each metric over the finished attempts: one still at work has not reported yet, and
// one that ended without a number is missing from the sum, not zero in it. An attempt of Reel's own
// stage runs no model, so it has no tokens and no cost to report or to miss: where there is nothing
// else, the metric does not apply.
func Sums(attempts []nodes.Attempt, observations []journal.Observation) []Sum {
	finished, modeled, own := []string{}, 0, 0
	for _, a := range attempts {
		if a.Requested.Runtime == executors.Reel {
			own++
			continue
		}
		modeled++
		if a.Status.Finished() {
			finished = append(finished, a.ID)
		}
	}
	out := []Sum{Tokens(finished, observations)}
	for _, m := range metrics {
		s := journal.Add(m.name, m.unit, finished, observations)
		out = append(out, Sum{Metric: s.Metric, Unit: s.Unit, Value: s.Value, Attempts: len(finished), Missing: s.Missing, Estimated: s.Estimated})
	}
	for i := range out {
		out[i].Running = modeled - len(finished)
		if modeled == 0 {
			out[i].Attempts = own
		}
	}
	return out
}

// Tokens is what went in and what came out, added attempt by attempt, so that the rows and the
// header of the page agree. An attempt that lacks one of the two is counted with the other and
// is missing. The cache is not in it.
func Tokens(attempts []string, obs []journal.Observation) Sum {
	out, total, counted := Sum{Metric: "tokens", Unit: "token", Attempts: len(attempts)}, 0.0, false
	for _, id := range attempts {
		missing := false
		for _, metric := range []string{"tokens.input", "tokens.output"} {
			s := journal.Add(metric, "token", []string{id}, obs)
			if s.Value != nil {
				total += *s.Value
				counted = true
				out.Estimated = out.Estimated || s.Estimated
			}
			missing = missing || s.Missing > 0
		}
		if missing {
			out.Missing++
		}
	}
	if counted {
		out.Value = &total
	}
	return out
}

// View is a run as a tool is told of it.
type View struct {
	ID      string   `json:"id"`
	Task    string   `json:"task"`
	Status  string   `json:"status"`
	Mode    string   `json:"mode"`
	Fix     bool     `json:"fix,omitempty"`
	Class   string   `json:"class"`
	Waiting *Waiting `json:"waiting"`
	Control
	// Questions are what a run that waits for an answer asks; their text is others'.
	Questions []artifacts.Question `json:"questions,omitempty"`
	Stages    []Stage              `json:"stages"`
	Sums      []Sum                `json:"sums"`
	Times     Times                `json:"times"`
	// Defects is what a person said the run broke, null for a run that is not merged. A person alone
	// marks: no tool does.
	Defects *Defects `json:"defects"`
}

// Stage is a stage of the run's route: the status of its newest node, "" before it began.
type Stage struct {
	Name     string `json:"name"`
	Status   string `json:"status"`
	Attempts int    `json:"attempts"`
}

// Read is a run of a project as it stands, what it waits for and what it spent.
func Read(ctx context.Context, store nodes.Store, content nodes.Content, project, id string) (View, error) {
	var v View
	asked := ""
	err := store.Read(ctx, func(tx nodes.Tx) error {
		run, err := tx.Run(id)
		if err != nil {
			return err
		}
		if run.Project != project {
			return nodes.ErrNotFound
		}
		v = View{ID: run.ID, Task: run.Task, Status: string(run.Status), Mode: string(run.Mode), Fix: run.Fix, Class: string(run.Class), Stages: []Stage{}}
		made, err := tx.Nodes(run.ID)
		if err != nil {
			return err
		}
		attempts, all := map[string][]nodes.Attempt{}, []nodes.Attempt{}
		for _, n := range made {
			list, err := tx.Attempts(n.ID)
			if err != nil {
				return err
			}
			attempts[n.ID] = list
			all = append(all, list...)
		}
		observations, err := tx.Observations(run.ID)
		if err != nil {
			return err
		}
		v.Sums = Sums(all, observations)
		events, err := tx.RunEvents(nodes.EventFilter{Run: run.ID, Types: []string{"run.", "attempt."}})
		if err != nil {
			return err
		}
		v.Times = TimesFrom(nodes.TimesOf(events, time.Now()))
		for _, s := range Stages(run.Route, made) {
			stage := Stage{Name: s.Name}
			for _, n := range made {
				if n.Stage == s.Name {
					stage.Status, stage.Attempts = string(n.Status), stage.Attempts+len(attempts[n.ID])
				}
			}
			v.Stages = append(v.Stages, stage)
		}
		if v.Control, err = ReadControl(tx, run, made, attempts); err != nil {
			return err
		}
		if v.Waiting, err = ReadWaiting(tx, run, made); err != nil {
			return err
		}
		if v.Defects, err = ReadDefects(tx, run); err != nil {
			return err
		}
		asked, err = Asked(tx, run, made)
		return err
	})
	if err != nil || asked == "" {
		return v, err
	}
	v.Questions, err = ReadQuestions(ctx, content, asked)
	return v, err
}

// Stages are the stages of a route, and the reader of a repair behind the last review once a node
// was made for it.
func Stages(route process.Route, made []nodes.Node) []process.Stage {
	stage, at := route.Stage(process.ReReview)
	if !slices.ContainsFunc(made, func(n nodes.Node) bool { return n.Stage == process.ReReview }) {
		return route.Stages
	}
	return slices.Insert(slices.Clone(route.Stages), at+1, stage)
}
