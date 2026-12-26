package nodes_test

import (
	"context"
	"math"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
)

func (h *harness) events() (list []journal.Event) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Events(0, 0); return err }))
	return list
}

func (h *harness) attemptsOf(node string) (list []nodes.Attempt) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Attempts(node); return err }))
	return list
}

func (h *harness) decisions(run string) (list []nodes.Decision) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Decisions(run); return err }))
	return list
}

// An executor that cannot be reached is nobody's failed task: the run waits for a person, who
// mends the access and repeats.
func TestAFailureOfAccessDoesNotBurnTheTask(t *testing.T) {
	for _, position := range []nodes.Switch{nodes.Off, nodes.Stops, nodes.Free} {
		for _, kind := range []executors.ErrorKind{executors.Authentication, executors.Configuration} {
			t.Run(string(position)+" "+string(kind), func(t *testing.T) {
				h := newHarness(t, position)
				start := h.auto
				if position == nodes.Off {
					start = h.manual
				}
				r := start("a")
				n := h.node(r.ID)
				h.end(r.ID, failure(kind))
				if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAccess {
					t.Fatalf("%s %s, want waiting for access", got.Status, got.Need)
				}
				if _, err := h.engine.Claim(h.ctx, n.ID); !refused(err) {
					t.Errorf("another attempt: %v", err)
				}
				p := h.projectNow()
				if (p.Suspended != "") != r.Mode.Autopilot() || p.Failures != 0 {
					t.Errorf("suspended %q, %d failures", p.Suspended, p.Failures)
				}
				if position == nodes.Stops {
					h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
					if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAccess {
						t.Errorf("turned free: %s %s", got.Status, got.Need)
					}
				}
				h.must(h.engine.Repeat(h.ctx, r.ID))
				if r.Mode.Autopilot() {
					_, _, err := h.engine.Activate(h.ctx, h.project)
					h.must(err)
				}
				h.follow(r.ID)
				if got := h.run(r.ID).Status; got != nodes.RunCompleted {
					t.Errorf("after the repeat: %s", got)
				}
			})
		}
	}
}

func TestAccessLostOnTheLastAttempt(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	first := h.node(r.ID)
	h.end(r.ID, failure(executors.Network))
	h.end(r.ID, failure(executors.Authentication))
	if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAccess || h.projectNow().Failures != 0 {
		t.Fatalf("%s %s, %d failures", got.Status, got.Need, h.projectNow().Failures)
	}
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if n := h.node(r.ID); n.ID == first.ID || n.From != first.ID {
		t.Errorf("node %+v, want a new one", n)
	}
}

func TestAPersonGivesATaskBack(t *testing.T) {
	h := newHarness(t, nodes.Free)
	take := func(tree string) (nodes.Run, error) {
		return h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/"+tree)
	}
	give := func() error { return h.engine.ReturnToAutopilot(h.ctx, h.project, "a", "try again") }
	returns := func(run string) (n int) {
		for _, d := range h.decisions(run) {
			if d.Kind == "return" && d.By == journal.Person && d.Task == "a" && d.Reason == "try again" {
				n++
			}
		}
		return n
	}

	first := h.auto("a")
	if err := give(); !refused(err) {
		t.Errorf("with a run unfinished: %v", err)
	}
	h.must(h.engine.Cancel(h.ctx, first.ID, "no"))
	if _, err := take("2"); !refused(err) {
		t.Fatalf("taken again by itself: %v", err)
	}
	h.must(give())
	before := len(h.events())
	h.must(give())
	if returns(first.ID) != 1 || len(h.events()) != before {
		t.Errorf("%d returns recorded, %d new events on the repeat", returns(first.ID), len(h.events())-before)
	}
	second, err := take("2")
	h.must(err)
	// Once: the next end needs a person again, a completed one included.
	h.follow(second.ID)
	if _, err := take("3"); !refused(err) {
		t.Fatalf("taken a second time: %v", err)
	}
	h.must(give())
	_, err = take("3")
	h.must(err)

	h.task("fresh")
	before = len(h.events())
	h.must(h.engine.ReturnToAutopilot(h.ctx, h.project, "fresh", ""))
	if len(h.events()) != before {
		t.Error("a task with no run has nothing to be given back from")
	}
	if err := h.engine.ReturnToAutopilot(h.ctx, h.project, "nothing", ""); err == nil {
		t.Error("an unknown task was given back")
	}
}

