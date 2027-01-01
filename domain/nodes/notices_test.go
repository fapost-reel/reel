package nodes_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

// listen turns every message on, as after a person chose a chat.
func (h *harness) listen() {
	h.Helper()
	h.must(h.engine.SetChat(h.ctx, "1234", "Ada"))
	h.must(h.engine.SetNotify(h.ctx, nodes.NotifyManual, true))
}

func (h *harness) rows() (list []nodes.Notice) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Notices(nodes.NoticeFilter{}); return err }))
	return list
}

func (h *harness) selected() {
	h.Helper()
	for more := true; more; {
		var skipped []error
		var err error
		more, skipped, err = h.engine.SelectNotices(h.ctx)
		h.must(err)
		if len(skipped) > 0 {
			h.Fatal(skipped)
		}
	}
}

// told selects, then sends all that is due on a channel and gives the texts.
func (h *harness) heard(channel nodes.Channel) (texts []string) {
	h.Helper()
	h.selected()
	for {
		n, _, ok, err := h.engine.ClaimNotice(h.ctx, channel)
		h.must(err)
		if !ok {
			return texts
		}
		m, err := h.engine.NoticeMessage(h.ctx, n)
		h.must(err)
		h.must(h.engine.EndNotice(h.ctx, n, nodes.NoticeSent, ""))
		texts = append(texts, m.Text())
	}
}

// wrote appends an event of a run, as Reel would.
func (h *harness) wrote(r nodes.Run, kind, reason string) {
	h.Helper()
	at := h.engine.Now()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: kind,
			Actor: journal.Reel, Reason: reason, Version: "reel-test", OccurredAt: at, RecordedAt: at})
	}))
}

// stands puts a run into a status, past the rules that lead there.
func (h *harness) stands(r nodes.Run, change func(*nodes.Run)) nodes.Run {
	h.Helper()
	r = h.run(r.ID)
	change(&r)
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error { return tx.UpdateRun(r) }))
	return r
}

// waitsFor stops a run for need, as Reel does.
func (h *harness) waitsFor(r nodes.Run, need nodes.Need, reason string) {
	h.Helper()
	h.stands(r, func(r *nodes.Run) { r.Status, r.Need, r.Reason = nodes.RunWaiting, need, reason })
	h.wrote(r, "run.waiting", reason)
}

// last is the line of a message under its head and title.
func lastLine(text string) string {
	lines := strings.Split(text, "\n")
	return lines[len(lines)-1]
}

// needs are the values of Need as the code declares them: a new one without a line fails here.
func needs(t *testing.T) (out []nodes.Need) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "model.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if kind, ok := spec.Type.(*ast.Ident); ok && kind.Name == "Need" && len(spec.Values) == 1 {
			if value, ok := spec.Values[0].(*ast.BasicLit); ok {
				text, _ := strconv.Unquote(value.Value)
				out = append(out, nodes.Need(text))
			}
		}
		return true
	})
	if len(out) < 14 {
		t.Fatalf("only %v", out)
	}
	return out
}

func TestEveryNeedHasItsLineAndThePersonsOwnStopsAreSilent(t *testing.T) {
	lines := map[nodes.Need]string{
		nodes.NeedGate: "The design waits for your yes", nodes.NeedAnswer: "A stage asks you a question",
		nodes.NeedCircling: "analyze asks for the third time", nodes.NeedUnknown: "Nobody knows how analyze ended",
		nodes.NeedClass: "The class waits for your word", nodes.NeedAttempts: "analyze did not succeed",
		nodes.NeedAccess: "The agent cannot be reached", nodes.NeedVerification: "The verification did not pass",
		nodes.NeedReview: "The review found a P0 or a P1", nodes.NeedSend: "The work waits for your yes to send it",
		nodes.NeedHooks:     "A script of the project refused",
		nodes.NeedDiscussed: "The conversation about the run is over, and it waits for you", nodes.NeedPaused: "", nodes.NeedStopped: "",
		nodes.NeedNothing: "",
	}
	for _, need := range needs(t) {
		want, ok := lines[need]
		if !ok {
			t.Errorf("the need %q has no line here", need)
			continue
		}
		if need == nodes.NeedNothing {
			continue
		}
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		h.waitsFor(r, need, "because /Users/ada/secret broke")
		got := h.heard(nodes.ChannelTelegram)
		switch {
		case want == "" && len(got) != 0:
			t.Errorf("%s: told %q", need, got)
		case want != "" && (len(got) != 1 || got[0] != "⏸ app · a\n"+want):
			t.Errorf("%s: told %q", need, got)
		}
	}
}

