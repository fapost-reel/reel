package verify

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/settings"
)

// lastSignal is the highest number of a signal on macOS.
const lastSignal = 31

// Hooks are the project's scripts at one gate, as Jig runs them: the exit code decides.
type Hooks struct {
	Gate  string
	Paths []string
	// Limit bounds each script, 0 for none. Shown is how the limit is written, Note says that what the
	// team wrote was not read.
	Limit       time.Duration
	Shown, Note string
	// Task and Base are what a script is told; Documents are the files of JIG_TASK_DIR.
	Task, Base string
	Documents  map[string][]byte
	// Waived are the reasons a person set a script's refusal aside with, by its path.
	Waived map[string]string
	// Now is the clock the time of each script is taken by, time.Now when nil.
	Now func() time.Time
}

// Hooks runs the scripts of a gate, every one of them, and adds what they came to. files are those
// of the tree with git's mode of each, changed the paths that differ from the base.
func (r *Report) Hooks(ctx context.Context, h Hooks, files map[string]string, changed []string, run Runner) error {
	if h.Note != "" {
		r.notes = append(r.notes, h.Note)
	}
	late := false
	clock := newMeter(h.Now)
	run = timed{run, clock}
	for _, written := range h.Paths {
		res := &result{profile: "hooks." + h.Gate, hook: true, of: written, clock: clock.fresh()}
		state, note := "", ""
		name := path.Clean(written)
		mode, there := files[name]
		switch problem := settings.HookProblem(written); {
		case problem != "":
			state, note = "blocked", problem
		case !there && slices.Contains(changed, name):
			state, note = "fail", "does not exist"
		case !there:
			state, note = "blocked", "does not exist"
		default:
			args := []string{"./" + name}
			if mode != "100755" {
				args = []string{"bash", "./" + name}
			}
			done, err := run.Run(ctx, Command{
				Args: args, Env: []string{"JIG_TASK_ID=" + h.Task, "JIG_GATE=" + h.Gate, "JIG_BASE=" + h.Base},
				Dirs: map[string]map[string][]byte{"JIG_TASK_DIR": h.Documents}, Own: true, Limit: h.Limit,
			})
			if err != nil {
				return err
			}
			res.output = done.Output
			switch {
			// First: a script that traps the interrupt may exit as if it had passed.
			case done.Late:
				late = late || h.Waived[written] == ""
				state, note = "blocked", "did not finish in "+h.Shown+" and was stopped"
			case done.Code == 0:
				state = "pass"
			// A shell gives 128 and the signal's number. Above that it is the script's own code, as PHP's 255.
			case done.Code < 0 || done.Code > 128 && done.Code <= 128+lastSignal:
				state, note = "blocked", "killed by a signal"
			case done.Refused:
				state, note = "blocked", refusedNote
			case done.Code == 126 || done.Code == 127:
				state, note = "blocked", fmt.Sprintf("it could not start, exit %d", done.Code)
			default:
				state, note = "fail", fmt.Sprintf("exited %d", done.Code)
			}
		}
		if reason := h.Waived[written]; reason != "" && state != "pass" {
			state, note = "waived", note+"; set aside by a person: "+reason
		}
		res.line(written, state, note)
		res.clock = nil
		r.results = append(r.results, res)
	}
	if late {
		r.notes = append(r.notes, fmt.Sprintf("A script that did not finish ran into hooks.timeout (%s), which is the script's limit and "+
			"not the task's code: mend the script, or raise hooks.timeout in .ai/config.yaml, which holds for the runs started after.", h.Shown))
	}
	r.judge()
	return nil
}

// ChangedByScripts adds that the project's scripts changed files of the tree: a script only checks,
// and what it wrote would be sent with nobody having read it. No one sets this aside.
func (r *Report) ChangedByScripts(paths []string) {
	tree := &result{profile: "tree", hook: true}
	tree.line("files changed by the project's scripts", "fail", strings.Join(paths, ", "))
	r.results = append(r.results, tree)
	r.Verdict = Failed
}

// Said are the scripts that let the gate go and had something to say, each with its output.
func (r Report) Said() (out []string) {
	for _, p := range r.results {
		if !p.hook || len(bytes.TrimSpace(p.output)) == 0 {
			continue
		}
		if state := p.state(); state != "fail" && state != "blocked" {
			out = append(out, p.lines[0].text+"\n"+strings.TrimRight(string(p.output), "\n"))
		}
	}
	return out
}