func TestAnInvalidMeasurementLosesNoWork(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	first := h.node(r.ID)
	zero, five, nan := 0.0, 5.0, math.NaN()
	res := output(artifacts.Specification)
	res.Usage = []journal.Measurement{
		{Metric: "tokens.input", Value: &five, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
		{Metric: "tokens.output", Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
		{Metric: "cost", Value: &zero, Unit: "usd", Source: "result", Availability: journal.Unavailable, MethodVersion: "1"},
		{Metric: "time", Value: &nan, Unit: "s", Source: "result", Availability: journal.Measured, MethodVersion: "1"},
		{Value: &five, Availability: "guessed"},
	}
	h.end(r.ID, res)
	if got := h.attemptsOf(first.ID)[0].Status; got != nodes.AttemptCompleted || h.node(r.ID).Stage != "implement" {
		t.Fatalf("attempt %s at %s", got, h.node(r.ID).Stage)
	}
	var seen []journal.Observation
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { seen, err = tx.Observations(r.ID); return err }))
	if len(seen) != 5 || *seen[0].Value != 5 {
		t.Fatalf("observations %+v", seen)
	}
	for _, o := range seen[1:] {
		if o.Value != nil || o.Availability != journal.Unavailable || o.Validate() != nil {
			t.Errorf("observation %+v, want unavailable", o.Measurement)
		}
	}
	warnings := 0
	for _, e := range h.events() {
		if e.Type == "observation.invalid" && e.Reason != "" {
			warnings++
		}
	}
	if warnings != 4 {
		t.Errorf("%d warnings, want 4", warnings)
	}
}

func TestARepeatedCommandDoesNothingMore(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	cancelled := h.auto("a")
	h.must(h.engine.Cancel(h.ctx, cancelled.ID, "no"))
	led := h.auto("b")
	h.must(h.engine.SetRunMode(h.ctx, led.ID, nodes.AutopilotFree))
	done := h.manual("c")
	h.follow(done.ID)
	h.must(h.engine.Accept(h.ctx, done.ID, true, "good"))

	// A merge that is held already.
	sent := newHarness(t, nodes.Off)
	held := sent.sent("e")
	sent.must(sent.engine.HoldMerge(sent.ctx, held.ID, "not yet"))
	if !sent.pullOf(held.ID).Held {
		t.Fatal("not held")
	}
	paused := h.manual("d")
	a := h.claim(paused.ID)
	h.must(h.engine.Pause(h.ctx, paused.ID, "later"))
	h.must(h.engine.Stop(h.ctx, paused.ID, a.ID, "now"))

	before, decided := len(h.events()), len(h.decisions(led.ID))+len(h.decisions(done.ID))
	if len(h.decisions(paused.ID)) != 2 {
		t.Errorf("%d decisions of a pause and a stop", len(h.decisions(paused.ID)))
	}
	for name, repeat := range map[string]func() error{
		"Cancel":          func() error { return h.engine.Cancel(h.ctx, cancelled.ID, "no") },
		"SetAutopilot":    func() error { return h.engine.SetAutopilot(h.ctx, h.project, nodes.Stops) },
		"SetRunMode":      func() error { return h.engine.SetRunMode(h.ctx, led.ID, nodes.AutopilotFree) },
		"ResumeAutopilot": func() error { return h.engine.ResumeAutopilot(h.ctx, h.project) },
		"Accept":          func() error { return h.engine.Accept(h.ctx, done.ID, true, "good") },
		"Pause":           func() error { return h.engine.Pause(h.ctx, paused.ID, "again") },
		"Stop":            func() error { return h.engine.Stop(h.ctx, paused.ID, a.ID, "again") },
		"Resume":          func() error { return h.engine.Resume(h.ctx, led.ID, "") },
		"HoldMerge": func() error {
			before := len(sent.events())
			err := sent.engine.HoldMerge(sent.ctx, held.ID, "")
			if len(sent.events()) != before {
				t.Error("the second hold was written")
			}
			return err
		},
	} {
		if err := repeat(); err != nil {
			t.Errorf("%s again: %v", name, err)
		}
		if got := len(h.events()); got != before {
			t.Errorf("%s again wrote %d events", name, got-before)
			before = got
		}
	}
	if got := len(h.decisions(led.ID)) + len(h.decisions(done.ID)); got != decided {
		t.Errorf("%d new decisions", got-decided)
	}
	if err := h.engine.Accept(h.ctx, done.ID, false, ""); !refused(err) {
		t.Errorf("another verdict: %v", err)
	}
	if err := h.engine.Cancel(h.ctx, done.ID, ""); !refused(err) {
		t.Errorf("cancelling a completed run: %v", err)
	}
}