// AC-03: the line says what Reel marked, never the reason's words.
func TestTheLineIsChosenByReelsOwnSigns(t *testing.T) {
	for _, c := range []struct {
		need         nodes.Need
		mark, reason string
		want         string
	}{
		{nodes.NeedVerification, "run.not_ready", "not ready: x", "The work is not ready to send"},
		{nodes.NeedVerification, "", "not proven here: the page: no browser.", "The work could not be proven here"},
		{nodes.NeedVerification, "", "the level is commit now, so no pull request is opened", "The work could not be proven here"},
		{nodes.NeedAttempts, "run.stuck", "x", "analyze goes round in circles"},
		{nodes.NeedUnknown, "", nodes.StillRuns, "A lost process may still run"},
	} {
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		if c.mark != "" {
			h.wrote(r, c.mark, "x")
		}
		h.waitsFor(r, c.need, c.reason)
		if got := h.heard(nodes.ChannelMac); len(got) != 1 || lastLine(got[0]) != c.want {
			t.Errorf("%s with %s: %q", c.need, c.mark, got)
		}
		// A sign of before the run last ran says nothing of this stop.
		h.stands(r, func(r *nodes.Run) { r.Status, r.Need = nodes.RunRunning, "" })
		h.wrote(r, "run.running", "")
		h.waitsFor(r, c.need, "other")
		if got := h.heard(nodes.ChannelMac); len(got) != 1 || c.mark != "" && lastLine(got[0]) == c.want {
			t.Errorf("after it ran again, %s: %q", c.need, got)
		}
	}
}

// Jig: autopilot-run 88, hook-run 55 and 94, session 117 and 131: what is no wait is silent, one stop is one
// message on a channel, and what was told is not told again.
func TestOneStopIsOneMessage(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	h.listen()
	r := h.auto("a")
	if got := h.heard(nodes.ChannelTelegram); len(got) != 0 {
		t.Fatalf("a start: %q", got)
	}
	h.end(r.ID, ask)
	want := []string{"⏸ app · a\nWhich store?"}
	if got := h.heard(nodes.ChannelTelegram); !slices.Equal(got, want) {
		t.Fatalf("a question: %q", got)
	}
	if got := h.heard(nodes.ChannelMac); !slices.Equal(got, want) {
		t.Fatalf("on the Mac: %q", got)
	}
	// Read again, as after a restart that lost the cursor: the same rows, none added and none due.
	before := h.rows()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		m, err := tx.Machine()
		m.NoticesAfter = 0
		if err != nil {
			return err
		}
		return tx.UpdateMachine(m)
	}))
	if got := h.heard(nodes.ChannelTelegram); len(got) != 0 || len(h.rows()) != len(before) {
		t.Fatalf("said twice: %q, %+v", got, h.rows())
	}
}

// What is past when its turn comes is not said: the person answered, paused or cancelled, or the channel
// was switched off.
func TestWhatIsPastIsNotSaid(t *testing.T) {
	answer := []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}
	for name, past := range map[string]func(*harness, nodes.Run){
		"answered":  func(h *harness, r nodes.Run) { h.must(h.engine.Answer(h.ctx, r.ID, answer)) },
		"cancelled": func(h *harness, r nodes.Run) { h.must(h.engine.Cancel(h.ctx, r.ID, "no")) },
		"the chat cleared": func(h *harness, _ nodes.Run) {
			h.must(h.engine.SetChat(h.ctx, "", ""))
			h.must(h.engine.SetChat(h.ctx, "-99", "other"))
		},
		"switched off and on": func(h *harness, _ nodes.Run) {
			h.must(h.engine.SetNotify(h.ctx, nodes.NotifyMac, false))
			h.must(h.engine.SetNotify(h.ctx, nodes.NotifyMac, true))
		},
	} {
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		h.end(r.ID, ask)
		h.selected()
		past(h, r)
		channel := nodes.ChannelTelegram
		if name == "switched off and on" {
			channel = nodes.ChannelMac
		}
		if got := h.heard(channel); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
		if name == "cancelled" && len(h.rows()) != 2 {
			t.Errorf("a person's cancel is told: %+v", h.rows())
		}
	}

	t.Run("older than a day", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		h.end(r.ID, ask)
		h.selected()
		later := h.engine.Now().Add(24 * time.Hour)
		h.engine.Now = func() time.Time { return later }
		if got := h.heard(nodes.ChannelTelegram); len(got) != 0 || h.rows()[0].State != nodes.NoticeDropped {
			t.Errorf("%q, %+v", got, h.rows())
		}
	})

	t.Run("a pause and a stopped stage are the person's own", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		a := h.claim(r.ID)
		h.must(h.engine.Pause(h.ctx, r.ID, "tea"))
		stage, _ := r.Route.Stage(h.node(r.ID).Stage)
		h.must(h.engine.Finish(h.ctx, a.ID, output(stage.Output)))
		// The pause is honoured where the next attempt would be taken.
		_, _ = h.engine.Claim(h.ctx, h.node(r.ID).ID)
		if got := h.heard(nodes.ChannelMac); h.run(r.ID).Need != nodes.NeedPaused || len(got) != 0 {
			t.Errorf("%s: %q", h.run(r.ID).Need, got)
		}
	})

	t.Run("switched off, no row is written", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.must(h.engine.SetNotify(h.ctx, nodes.NotifyMac, false))
		h.must(h.engine.SetChat(h.ctx, "1", "Ada"))
		// Runs a person starts are not told of on Telegram until they say so.
		h.end(h.manual("a").ID, ask)
		if h.selected(); len(h.rows()) != 0 {
			t.Errorf("%+v", h.rows())
		}
	})
}

