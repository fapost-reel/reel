package runs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Scripts takes a person's press on a script of a run that needs the default branch; lead.Leader
// does.
type Scripts interface {
	AskScript(ctx context.Context, project, run, path string, seq int64) error
}

// mergeScripts are the scripts of a run, of all its moments, as its page shows them.
type mergeScripts struct {
	Problems []scriptProblem `json:"problems"`
	List     []mergeScript   `json:"list"`
}

// scriptProblem is why the scripts of one moment could not be listed. Seq names the state a press on it
// answers, Left says that it was left.
type scriptProblem struct {
	Text   string `json:"text"`
	Seq    int64  `json:"seq"`
	Left   bool   `json:"left"`
	Moment string `json:"moment"`
}

type mergeScript struct {
	Moment string `json:"moment"`
	Path   string `json:"path"`
	State  string `json:"state"`
	Held   string `json:"held"`
	// May says that a held one may be started now.
	May bool `json:"may"`
	// Seq names the state a press answers.
	Seq       int64      `json:"seq"`
	TimeoutMs int64      `json:"timeoutMs"`
	Started   *time.Time `json:"started"`
	Ended     *time.Time `json:"ended"`
	Stopping  bool       `json:"stopping"`
	Note      string     `json:"note"`
	Output    string     `json:"output"`
	// output is the digest of what it printed, read after the snapshot.
	output string
}

func loadScripts(tx nodes.Tx, run nodes.Run) (*mergeScripts, error) {
	if run.Status != nodes.RunCompleted {
		return nil, nil
	}
	p, err := tx.Project(run.Project)
	if err != nil {
		return nil, err
	}
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	out := &mergeScripts{Problems: []scriptProblem{}, List: []mergeScript{}}
	for _, moment := range nodes.ScriptMoments {
		s, err := nodes.ScriptsOf(tx, run.ID, moment)
		if err != nil {
			return nil, err
		}
		if s.Problem != "" {
			out.Problems = append(out.Problems, scriptProblem{Text: s.Problem, Seq: s.ProblemSeq, Left: s.ProblemLeft, Moment: moment})
		}
		for _, one := range s.List {
			// One held for the text it had waits until the person has allowed another since.
			changed := one.Held == nodes.HeldChanged || one.Held == nodes.HeldOff
			out.List = append(out.List, mergeScript{
				Moment: moment, Path: one.Path, State: string(one.State), Held: one.Held, Seq: one.Seq,
				TimeoutMs: one.Timeout.Milliseconds(),
				May:       p.ScriptsDigest != "" && (!changed || p.ScriptsDigest != one.HeldUnder),
				Started:   at(one.Started), Ended: at(one.Ended), Stopping: one.Stop, Note: one.Note, output: one.Output,
			})
		}
	}
	if len(out.List) == 0 && len(out.Problems) == 0 {
		return nil, nil
	}
	return out, nil
}

// withOutputs reads what the scripts printed.
func (h *Handler) withOutputs(ctx context.Context, run *Run) *Run {
	if run == nil || run.Scripts == nil {
		return run
	}
	for i, one := range run.Scripts.List {
		if one.output == "" {
			continue
		}
		content, err := h.Content.Get(ctx, one.output)
		if err != nil {
			h.Log.Warn("the output of a script cannot be read", "run", run.ID, "digest", one.output, "error", err)
			content = []byte("The output cannot be read: its file was changed or removed outside Reel.")
		}
		run.Scripts.List[i].Output = string(content)
	}
	return run
}

type scriptForm struct {
	Script string `json:"script"`
	// Seq is the state the page showed.
	Seq int64 `json:"seq"`
}

// RunScript is Run and Run again.
func (h *Handler) RunScript(r *web.Request) *web.Response {
	return h.onScript(r, func(project, run string, form scriptForm) error {
		if h.Scripts == nil {
			return nodes.ErrRefused
		}
		return h.Scripts.AskScript(r, project, run, form.Script, form.Seq)
	})
}

// LeaveScript says that a script need not run.
func (h *Handler) LeaveScript(r *web.Request) *web.Response {
	return h.onScript(r, func(_, run string, form scriptForm) error {
		return h.Engine.LeaveScript(r, run, form.Script, form.Seq)
	})
}

// StopScript stops one that runs.
func (h *Handler) StopScript(r *web.Request) *web.Response {
	return h.onScript(r, func(_, run string, form scriptForm) error {
		return h.Engine.StopScript(r, run, form.Script, form.Seq)
	})
}

// onScript does one press on a script of a run of the project of the address.
func (h *Handler) onScript(r *web.Request, do func(project, run string, form scriptForm) error) *web.Response {
	form, err := r.Bind[scriptForm]()
	if err != nil {
		return web.Fail(err)
	}
	project, id := r.PathValue("project"), r.PathValue("run")
	if err := h.Store.Read(r, func(tx nodes.Tx) error {
		run, err := tx.Run(id)
		if err == nil && run.Project != project {
			err = nodes.ErrNotFound
		}
		return err
	}); err != nil {
		return frame.Fail(err)
	}
	switch err := do(project, id, form); {
	case errors.Is(err, nodes.ErrRefused):
		return web.Invalid("action", "Nothing was done. "+said(err))
	case err != nil:
		return frame.Fail(err)
	}
	return web.Back()
}