func TestEveryEventSaysWhichReelWroteIt(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	h.claim(r.ID)
	h.must(h.engine.Record(h.ctx, h.attemptsOf(h.node(r.ID).ID)[0].ID, executors.Event{Type: "started"}))
	list := h.events()
	for _, e := range list {
		if e.Version != "reel-test" {
			t.Errorf("%s carries the version %q", e.Type, e.Version)
		}
	}
}

func TestAnEngineWithoutAVersionWritesNothing(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.engine.Version = ""
	before := len(h.events())
	if _, err := h.engine.AddProject(h.ctx, "/work/other"); !refused(err) || len(h.events()) != before {
		t.Errorf("AddProject = %v, %d new events", err, len(h.events())-before)
	}
}

// interleaved runs one other command right after the first Read, where a command of the daemon
// could commit between what a person's command read and what it writes.
type interleaved struct {
	nodes.Store
	between func()
}

func (s *interleaved) Read(ctx context.Context, fn func(nodes.Tx) error) error {
	err := s.Store.Read(ctx, fn)
	if between := s.between; between != nil {
		s.between = nil
		between()
	}
	return err
}

// beside is an engine whose first Read is followed by another command of the plain engine.
func (h *harness) beside(between func()) *nodes.Engine {
	e := *h.engine
	e.Store = &interleaved{h.engine.Store, between}
	return &e
}

func (h *harness) artifacts(task string) (list []artifacts.Envelope) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { list, err = tx.Artifacts(h.project, task); return err }))
	return list
}

func TestAModeChangedWhileTheStageAsksPublishesNothingEmpty(t *testing.T) {
	h := newHarness(t, nodes.Stops)
	r := h.auto("a")
	a := h.claim(r.ID)
	racing := h.beside(func() { h.must(h.engine.Finish(h.ctx, a.ID, ask)) })
	if err := racing.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree); !refused(err) {
		t.Errorf("SetRunMode over a moved run: %v", err)
	}
	for _, e := range h.artifacts("a") {
		if e.Digest == "" || e.Size == 0 {
			t.Errorf("published empty: %+v", e)
		}
	}
	h.must(h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotFree))
	if d := h.decisions(r.ID); h.run(r.ID).Status != nodes.RunReady || len(d) != 2 || d[1].Choice != "sqlite" {
		t.Errorf("asked again: %s, %+v", h.run(r.ID).Status, d)
	}
}

type nameless struct{ contents }

func (nameless) Put(context.Context, []byte) (string, error) { return "", nil }

func TestNothingIsPublishedWithoutADigest(t *testing.T) {
	h := newHarness(t, nodes.Off)
	h.engine.Content = nameless{contents{}}
	err := h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T1})
	if !refused(err) || len(h.artifacts("a")) != 0 {
		t.Errorf("CreateTask = %v, %d artifacts", err, len(h.artifacts("a")))
	}
}