// A gate a person's own answer leads to is one they have not seen.
func TestAGateAfterAPersonsAnswerIsTold(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.listen()
	r := h.manual("a")
	h.stands(r, func(r *nodes.Run) { r.Status, r.Need = nodes.RunWaiting, nodes.NeedGate })
	at := h.engine.Now()
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		return tx.AppendEvent(journal.Event{Scope: journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID}, Type: "run.waiting",
			Actor: journal.Person, Version: "reel-test", OccurredAt: at, RecordedAt: at})
	}))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 {
		t.Errorf("%q", got)
	}
}

// sentRun is a run at the level merge that sent a pull request and completed.
func sentRun(t *testing.T, before func(*harness, nodes.Run)) (*harness, nodes.Run) {
	h := newHarness(t, nodes.Off)
	h.listen()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	r := h.manual("a")
	if before != nil {
		before(h, r)
	}
	h.wrote(r, nodes.PullOpened, "https://example.invalid/pull/7")
	r = h.stands(r, func(r *nodes.Run) { r.Status = nodes.RunCompleted })
	h.wrote(r, "run.completed", "")
	return h, r
}

// Jig: autopilot-run 141: an end says nothing of a merge that did not happen. Two ends of one run are none,
// and a run that was to be merged and sent nothing still ends.
func TestOneEndOfARun(t *testing.T) {
	h, r := sentRun(t, nil)
	if got := h.heard(nodes.ChannelTelegram); len(got) != 0 {
		t.Fatalf("before the merge: %q", got)
	}
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now()))
	want := []string{"✅ app · a\nMerged\nhttps://example.invalid/pull/7"}
	if got := h.heard(nodes.ChannelTelegram); !slices.Equal(got, want) {
		t.Errorf("merged: %q", got)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("an end on the Mac: %q", got)
	}

	// Sent under a nearer level: the wait ended before the run did.
	h, r = sentRun(t, func(h *harness, r nodes.Run) {
		h.must(h.engine.Pull(h.ctx, r.ID, false, "the level of the project was no longer Merge when the work was sent"))
	})
	h.must(h.engine.Landed(h.ctx, r.ID, h.engine.Now()))
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || !strings.Contains(got[0], "\nRun ended\n") {
		t.Errorf("left before the end: %q", got)
	}

	h = newHarness(t, nodes.Off)
	h.listen()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	r = h.manual("a")
	r = h.stands(r, func(r *nodes.Run) { r.Status = nodes.RunCompleted })
	h.wrote(r, "run.completed", "")
	h.must(h.engine.Pull(h.ctx, r.ID, false, "no pull request was opened"))
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || got[0] != "✅ app · a\nRun ended" {
		t.Errorf("nothing was sent: %q", got)
	}
}

// Every kind of end of a wait for a merge: "left open" is never said where that is not known, and a
// person's own word is not told back to them.
func TestEveryEndOfAWaitForAMerge(t *testing.T) {
	const left, unknown = "The pull request was left open", "It is not known whether the pull request was merged"
	for reason, want := range map[string]string{
		"GitHub refused to merge it: no":           left,
		"a check failed":                           left,
		"it could not be merged within 30 minutes": left,
		"it conflicts with its base branch":        left,
		"the pull request is a draft":              left,
		nodes.LeftUnproven:                         unknown,
		"it may have been merged: you held it, and GitHub could not be asked": unknown,
		"GitHub" + nodes.LeftStillMerging:                                     unknown,
		"GitHub" + nodes.LeftNotAsked:                                         unknown,
		nodes.LeftHeld:                                                        "",
		nodes.LeftChosen:                                                      "",
		nodes.LeftLowered:                                                     "",
		"the pull request was closed":                                         "",
		"the level of the project was no longer Merge when the work was sent": "",
	} {
		h, r := sentRun(t, nil)
		h.heard(nodes.ChannelMac)
		h.must(h.engine.Pull(h.ctx, r.ID, false, reason))
		got := h.heard(nodes.ChannelMac)
		switch {
		case want == "" && len(got) != 0:
			t.Errorf("%q: told %q", reason, got)
		case want != "" && (len(got) != 1 || got[0] != "⏸ app · a\n"+want+"\nhttps://example.invalid/pull/7"):
			t.Errorf("%q: told %q", reason, got)
		}
	}
}