// A cancel is a request: it lands when the attempt ends, with everything the attempt brought.
func TestACancelIsNotAFailure(t *testing.T) {
	spent := 7.0
	usage := []journal.Measurement{{Metric: "tokens.input", Value: &spent, Unit: "token", Source: "result", Availability: journal.Measured, MethodVersion: "1"}}
	for name, res := range map[string]executors.Result{
		"stopped":        {Status: executors.Stopped},
		"completed":      output(artifacts.Specification),
		"asked":          ask,
		"crashed":        failure(executors.Crash),
		"lost its login": failure(executors.Authentication),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			r := h.auto("a")
			// The last attempt, where a failure would close the run.
			h.end(r.ID, failure(executors.Crash))
			a := h.claim(r.ID)
			h.must(h.engine.Cancel(h.ctx, r.ID, "changed my mind"))
			if got := h.run(r.ID); got.Status != nodes.RunRunning {
				t.Fatalf("before the attempt ended: %s", got.Status)
			}
			events := len(h.events())
			h.must(h.engine.Cancel(h.ctx, r.ID, "again"))
			if len(h.events()) != events {
				t.Error("the repeated cancel wrote events")
			}
			if err := h.engine.SetRunMode(h.ctx, r.ID, nodes.AutopilotStop); !refused(err) {
				t.Errorf("a change of mode: %v", err)
			}
			res.Model, res.RuntimeVersion, res.TreeHash, res.Usage = "sonnet-5", "2.1", "tree", usage
			h.must(h.engine.Finish(h.ctx, a.ID, res))

			got, n := h.run(r.ID), h.node(r.ID)
			if got.Status != nodes.RunCancelled || got.Reason != "changed my mind" {
				t.Errorf("run %s %q", got.Status, got.Reason)
			}
			wantNode := nodes.NodeCancelled
			if res.Status == executors.Completed {
				wantNode = nodes.NodeCompleted
				if n.Output == "" {
					t.Error("the work of the completed attempt is gone")
				}
			}
			if n.Status != wantNode || len(h.nodesOf(r.ID)) != 1 {
				t.Errorf("node %s of %d", n.Status, len(h.nodesOf(r.ID)))
			}
			last := h.attemptsOf(n.ID)[1]
			if last.Model != "sonnet-5" || last.RuntimeVersion != "2.1" || last.TreeHash != "tree" {
				t.Errorf("attempt %+v", last)
			}
			var seen []journal.Observation
			h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { seen, err = tx.Observations(r.ID); return err }))
			if p := h.projectNow(); len(seen) != 1 || p.Failures != 0 || p.Suspended != "" {
				t.Errorf("%d observations, %d failures, suspended %q", len(seen), p.Failures, p.Suspended)
			}
			d := h.decisions(r.ID)
			if len(d) != 1 || d[0].Kind != "cancel" || d[0].By != journal.Person || d[0].Reason != "changed my mind" {
				t.Errorf("decisions %+v", d)
			}
		})
	}
}

func TestNothingIsClaimedUnderACancel(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	n := h.node(r.ID)
	a := h.claim(r.ID)
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	// The attempt is still the active one; a claim is refused for the cancel as much as for it.
	if _, err := h.engine.Claim(h.ctx, n.ID); !refused(err) {
		t.Errorf("Claim: %v", err)
	}
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Stopped}))
	if got := h.run(r.ID).Status; got != nodes.RunCancelled {
		t.Errorf("run %s", got)
	}
}

func TestACancelOfALostAttempt(t *testing.T) {
	for name, stopped := range map[string]bool{"stopped": true, "not known to be stopped": false} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nodes.Free)
			r := h.auto("a")
			a := h.claim(r.ID)
			h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
			h.must(h.engine.Recover(h.ctx, func(nodes.Run, nodes.Attempt) nodes.Proof {
				return nodes.Proof{ProcessStopped: stopped, CleanTree: true}
			}))
			if got := h.attemptsOf(a.Node)[0].Status; got != nodes.AttemptUnknown {
				t.Fatalf("attempt %s", got)
			}
			if !stopped {
				if got := h.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown {
					t.Fatalf("%s %s", got.Status, got.Need)
				}
				if err := h.engine.Repeat(h.ctx, r.ID); !refused(err) {
					t.Errorf("Repeat: %v", err)
				}
				h.must(h.engine.Cancel(h.ctx, r.ID, "close it"))
			}
			if got := h.run(r.ID).Status; got != nodes.RunCancelled || h.node(r.ID).Status != nodes.NodeCancelled {
				t.Errorf("run %s, node %s", got, h.node(r.ID).Status)
			}
		})
	}
}

func TestAStopNobodyAskedForUsesAnAttempt(t *testing.T) {
	h := newHarness(t, nodes.Off)
	r := h.manual("a")
	h.end(r.ID, executors.Result{Status: executors.Stopped})
	if got := h.attemptsOf(h.node(r.ID).ID)[0].Status; got != nodes.AttemptCancelled || h.run(r.ID).Status != nodes.RunRunning {
		t.Errorf("attempt %s, run %s", got, h.run(r.ID).Status)
	}
}

// A class a person set while the analysis ran is theirs; the raised one does not replace it.
func TestARaisedClassDoesNotOverwriteAnEdit(t *testing.T) {
	h := newHarness(t, nodes.Free)
	route := h.source.Proc.Routes["T1"]
	route.Class, route.Version = "T2", "t2/test"
	h.source.Proc.Routes["T2"] = route
	r := h.auto("a")
	a := h.claim(r.ID)
	edited := h.files["a"]
	edited.Class = process.T3
	h.files["a"] = edited
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Completed, Kind: artifacts.Specification, Artifact: []byte("---\nclass: T2\n---\n# S\n")}))
	if got := h.files["a"].Class; got != process.T3 {
		t.Errorf("the class in the file is %s, want the person's T3", got)
	}
	warned := false
	for _, e := range h.events() {
		warned = warned || e.Type == "task.class_not_written"
	}
	if !warned {
		t.Error("no warning")
	}
}