// The question about a merge is told once it is asked, and no more once it is answered.
func TestTheQuestionAboutAMerge(t *testing.T) {
	h, r := sentRun(t, func(h *harness, r nodes.Run) { h.wrote(r, "checks.ran", "all") })
	h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || lastLine(got[0]) != "The checks passed. Merge?" {
		t.Errorf("%q", got)
	}
	h, r = sentRun(t, nil)
	h.must(h.engine.AskMerge(h.ctx, r.ID, "c1"))
	h.selected()
	h.must(h.engine.LeaveOpen(h.ctx, r.ID, "c1"))
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("answered: %q", got)
	}
}

// Jig: autopilot-run 61, 161 and autopilot 50.
func TestAnEndSaysWhatIsLeftAndTheAutopilotWhatItDecided(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.listen()
	r := h.manual("a")
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		for i, f := range [][2]string{{"P2", "open"}, {"P3", "open"}, {"P1", "open"}, {"P2", "deferred"}, {"P2", "closed"}, {"P3", "fixed"}} {
			if err := tx.AppendFinding(nodes.Finding{Project: r.Project, Task: r.Task, Run: r.ID, ID: "F" + strconv.Itoa(i+1), Severity: f[0], Status: nodes.FindingStatus(f[1]), Summary: "s"}); err != nil {
				return err
			}
		}
		return nil
	}))
	r = h.stands(r, func(r *nodes.Run) { r.Status = nodes.RunCompleted })
	h.wrote(r, "run.completed", "")
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || got[0] != "✅ app · a\nRun ended\n2 open findings\n1 deferred finding" {
		t.Errorf("%q", got)
	}

	h = newHarness(t, nodes.Free)
	h.listen()
	r = h.auto("a")
	h.end(r.ID, ask)
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || got[0] != "🤖 app · a\nWhich store? sqlite" {
		t.Errorf("decided: %q", got)
	}
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("a decision on the Mac: %q", got)
	}
}

// Several decisions taken at once are one message, and a yes to a design is what it says.
func TestDecisionsTakenAtOnceAreOneMessage(t *testing.T) {
	for _, c := range []struct {
		kinds []string
		want  string
	}{
		{[]string{"answer", "answer", "answer"}, "Q0? yes\nand 2 more decisions"},
		{[]string{"gate", "answer"}, "The design was approved without you"},
		{[]string{"repair", "close"}, ""},
	} {
		h := newHarness(t, nodes.Free)
		h.listen()
		r := h.auto("a")
		n := h.node(r.ID)
		at := h.engine.Now()
		h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
			scope := journal.Scope{Project: r.Project, Task: r.Task, Run: r.ID, Node: n.ID}
			for i, kind := range c.kinds {
				if err := tx.AppendDecision(nodes.Decision{Scope: scope, Kind: kind, Question: "Q" + strconv.Itoa(i) + "?", Choice: "yes", By: journal.Autopilot, At: at}); err != nil {
					return err
				}
				if err := tx.AppendEvent(journal.Event{Scope: scope, Type: "decision." + kind, Actor: journal.Autopilot, Version: "reel-test", OccurredAt: at, RecordedAt: at}); err != nil {
					return err
				}
			}
			return nil
		}))
		got := h.heard(nodes.ChannelTelegram)
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || got[0] != "🤖 app · a\n"+c.want) {
			t.Errorf("%v: %q", c.kinds, got)
		}
	}
}

// What stops the queue outside a run, and what Reel ends or runs by itself, is told too.
func TestASuspensionAClosedRunAndAFailedOne(t *testing.T) {
	h := newHarness(t, nodes.Free)
	h.listen()
	h.must(h.engine.SuspendAutopilot(h.ctx, h.project, "git fetch in /Users/ada/app failed"))
	want := []string{"⏸ app\nThe autopilot is suspended and takes no task"}
	if got := h.heard(nodes.ChannelMac); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	h.must(h.engine.ResumeAutopilot(h.ctx, h.project))
	if got := h.heard(nodes.ChannelTelegram); len(got) != 0 {
		t.Errorf("lifted before its turn: %q", got)
	}

	for kind, want := range map[string]string{"run.cancelled": "⛔ app · a\nReel closed the run", "run.failed": "⛔ app · a\nFailed at analyze"} {
		h := newHarness(t, nodes.Off)
		h.listen()
		r := h.manual("a")
		h.wrote(r, kind, "x")
		if got := h.heard(nodes.ChannelTelegram); !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q", kind, got)
		}
	}
}

// A script after a merge waits for a person, failed or ended unknown: each is told; one they switched off
// or stopped is not.
func TestScriptsAreTold(t *testing.T) {
	for _, c := range []struct {
		name string
		ask  bool
		end  nodes.ScriptState
		want string
	}{
		{"asks", true, "", "A script after the merge waits for you"},
		{"failed", false, nodes.ScriptFailed, "A script after the merge failed"},
		{"unknown", false, nodes.ScriptUnknown, "Nobody knows how a script after the merge ended"},
		{"stopped", false, nodes.ScriptStopped, ""},
		{"done", false, nodes.ScriptDone, ""},
	} {
		h := hooked(t)
		h.listen()
		h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
		r := h.landed("a")
		plan := listed("d1", deploy)
		plan.Scripts[0].Ask = c.ask
		h.must(h.engine.PlanScripts(h.ctx, r.ID, plan))
		if c.end != "" {
			h.start(r.ID, deploy, "s1")
			h.must(h.engine.EndScript(h.ctx, r.ID, deploy, "s1", nodes.ScriptEnd{Outcome: c.end, Note: "in /Users/ada"}))
		}
		var got []string
		for _, text := range h.heard(nodes.ChannelMac) {
			got = append(got, lastLine(text))
		}
		if c.want == "" && len(got) != 0 || c.want != "" && !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: %q", c.name, got)
		}
	}

	h := hooked(t)
	h.listen()
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	r := h.landed("a")
	h.must(h.engine.PlanScripts(h.ctx, r.ID, nodes.ScriptPlan{Commit: "c1", Problem: "the list is no YAML"}))
	if got := h.heard(nodes.ChannelMac); len(got) != 1 || lastLine(got[0]) != "A script after the merge waits for you" {
		t.Errorf("a list that cannot be taken: %q", got)
	}
}

// Jig: autopilot-run 187: title and question come from files, cut and cleaned; what cannot be read is said
// in Reel's words and holds back nothing that comes after.
func TestTheTitleAndTheQuestionAreCleanedAndADamagedOneStopsNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.listen()
	r := h.manual("a")
	files := h.files["a"]
	files.Brief = []byte("# Fix /Users/ada/app for \"good\"\n")
	h.files["a"] = files
	questions, err := json.Marshal(map[string]any{"questions": []artifacts.Question{
		{ID: "q1", Text: "Keep /Users/ada/old/links working?", Options: []string{"y", "n"}, Recommended: "y", Reason: "r"},
		{ID: "q2", Text: "And?", Options: []string{"y", "n"}, Recommended: "y", Reason: "r"},
	}})
	h.must(err)
	h.end(r.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Artifact: questions})
	want := "⏸ app · a\nFix … for \"good\"\nKeep … working?\nand 1 more question"
	if got := h.heard(nodes.ChannelTelegram); !slices.Equal(got, []string{want}) {
		t.Errorf("%q", got)
	}

	h = newHarness(t, nodes.Off)
	h.listen()
	damaged := h.manual("a")
	h.end(damaged.ID, ask)
	h.engine.Content = contents{}
	delete(h.files, "a")
	if got := h.heard(nodes.ChannelMac); !slices.Equal(got, []string{"⏸ app · a\nA stage asks you a question"}) {
		t.Errorf("damaged: %q", got)
	}
	h.stands(damaged, func(r *nodes.Run) { r.Status, r.Need = nodes.RunCompleted, "" })
	h.wrote(damaged, "run.completed", "")
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 {
		t.Errorf("after it: %q", got)
	}
}

// One record that cannot be read is passed over and said, and the cursor goes past it.
func TestAnEventThatCannotBeReadIsPassedOver(t *testing.T) {
	h := hooked(t)
	h.listen()
	r := h.landed("a")
	h.selected()
	h.wrote(r, nodes.ScriptEnded, "not a record")
	h.wrote(r, "run.failed", "x")
	_, skipped, err := h.engine.SelectNotices(h.ctx)
	h.must(err)
	if len(skipped) != 1 || len(h.rows()) == 0 {
		t.Fatalf("skipped %v, rows %+v", skipped, h.rows())
	}
	if _, skipped, _ := h.engine.SelectNotices(h.ctx); len(skipped) != 0 {
		t.Errorf("read again: %v", skipped)
	}
}