// Nobody knows how it ended, so its process may still run in the tree: the run is not closed and
// the tree is not given up until a person says so.
func TestACancelledAttemptOfUnknownOutcomeWaits(t *testing.T) {
	h := newHarness(t, nodes.Free)
	r := h.auto("a")
	a := h.claim(r.ID)
	h.must(h.engine.Cancel(h.ctx, r.ID, "no"))
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Undetermined, Model: "sonnet-5"}))
	got, last := h.run(r.ID), h.attemptsOf(a.Node)[0]
	if got.Status != nodes.RunWaiting || got.Need != nodes.NeedUnknown || h.node(r.ID).Status != nodes.NodeWaiting {
		t.Fatalf("run %s %s, node %s", got.Status, got.Need, h.node(r.ID).Status)
	}
	if last.Status != nodes.AttemptUnknown || last.Model != "sonnet-5" || h.projectNow().Failures != 0 || len(h.attemptsOf(a.Node)) != 1 {
		t.Errorf("attempt %+v, %d failures", last, h.projectNow().Failures)
	}
	if _, err := h.engine.Claim(h.ctx, a.Node); !refused(err) {
		t.Errorf("Claim: %v", err)
	}
	if err := h.engine.Repeat(h.ctx, r.ID); !refused(err) {
		t.Errorf("Repeat: %v", err)
	}
	h.must(h.engine.Cancel(h.ctx, r.ID, "close it"))
	if got := h.run(r.ID).Status; got != nodes.RunCancelled || h.projectNow().Failures != 0 {
		t.Errorf("run %s", got)
	}
}

// agentCtx is a context of an action an agent takes through Reel's tools.
func (h *harness) agentCtx() context.Context {
	return nodes.As(h.ctx, journal.Who{Actor: journal.Agent, Conversation: "c-1", Client: "claude-code"})
}

// An agent lifts what an agent paused, and never what a person did. A person who pauses over an
// agent's pause makes it theirs.
func TestAnAgentDoesNotLiftAPersonsPause(t *testing.T) {
	h := newHarness(t, nodes.Off)
	agent := h.agentCtx()
	r := h.manual("a")
	a := h.claim(r.ID)

	// Asked and not yet honoured: a resume and a take back are refused alike.
	h.must(h.engine.Pause(h.ctx, r.ID, ""))
	for name, err := range map[string]error{"resume": h.engine.Resume(agent, r.ID, ""), "take back": h.engine.TakeBack(agent, r.ID, "")} {
		if !refused(err) {
			t.Errorf("%s of a person's pause by an agent: %v", name, err)
		}
	}
	h.must(h.engine.Finish(h.ctx, a.ID, output(artifacts.Specification)))
	h.held(r.ID)
	if err := h.engine.Resume(agent, r.ID, ""); !refused(err) {
		t.Errorf("an agent resumed a person's pause: %v", err)
	}
	h.paused(r.ID)
	h.must(h.engine.Resume(h.ctx, r.ID, ""))

	// An agent's own pause an agent lifts.
	h.must(h.engine.Pause(agent, r.ID, ""))
	asked := h.kind(r.ID, "pause")
	if last := asked[len(asked)-1]; last.By != journal.Agent || last.Conversation != "c-1" || last.Client != "claude-code" {
		t.Errorf("the agent's pause = %+v", last)
	}
	h.must(h.engine.Resume(agent, r.ID, ""))

	// A person's pause over an agent's is written, and then only the person lifts it.
	h.must(h.engine.Pause(agent, r.ID, ""))
	h.must(h.engine.Pause(h.ctx, r.ID, "mine now"))
	if err := h.engine.Resume(agent, r.ID, ""); !refused(err) {
		t.Errorf("an agent resumed what a person had taken over: %v", err)
	}
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
}

// A pause of a conversation is nobody's but the person's who talks.
func TestAnAgentDoesNotLiftAConversationsPause(t *testing.T) {
	h, r := analysed(t)
	h.open(r.ID, "analyze")
	delete(h.live, r.ID)
	if err := h.engine.Resume(h.agentCtx(), r.ID, ""); !refused(err) {
		t.Errorf("an agent resumed the pause of a conversation: %v", err)
	}
}