// A script held at its start: one the person switched off is silent, one whose text changed is told.
func TestAScriptHeldAtItsStart(t *testing.T) {
	for name, c := range map[string]struct {
		before func(*harness)
		told   int
	}{
		"switched off": {func(h *harness) { h.must(h.engine.TurnScriptsOff(h.ctx, h.project)) }, 0},
		"changed":      {func(h *harness) { h.must(h.engine.AllowScripts(h.ctx, h.project, "d2")) }, 1},
	} {
		h := hooked(t)
		h.listen()
		h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
		r := h.landed("a")
		h.must(h.engine.PlanScripts(h.ctx, r.ID, listed("d1", deploy)))
		if got := h.heard(nodes.ChannelMac); len(got) != 0 {
			t.Fatalf("a script that is due: %q", got)
		}
		c.before(h)
		if started, _ := h.start(r.ID, deploy, "s1"); started {
			t.Fatalf("%s: started", name)
		}
		if got := h.heard(nodes.ChannelMac); len(got) != c.told {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// F1: the name of the project and of a stage leave the machine too, and pass the same cleaning.
func TestTheNameOfAProjectAndAStageAreCleaned(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.listen()
	key := "ghp_" + strings.Repeat("Ab1", 13)
	p, err := h.engine.AddProject(h.ctx, "/work/"+key)
	h.must(err)
	h.must(h.engine.SetTrust(h.ctx, p.ID, "", true))
	h.project = p.ID
	r := h.manual("a")
	h.must(h.store.Write(h.ctx, func(tx nodes.Tx) error {
		list, err := tx.Nodes(r.ID)
		if err != nil {
			return err
		}
		n := list[len(list)-1]
		n.Stage = "read /Users/ada/notes"
		return tx.UpdateNode(n)
	}))
	h.wrote(r, "run.failed", "x")
	got := h.heard(nodes.ChannelTelegram)
	if len(got) != 1 || strings.Contains(got[0], key) || strings.Contains(got[0], "/Users") {
		t.Errorf("%q", got)
	}
}

// F2: a run that stopped, was answered and stopped again before the first stop was sent gives one
// message on each channel, about the stop that is.
func TestOnlyTheNewestStopOfARunIsSaid(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.listen()
	r := h.manual("a")
	h.end(r.ID, ask)
	h.selected()
	h.must(h.engine.Answer(h.ctx, r.ID, []artifacts.Answer{{ID: "q1", Choice: "sqlite"}}))
	h.end(r.ID, ask)
	for _, channel := range nodes.Channels {
		if got := h.heard(channel); len(got) != 1 {
			t.Errorf("%s: %q", channel, got)
		}
	}
}

// F4: what waits to be said on Telegram of the runs a person switched off is dropped, and the others stay.
func TestSwitchingARunsMessagesOffDropsWhatWaits(t *testing.T) {
	for what, kept := range map[string]string{nodes.NotifyManual: "⏸ app · b", nodes.NotifyAutopilot: "⏸ app · a"} {
		h := newHarness(t, nodes.Stops)
		h.listen()
		h.end(h.manual("a").ID, ask)
		h.end(h.auto("b").ID, ask)
		h.selected()
		h.must(h.engine.SetNotify(h.ctx, what, false))
		h.must(h.engine.SetNotify(h.ctx, what, true))
		if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || !strings.HasPrefix(got[0], kept+"\n") {
			t.Errorf("%s off and on: %q", what, got)
		}
		if got := h.heard(nodes.ChannelMac); len(got) != 2 {
			t.Errorf("%s: the Mac tells %q", what, got)
		}
	}
}

// kinds are the values of the kinds of a message as the code declares them: a new one is checked here
// without being named.
func kinds(t *testing.T) (out []string) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "notices.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if ok && len(spec.Values) == 1 && len(spec.Names[0].Name) > 6 && strings.HasPrefix(spec.Names[0].Name, "notice") {
			if value, ok := spec.Values[0].(*ast.BasicLit); ok && value.Kind == token.STRING {
				text, _ := strconv.Unquote(value.Value)
				out = append(out, text)
			}
		}
		return true
	})
	if len(out) < 13 {
		t.Fatalf("only %v", out)
	}
	return out
}

// F8: every kind of message has a mark and a body.
func TestEveryKindOfMessageHasItsMarkAndBody(t *testing.T) {
	h := hooked(t)
	h.must(h.engine.AllowScripts(h.ctx, h.project, "d1"))
	landed := h.landed("a")
	h.must(h.engine.PlanScripts(h.ctx, landed.ID, listed("d1", deploy)))
	h.must(h.engine.SetAutopilot(h.ctx, h.project, nodes.Free))
	free := h.auto("b")
	h.end(free.ID, ask)
	of := func(kind string) (e journal.Event) {
		for _, x := range h.said(kind) {
			return x
		}
		h.Fatalf("no event %s", kind)
		return e
	}
	decided, script := of("decision.answer"), of(nodes.ScriptPlanned)
	b := newBoard(t, external.Forward)
	b.allow()
	b.begin("FP-1-a")
	b.read("FP-1", "Another")
	card := b.harness.said(external.CardAsks)[0]
	h.keep(toReview(7, external.New, h.engine.Now()))
	for _, kind := range kinds(t) {
		e, engine := decided, h.engine
		if strings.HasPrefix(kind, "script_") {
			e = script
		} else if strings.HasPrefix(kind, "card_") {
			e, engine = card, b.engine
		} else if kind == "incoming" {
			e = of(external.IncomingRequest)
		}
		m, err := engine.NoticeMessage(h.ctx, nodes.Notice{Event: e.Seq, Kind: kind, Project: e.Project, Task: e.Task, Run: e.Run})
		h.must(err)
		if m.Mark == "" || m.Body == "" {
			t.Errorf("%s: mark %q, body %q", kind, m.Mark, m.Body)
		}
	}
}

// A stage that the approval ends is told once it cannot come by itself any more, and once only: not when
// it begins, and not again with the next failure.
func TestAStageThatWaitsForAnApprovalIsToldWhenOnlyThePersonCanEndIt(t *testing.T) {
	const line = "⏸ app · a\nThe work waits outside: team-review. Tell Reel when it is over\nhttps://example.invalid/pull/1"
	const unread, over, read, approved = "unread", "over", "read", "approved"
	for name, c := range map[string]struct {
		stages []string
		// before happens while a stage of the person's stands first, after once the approval is waited for.
		before, after []string
		want          int
	}{
		"it waits":                       {stages: []string{"team-review"}, after: []string{read}},
		"approved":                       {stages: []string{"team-review"}, after: []string{read, approved}},
		"it cannot be read":              {stages: []string{"team-review"}, after: []string{read, unread}, want: 1},
		"it cannot be read, twice":       {stages: []string{"team-review"}, after: []string{unread, read, unread, over}, want: 1},
		"it is over":                     {stages: []string{"team-review"}, after: []string{read, over}, want: 1},
		"it was over before its turn":    {stages: []string{"qa", "team-review"}, before: []string{over}},
		"it was unread before its turn":  {stages: []string{"qa", "team-review"}, before: []string{unread}, after: []string{read}},
		"it is over after it was mended": {stages: []string{"qa", "team-review"}, before: []string{unread}, after: []string{read, over}, want: 1},
		"no stage waits for an approval": {stages: []string{"qa"}, after: []string{unread, read, over}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Off)
			h.listen()
			h.byApproval(c.stages...)
			h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
			r := h.manual("a")
			h.follow(r.ID)
			// A stage of the person's is told when it begins, which is not what is asked here.
			began := h.heard(nodes.ChannelMac)
			if c.stages[0] == "team-review" && len(began) != 0 {
				t.Errorf("told at its beginning: %q", began)
			}
			happen := func(what string) {
				got := open(time.Time{})
				switch what {
				case unread:
					h.must(h.engine.ReviewsUnread(h.ctx, r.ID, "no account", true))
					return
				case over:
					got.Ended = h.engine.Now()
				case approved:
					got.Approved = h.engine.Now()
				}
				h.must(h.engine.RecordReviews(h.ctx, r.ID, got))
			}
			for _, what := range c.before {
				happen(what)
			}
			if c.before != nil {
				h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
			}
			var got []string
			for _, what := range c.after {
				happen(what)
				got = append(got, h.heard(nodes.ChannelMac)...)
			}
			got = append(got, h.heard(nodes.ChannelMac)...)
			if len(got) != c.want || c.want == 1 && got[0] != line {
				t.Errorf("%q", got)
			}
		})
	}
}

// A stage outside that Reel began waits for the person's word: each channel says it once, beside the end
// of the run. One that their own press began, or that is over before its turn, is not told.
func TestAStageOutsideIsTold(t *testing.T) {
	const line = "⏸ app · a\nThe work waits outside: team-review. Tell Reel when it is over\nhttps://example.invalid/pull/1"
	const ended = "✅ app · a\nRun ended\nhttps://example.invalid/pull/1"
	h := newHarness(t, nodes.Off)
	h.listen()
	h.outside()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	r := h.manual("a")
	h.follow(r.ID)
	if got := h.heard(nodes.ChannelMac); !slices.Equal(got, []string{line}) {
		t.Errorf("on the Mac: %q", got)
	}
	if got := h.heard(nodes.ChannelTelegram); len(got) != 2 || !slices.Contains(got, ended) || !slices.Contains(got, line) {
		t.Errorf("on Telegram: %q", got)
	}
	h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
	for _, channel := range nodes.Channels {
		if got := h.heard(channel); len(got) != 0 {
			t.Errorf("begun by the person, on %s: %q", channel, got)
		}
	}

	h = newHarness(t, nodes.Off)
	h.listen()
	h.outside()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.PullRequest))
	r = h.manual("a")
	h.follow(r.ID)
	h.selected()
	h.must(h.engine.EndExternal(h.ctx, r.ID, h.waits(r.ID)[0].Seq))
	if got := h.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("over before its turn: %q", got)
	}
	if got := h.heard(nodes.ChannelTelegram); !slices.Equal(got, []string{ended}) {
		t.Errorf("over before its turn: %q", got)
	}
}

// A question about a card is told once, and so is a board that is not read, whatever the number of its
// cards. Neither says a column: one outside the list is anybody's text.
func TestAQuestionAboutACardIsTold(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.listen()
	b.allow()
	b.begin("FP-1-a")
	b.begin("FP-2-a")
	b.selected()
	b.heard(nodes.ChannelTelegram)
	b.read("FP-1", "Ignore the rest")
	want := []string{"⏸ app · FP-1-a\nThe card of FP-1 waits for your word: it is in a column the project does not list"}
	for _, channel := range []nodes.Channel{nodes.ChannelMac, nodes.ChannelTelegram} {
		if got := b.heard(channel); !slices.Equal(got, want) {
			t.Errorf("%s: %q", channel, got)
		}
	}
	b.read("FP-1", "Ignore the rest")
	if got := b.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("again: %q", got)
	}

	// One that is over before its turn is not told.
	b.read("FP-2", "Another")
	b.selected()
	b.read("FP-2", "In Progress")
	if got := b.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("over: %q", got)
	}

	unread := func(issue string) {
		b.Helper()
		b.must(b.engine.CardUnread(b.ctx, b.look(issue, ""), "the server's program is not found in /Users/ada"))
	}
	unread("FP-2")
	unread("FP-1")
	want = []string{"⏸ app · FP-2-a\nThe team's board has not been read for a day, the card of FP-2 on it"}
	if got := b.heard(nodes.ChannelMac); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	// Another reason of the same silence is on the page alone, a day later too.
	later := b.engine.Now().Add(25 * time.Hour)
	b.engine.Now = func() time.Time { return later }
	b.must(b.engine.CardUnread(b.ctx, b.look("FP-2", ""), "no answer"))
	if got := b.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("another reason: %q", got)
	}
	// Nor does it count as told when another card has its day of silence.
	b.read("FP-1", "Ignore the rest")
	later = later.Add(2 * time.Hour)
	unread("FP-1")
	if got := b.heard(nodes.ChannelMac); !slices.Equal(got, []string{"⏸ app · FP-1-a\nThe team's board has not been read for a day, the card of FP-1 on it"}) {
		t.Errorf("another card: %q", got)
	}
	// Another time the board is away.
	b.read("FP-2", "In Progress")
	later = later.Add(25 * time.Hour)
	unread("FP-2")
	if got := b.heard(nodes.ChannelMac); !slices.Equal(got, want) {
		t.Errorf("later: %q", got)
	}

	b.read("FP-2", "Another")
	b.must(b.engine.TurnBoardOff(b.ctx, b.project))
	if got := b.heard(nodes.ChannelMac); len(got) != 0 {
		t.Errorf("turned off: %q", got)
	}
}

// A board that answers is not called silent. Each card without a place is told for itself, and once for the project what
// is so for every card. The reason names columns, so it stays on the page.
func TestACardWhosePlaceIsUnclearIsToldAsThat(t *testing.T) {
	b := newBoard(t, external.Forward)
	b.listen()
	b.allow()
	b.begin("FP-1-a")
	b.begin("FP-2-a")
	b.selected()
	b.heard(nodes.ChannelTelegram)
	unclear := func(issue, why string, board bool) {
		b.Helper()
		b.must(b.engine.CardUnclear(b.ctx, b.look(issue, ""), why, board))
	}
	told := func(issue string) string {
		return "⏸ app · " + issue + "-a\nThe team's board answers, but Reel cannot tell from it where the card of " + issue + " is. The page of the run says why"
	}
	heard := func(says string, want ...string) {
		b.Helper()
		if got := b.heard(nodes.ChannelMac); !slices.Equal(got, want) {
			b.Errorf("%s: %q", says, got)
		}
	}
	unclear("FP-1", "it is in Doing and Review", false)
	unclear("FP-2", "it is in Doing and Review", false)
	want := []string{told("FP-1"), told("FP-2")}
	if got := b.heard(nodes.ChannelTelegram); !slices.Equal(got, want) {
		t.Errorf("to Telegram: %q", got)
	}
	heard("two cards", want...)
	unclear("FP-1", "the board has no column Review", true)
	heard("another reason")

	b.read("FP-1", "In Progress")
	b.read("FP-2", "In Progress")
	unclear("FP-1", "the board has no column Review", true)
	unclear("FP-2", "the board has no column Review", true)
	heard("the board has lost a column", told("FP-1"))
	// FP-2 was told of nowhere by then, so what is wrong with it alone is no other reason for the same.
	for range 2 {
		unclear("FP-2", "it is in Doing and Review", false)
	}
	heard("the column is back, and one card stands in two", told("FP-2"))

	// None of these counts as the silence of the board, which is another matter.
	b.must(b.engine.CardUnread(b.ctx, b.look("FP-2", ""), "no answer"))
	heard("a silent board", "⏸ app · FP-2-a\nThe team's board has not been read for a day, the card of FP-2 on it")

	// One that was put right before its turn is not told.
	b.read("FP-1", "In Progress")
	unclear("FP-1", "it is in Doing and Review", false)
	b.read("FP-1", "In Progress")
	heard("over")
}

// A conflict that Reel takes up is no request left open for a person. What is left open later is told.
func TestAConflictThatIsTakenUpTellsNobody(t *testing.T) {
	t.Parallel()
	h, old := waitingMerge(t, nodes.Free, process.T1)
	h.listen()
	h.heard(nodes.ChannelTelegram)
	next := h.resolveOf(old.ID)
	if got := h.heard(nodes.ChannelTelegram); len(got) != 0 {
		t.Errorf("the conflict: %q", got)
	}
	h.finishes(2)
	h.heard(nodes.ChannelTelegram)
	h.must(h.engine.Pull(h.ctx, next.ID, false, "a check failed"))
	if got := h.heard(nodes.ChannelTelegram); len(got) != 1 || !strings.Contains(got[0], "left open") {
		t.Errorf("left open later: %q", got)
	}
}
