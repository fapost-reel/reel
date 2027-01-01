package nodes_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
)

const agreed = "Keep it in one file."

// talker plays the lead: which conversation is alive, by run.
type talker struct {
	*harness
	live map[string]string
	n    int
}

func talking(h *harness) *talker {
	t := &talker{harness: h, live: map[string]string{}}
	h.engine.Talking = func(run string) bool { return t.live[run] != "" }
	return t
}

// open begins a conversation about the newest node of the stage.
func (h *talker) open(run, stage string) string {
	h.Helper()
	h.n++
	name := "dialog-" + string(rune('a'+h.n))
	h.must(h.engine.TalkStarted(h.ctx, run, h.latest(run, stage).ID, name))
	h.live[run] = name
	return name
}

// end closes the conversation of the run.
func (h *talker) close(run string, how nodes.TalkEnd, draft string) {
	h.Helper()
	name := h.live[run]
	delete(h.live, run)
	var content []byte
	if draft != "" {
		content = []byte(draft)
	}
	h.must(h.engine.TalkEnded(h.ctx, run, name, how, content))
}

// agree has a whole conversation about the stage that leaves a draft, and returns its digest.
func (h *talker) agree(run, stage, text string) string {
	h.Helper()
	h.open(run, stage)
	h.close(run, nodes.TalkDrafted, text)
	return h.talkOf(run).Draft
}

func (h *talker) confirm(run, stage, text string, takeBack ...string) {
	h.Helper()
	h.must(h.engine.ConfirmAgreement(h.ctx, run, h.agree(run, stage, text), text, append([]string{}, takeBack...)))
}

func (h *harness) latest(run, stage string) (found nodes.Node) {
	h.Helper()
	for _, n := range h.nodesOf(run) {
		if n.Stage == stage {
			found = n
		}
	}
	if found.ID == "" {
		h.Fatalf("no node of %s", stage)
	}
	return found
}

func (h *harness) talkOf(run string) (t nodes.Talk) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { t, err = nodes.TalkOf(tx, run); return err }))
	return t
}

func (h *harness) art(id string) (a artifacts.Envelope, content string) {
	h.Helper()
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { a, err = tx.Artifact(id); return err }))
	b, err := h.engine.Content.Get(h.ctx, a.Digest)
	h.must(err)
	return a, string(b)
}

// told reports whether the node is given the agreement of the text.
func (h *harness) hasAgreement(n nodes.Node, text string) bool {
	h.Helper()
	return slices.ContainsFunc(n.Inputs, func(id string) bool {
		a, content := h.art(id)
		return a.Kind == artifacts.Answers && strings.Contains(content, text)
	})
}

func (h *harness) is(run string, status nodes.RunStatus, need nodes.Need) {
	h.Helper()
	if r := h.run(run); r.Status != status || r.Need != need {
		h.Fatalf("the run is %s %q %q, want %s %q", r.Status, r.Need, r.Reason, status, need)
	}
}

// analysed is a manual T1 run whose analysis is done, with implement not begun.
func analysed(t *testing.T) (*talker, nodes.Run) {
	h := talking(newHarness(t, nodes.Off))
	r := h.manual("a")
	h.end(r.ID, output(artifacts.Specification))
	return h, r
}

func TestOneTalkOfARun(t *testing.T) {
	h, r := analysed(t)
	first := h.open(r.ID, "analyze")
	if err := h.engine.TalkStarted(h.ctx, r.ID, h.node(r.ID).ID, "dialog-other"); !refused(err) {
		t.Fatalf("a second conversation: %v", err)
	}
	for name, err := range map[string]error{
		"resume": h.engine.Resume(h.ctx, r.ID, ""), "take back": h.engine.TakeBack(h.ctx, r.ID, ""),
		"go on": h.engine.LeaveTalk(h.ctx, r.ID),
	} {
		if !refused(err) {
			t.Errorf("%s while talking: %v", name, err)
		}
	}
	h.close(r.ID, nodes.TalkDone, "")
	h.must(h.engine.TalkEnded(h.ctx, r.ID, first, nodes.TalkBroke, nil))
	if got := h.talkOf(r.ID); got.Name != first || got.End != nodes.TalkDone || got.Node != h.latest(r.ID, "analyze").ID || got.Holds {
		t.Errorf("%+v", got)
	}
	if err := h.engine.TalkStarted(h.ctx, r.ID, h.node(r.ID).ID, first); !refused(err) {
		t.Errorf("a name used again: %v", err)
	}
	h.open(r.ID, "analyze")
	var open []nodes.OpenTalk
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { open, err = nodes.OpenTalks(tx); return err }))
	if len(open) != 1 || open[0].Run.ID != r.ID || open[0].Talk.Name != h.live[r.ID] {
		t.Errorf("%+v", open)
	}
}

func TestATalkWithoutAResultChangesNothing(t *testing.T) {
	h, r := analysed(t)
	before := h.nodesOf(r.ID)
	h.open(r.ID, "analyze")
	h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
	h.close(r.ID, nodes.TalkDone, "")
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
	if after := h.nodesOf(r.ID); len(after) != len(before) || after[len(after)-1].Status != nodes.NodePending {
		t.Fatalf("%+v", after)
	}
	h.follow(r.ID)
	h.is(r.ID, nodes.RunCompleted, nodes.NeedNothing)
}

func TestATalkLiftsOnlyItsOwnPause(t *testing.T) {
	// The person pauses while they talk.
	h, r := analysed(t)
	h.open(r.ID, "analyze")
	h.must(h.engine.Pause(h.ctx, r.ID, "mine"))
	h.is(r.ID, nodes.RunWaiting, nodes.NeedPaused)
	h.close(r.ID, nodes.TalkDone, "")
	h.is(r.ID, nodes.RunWaiting, nodes.NeedPaused)
	h.must(h.engine.LeaveTalk(h.ctx, r.ID))
	h.is(r.ID, nodes.RunWaiting, nodes.NeedPaused)
	// And paused before they talk.
	h.open(r.ID, "analyze")
	h.close(r.ID, nodes.TalkDone, "")
	h.is(r.ID, nodes.RunWaiting, nodes.NeedPaused)
	h.must(h.engine.Resume(h.ctx, r.ID, ""))
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
	// A conversation that broke off holds until the person goes on.
	h.open(r.ID, "analyze")
	h.close(r.ID, nodes.TalkBroke, "")
	h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
	if !h.talkOf(r.ID).Holds {
		t.Error("it holds nothing")
	}
	if err := h.engine.Resume(h.ctx, r.ID, ""); !refused(err) {
		t.Errorf("resumed past a conversation: %v", err)
	}
	h.must(h.engine.LeaveTalk(h.ctx, r.ID))
	h.must(h.engine.LeaveTalk(h.ctx, r.ID))
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
	// One that broke off while the run waits for something else leaves nothing behind.
	h.end(r.ID, ask)
	h.open(r.ID, "analyze")
	h.close(r.ID, nodes.TalkBroke, "")
	if h.talkOf(r.ID).Holds {
		t.Error("it still holds")
	}
}

// A conversation begun over the hold of one that broke off lets the run go only where the person ended it.
func TestAnotherTalkKeepsTheHoldOfABrokenOne(t *testing.T) {
	for how, lets := range map[nodes.TalkEnd]bool{nodes.TalkFailed: false, nodes.TalkBroke: false, nodes.TalkDone: true} {
		t.Run(string(how), func(t *testing.T) {
			h, r := analysed(t)
			h.open(r.ID, "analyze")
			h.close(r.ID, nodes.TalkBroke, "")
			h.open(r.ID, "analyze")
			h.close(r.ID, how, "")
			if lets {
				h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
				return
			}
			h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
			h.must(h.engine.LeaveTalk(h.ctx, r.ID))
			h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
		})
	}
}

// The end of a conversation may be written late, when another has begun.
func TestALateEndSettlesNothingOfTheNext(t *testing.T) {
	for how, next := range map[nodes.TalkEnd]nodes.TalkEnd{nodes.TalkDone: nodes.TalkBroke, nodes.TalkBroke: nodes.TalkFailed} {
		t.Run(string(how), func(t *testing.T) {
			h, r := analysed(t)
			first := h.open(r.ID, "analyze")
			h.live[r.ID] = ""
			h.open(r.ID, "analyze")
			h.close(r.ID, next, "")
			h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
			h.must(h.engine.TalkEnded(h.ctx, r.ID, first, how, nil))
			h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
			if got := h.talkOf(r.ID).End; got != next {
				t.Errorf("the last one ended as %q", got)
			}
		})
	}
}

func TestATalkIsJournalledWithoutItsWords(t *testing.T) {
	h, r := analysed(t)
	name := h.open(r.ID, "analyze")
	h.close(r.ID, nodes.TalkDrafted, "a word of the conversation")
	var cost []journal.Observation
	h.must(h.engine.TalkCost(h.ctx, r.ID, h.latest(r.ID, "analyze").ID, name, 0.4, true))
	h.must(h.engine.TalkCost(h.ctx, r.ID, h.latest(r.ID, "analyze").ID, name, 0, false))
	h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { cost, err = tx.Observations(r.ID); return err }))
	if len(cost) != 2 || cost[0].Attempt != name || cost[0].Availability != journal.Estimated || *cost[0].Value != 0.4 ||
		cost[1].Availability != journal.Unavailable || cost[1].Value != nil {
		t.Errorf("%+v", cost)
	}
	for _, e := range h.events() {
		if strings.Contains(e.Reason, "a word of") {
			t.Errorf("%s says %q", e.Type, e.Reason)
		}
	}
}

func TestAnAgreementRunsTheStageAgain(t *testing.T) {
	h, r := analysed(t)
	old := h.latest(r.ID, "analyze")
	was, content := h.art(old.Output)
	draft := h.agree(r.ID, "analyze", agreed)
	h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
	if got := h.talkOf(r.ID); got.Draft != artifacts.Digest([]byte(agreed)) || got.DraftNode != old.ID || got.End != nodes.TalkDrafted {
		t.Fatalf("%+v", got)
	}
	redo, err := h.engine.Redo(h.ctx, r.ID, old.ID)
	h.must(err)
	// A stage that has not begun does not run "again".
	if redo.Why != "" || redo.Stage != "analyze" || redo.Stops || len(redo.Then) != 0 {
		t.Fatalf("%+v", redo)
	}
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, "  "+agreed+" Edited.\n", nil))
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
	now := h.node(r.ID)
	if now.Stage != "analyze" || now.From != old.ID || !h.hasAgreement(now, agreed+" Edited.") || !slices.Contains(now.Inputs, old.Output) || !slices.Contains(now.Inputs, r.Brief) {
		t.Fatalf("%+v", now)
	}
	if after, same := h.art(old.Output); after.Digest != was.Digest || same != content {
		t.Error("the old result changed")
	}
	nodesNow := h.nodesOf(r.ID)
	if implement := nodesNow[len(nodesNow)-2]; implement.Stage != "implement" || implement.Status != nodes.NodeCancelled {
		t.Errorf("%+v", implement)
	}
	if got := h.talkOf(r.ID); got.Draft != "" || got.Holds {
		t.Errorf("%+v", got)
	}
	h.follow(r.ID)
	h.is(r.ID, nodes.RunCompleted, nodes.NeedNothing)
}

func TestAnAgreementIsTakenOnce(t *testing.T) {
	h, r := analysed(t)
	draft := h.agree(r.ID, "analyze", agreed)
	if err := h.engine.ConfirmAgreement(h.ctx, r.ID, artifacts.Digest([]byte("older")), agreed, nil); !refused(err) {
		t.Errorf("a draft that is not there: %v", err)
	}
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, agreed, nil))
	count := len(h.nodesOf(r.ID))
	for name, err := range map[string]error{
		"twice": h.engine.ConfirmAgreement(h.ctx, r.ID, draft, agreed, nil),
		"drop":  h.engine.DropAgreement(h.ctx, r.ID, draft),
	} {
		if !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(h.nodesOf(r.ID)) != count {
		t.Error("a node more")
	}
	// The same words agreed again are a draft again, and dropped they are gone.
	draft = h.agree(r.ID, "analyze", agreed)
	h.must(h.engine.DropAgreement(h.ctx, r.ID, draft))
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
}

func TestAnAgreementHoldsNoSecret(t *testing.T) {
	h, r := analysed(t)
	secret := "use ghp_" + strings.Repeat("a1B2", 9)
	draft := h.agree(r.ID, "analyze", agreed)
	for name, text := range map[string]string{"a secret": secret, "too long": strings.Repeat("я", 4001), "nothing": " \n"} {
		if err := h.engine.ConfirmAgreement(h.ctx, r.ID, draft, text, nil); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, strings.Repeat("я", 4000), nil))
	// A draft of the agent with a key is not kept, and the run waits for the person.
	h.open(r.ID, "analyze")
	h.close(r.ID, nodes.TalkDrafted, secret)
	if got := h.talkOf(r.ID); got.Draft != "" || got.End != nodes.TalkBroke || !got.Holds {
		t.Errorf("%+v", got)
	}
	if _, err := h.engine.Content.Get(h.ctx, artifacts.Digest([]byte(secret))); err == nil {
		t.Error("the key is kept")
	}
	if _, err := nodes.ParseAgreement([]byte(`{"agreement":"` + secret + `"}`)); err == nil {
		t.Error("the agent is not told")
	}
	if got, err := nodes.ParseAgreement([]byte(`{"agreement":"  yes  "}`)); err != nil || got != "yes" {
		t.Error(got, err)
	}
}

// working is a manual T1 run whose implement is under way.
func working(t *testing.T) (*talker, nodes.Run, nodes.Attempt) {
	h, r := analysed(t)
	return h, r, h.claim(r.ID)
}

func TestAnAgreementOutlivesALateStop(t *testing.T) {
	for name, result := range map[string]executors.Result{"finished first": output(artifacts.Change), "stopped": failure(executors.Cancelled)} {
		t.Run(name, func(t *testing.T) {
			h, r, a := working(t)
			old := h.node(r.ID)
			draft := h.agree(r.ID, "implement", agreed)
			h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
			redo, err := h.engine.Redo(h.ctx, r.ID, old.ID)
			h.must(err)
			if !redo.Stops {
				t.Errorf("%+v", redo)
			}
			h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, draft, agreed, nil))
			asked, err := h.engine.StopRequested(h.ctx, a.ID)
			h.must(err)
			if !asked || len(h.nodesOf(r.ID)) != 2 {
				t.Fatal(asked, h.nodesOf(r.ID))
			}
			h.must(h.engine.Finish(h.ctx, a.ID, result))
			now := h.node(r.ID)
			was := h.nodesOf(r.ID)[1]
			if now.Stage != "implement" || now.ID == old.ID || !h.hasAgreement(now, agreed) {
				t.Fatalf("%+v", now)
			}
			if done := result.Status == executors.Completed; done != (was.Status == nodes.NodeCompleted && was.Output != "") {
				t.Errorf("the old node: %+v", was)
			}
			h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
			h.follow(r.ID)
			h.is(r.ID, nodes.RunCompleted, nodes.NeedNothing)
		})
	}
}

func TestARepeatTakesTheAgreement(t *testing.T) {
	h, r, a := working(t)
	old := h.node(r.ID)
	h.confirm(r.ID, "implement", agreed)
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Undetermined}))
	h.is(r.ID, nodes.RunWaiting, nodes.NeedUnknown)
	h.must(h.engine.Repeat(h.ctx, r.ID))
	h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
	if now := h.node(r.ID); now.ID == old.ID || !h.hasAgreement(now, agreed) {
		t.Fatalf("%+v", now)
	}
	// Agreed while the outcome is unknown: recorded, and the repeat is a new node though attempts are left.
	h, r, a = working(t)
	h.must(h.engine.Finish(h.ctx, a.ID, executors.Result{Status: executors.Undetermined}))
	old = h.node(r.ID)
	h.confirm(r.ID, "implement", agreed)
	h.is(r.ID, nodes.RunWaiting, nodes.NeedUnknown)
	if h.node(r.ID).ID != old.ID {
		t.Fatal("a node beside a process that may run")
	}
	h.must(h.engine.Repeat(h.ctx, r.ID))
	if now := h.node(r.ID); now.ID == old.ID || !h.hasAgreement(now, agreed) {
		t.Fatalf("%+v", now)
	}
	// Proved stopped after a restart, the redo is made at once.
	h, r, a = working(t)
	h.confirm(r.ID, "implement", agreed)
	h.must(h.engine.Recover(h.ctx, proven))
	if now := h.node(r.ID); now.Status != nodes.NodePending || !h.hasAgreement(now, agreed) {
		t.Fatalf("%+v %+v", a, now)
	}
}

func TestNothingIsRedoneOnceShipBegan(t *testing.T) {
	h := talking(newHarness(t, nodes.Free))
	h.source.Proc.Routes[process.T1] = processtest.Shipping(process.T1)
	r := h.auto("a")
	for range 4 {
		stage, _ := r.Route.Stage(h.node(r.ID).Stage)
		h.end(r.ID, output(stage.Output))
	}
	if got := h.node(r.ID).Stage; got != "ship" {
		t.Fatal(got)
	}
	_, _, _, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{})
	h.must(err)
	analyze := h.latest(r.ID, "analyze")
	draft := h.agree(r.ID, "analyze", agreed)
	check := func(want string) {
		t.Helper()
		redo, err := h.engine.Redo(h.ctx, r.ID, analyze.ID)
		h.must(err)
		if !strings.Contains(redo.Why, want) {
			t.Errorf("%q, want %q", redo.Why, want)
		}
		if err := h.engine.ConfirmAgreement(h.ctx, r.ID, draft, agreed, nil); !refused(err) {
			t.Errorf("redone: %v", err)
		}
	}
	check("send")
	h.must(h.engine.Cancel(h.ctx, r.ID, ""))
	check("cancel")
}

func TestAnOlderNodeIsOnlyAskedAbout(t *testing.T) {
	h, r := analysed(t)
	old := h.latest(r.ID, "analyze")
	h.confirm(r.ID, "analyze", agreed)
	redo, err := h.engine.Redo(h.ctx, r.ID, old.ID)
	h.must(err)
	if redo.Why == "" {
		t.Error("an older node is redone")
	}
	draft := h.agree(r.ID, "analyze", agreed)
	h.must(h.engine.DropAgreement(h.ctx, r.ID, draft))
	h.follow(r.ID)
	redo, err = h.engine.Redo(h.ctx, r.ID, h.latest(r.ID, "analyze").ID)
	h.must(err)
	if redo.Why == "" {
		t.Error("a finished run is redone")
	}
}

func TestAClassWaitsForTheTalk(t *testing.T) {
	asks := func(t *testing.T) (*talker, nodes.Run) {
		h := talking(newHarness(t, nodes.Free))
		h.classed(nodes.Free, process.T1, "")
		a := h.claim(h.last().ID)
		h.open(h.last().ID, "analyze")
		h.must(h.engine.Finish(h.ctx, a.ID, fronted(artifacts.Specification, "class: T2")))
		r := h.last()
		h.is(r.ID, nodes.RunWaiting, nodes.NeedClass)
		if err := h.engine.ConfirmClass(h.ctx, r.ID, true); !refused(err) {
			t.Fatalf("confirmed while talking: %v", err)
		}
		return h, r
	}
	h, r := asks(t)
	h.close(r.ID, nodes.TalkDone, "")
	h.is(r.ID, nodes.RunSuperseded, nodes.NeedNothing)
	h.expect("T2 plan", brief, spec)

	h, r = asks(t)
	h.close(r.ID, nodes.TalkDrafted, agreed)
	draft := h.talkOf(r.ID).Draft
	h.is(r.ID, nodes.RunWaiting, nodes.NeedClass)
	if err := h.engine.ConfirmClass(h.ctx, r.ID, false); !refused(err) {
		t.Errorf("declined with a draft: %v", err)
	}
	h.must(h.engine.DropAgreement(h.ctx, r.ID, draft))
	h.is(r.ID, nodes.RunSuperseded, nodes.NeedNothing)

	h, r = asks(t)
	h.close(r.ID, nodes.TalkDrafted, agreed)
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, h.talkOf(r.ID).Draft, agreed, nil))
	if now := h.node(r.ID); now.Stage != "analyze" || !h.hasAgreement(now, agreed) || h.last().ID != r.ID {
		t.Fatalf("%+v", now)
	}
}

func TestTheGateSettlesTheDraft(t *testing.T) {
	for _, mode := range []nodes.Switch{nodes.Off, nodes.Stops} {
		t.Run(string(mode), func(t *testing.T) {
			h := talking(newHarness(t, mode))
			r, _ := h.atTheGate(mode, asked)
			draft := h.agree(r.ID, "design", agreed)
			_, _, digest := h.shown()
			if err := h.engine.AnswerDraft(h.ctx, r.ID, digest, artifacts.Digest([]byte("x")), "", nil, agreed); !refused(err) {
				t.Fatalf("another draft: %v", err)
			}
			h.must(h.engine.AnswerDraft(h.ctx, r.ID, digest, draft, "", nil, agreed))
			h.onward()
			h.goTo("design")
			h.is(r.ID, nodes.RunRunning, nodes.NeedNothing)
			if got := h.talkOf(r.ID); got.Draft != "" || got.Holds {
				t.Errorf("%+v", got)
			}
			h.send(designed(asked + "\nReworked.\n"))
			h.waitsAtTheGate()
			// A yes drops a draft, and one given while the person still talks holds until they are done.
			h.agree(r.ID, "design", agreed)
			h.open(r.ID, "design")
			h.approve()
			h.goTo("implement")
			if _, err := h.engine.Claim(h.ctx, h.node(r.ID).ID); err == nil {
				t.Fatal("the change began while the person talks")
			}
			h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
			if h.talkOf(r.ID).Draft != "" {
				t.Error("the draft outlives the yes")
			}
			h.close(r.ID, nodes.TalkDone, "")
			h.onward()
			h.claim(r.ID)
		})
	}
}

func TestATalkApprovesNothing(t *testing.T) {
	h := talking(newHarness(t, nodes.Off))
	r, _ := h.atTheGate(nodes.Off, asked)
	h.open(r.ID, "design")
	h.close(r.ID, nodes.TalkDone, "")
	h.waitsAtTheGate()
	h.confirm(r.ID, "design", agreed)
	h.goTo("design")
	if len(h.gateDecisions()) != 0 || !h.hasAgreement(h.node(r.ID), agreed) {
		t.Fatalf("%+v", h.gateDecisions())
	}
	h.send(designed(asked + "\nReworked.\n"))
	h.waitsAtTheGate()
}

// Without stops Reel says yes while the person talks about the design: no code begins, and what they
// agree has the design written again, to which that yes does not belong.
func TestAYesOfReelDoesNotOutliveTheAgreement(t *testing.T) {
	h := talking(newHarness(t, nodes.Free))
	h.gated(nodes.Free)
	h.send(designed(asked))
	r := h.last()
	a := h.claim(r.ID)
	h.open(r.ID, "design")
	h.must(h.engine.Finish(h.ctx, a.ID, fronted(artifacts.PlanCheck, "findings: 0")))
	h.goTo("implement")
	h.close(r.ID, nodes.TalkDrafted, agreed)
	h.must(h.engine.ConfirmAgreement(h.ctx, r.ID, h.talkOf(r.ID).Draft, agreed, nil))
	h.onward()
	h.goTo("design")
	h.send(designed(asked + "\nReworked.\n"))
	h.goTo("implement")
	if d := h.gateDecisions(); len(d) != 2 {
		t.Fatalf("%+v", d)
	}
}

func TestAnEarlierStageAgainGoesAlongTheRoute(t *testing.T) {
	h := talking(newHarness(t, nodes.Stops))
	r := h.reading(nodes.Stops)
	h.send(reviewed([]string{"P1 | a.go:1 | it is wrong"}))
	h.goTo("review-standards")
	a := h.claim(r.ID)
	redo, err := h.engine.Redo(h.ctx, r.ID, h.latest(r.ID, "analyze").ID)
	h.must(err)
	if !redo.Stops || !slices.Equal(redo.Then, []string{"implement", process.ReReview, "review-standards"}) && !slices.Equal(redo.Then, []string{"implement", process.ReReview}) {
		t.Errorf("%+v", redo)
	}
	h.confirm(r.ID, "analyze", agreed)
	h.must(h.engine.Finish(h.ctx, a.ID, failure(executors.Cancelled)))
	h.onward()
	h.goTo("analyze")
	h.done("")
	h.goTo("implement")
	if got := h.node(r.ID); h.hasAgreement(got, agreed) || slices.ContainsFunc(got.Inputs, func(id string) bool {
		e, _ := h.art(id)
		return e.Kind == artifacts.Change
	}) {
		t.Errorf("sent to repair past the new analysis: %+v", got)
	}
	if len(h.ledger()) != 1 || len(h.given(artifacts.Findings)) != 1 {
		t.Errorf("the finding is lost: %v", h.ledger())
	}
	h.send(changing(2, ""))
	h.goTo("re-review")
}

func TestADesignReadsTheNewDiscovery(t *testing.T) {
	h := talking(newHarness(t, nodes.Off))
	r, _ := h.atTheGate(nodes.Off, asked)
	h.confirm(r.ID, "discover", agreed)
	h.goTo("discover")
	res := output(artifacts.Discovery)
	res.Artifact = []byte("# Discovery\nfound more\n")
	h.send(res)
	h.goTo("design")
	got := h.given(artifacts.Discovery)
	if len(got) != 1 || !strings.Contains(got[0], "found more") {
		t.Errorf("%q", got)
	}
}

func TestACancelledCheckIsNoCheck(t *testing.T) {
	h := talking(newHarness(t, nodes.Off))
	r, _ := h.gated(nodes.Off)
	h.send(designed(asked))
	h.goTo("plan-check")
	h.confirm(r.ID, "design", agreed)
	h.goTo("design")
	h.send(designed(asked))
	h.goTo("plan-check")
}

func TestReadersAreToldTheAgreement(t *testing.T) {
	h := talking(newHarness(t, nodes.Off))
	r := h.classed(nodes.Off, process.T2, process.Lean)
	h.done("")
	h.send(changing(1, ""))
	h.goTo("review-behaviour")
	h.confirm(r.ID, "analyze", "the analysis word")
	h.goTo("analyze")
	h.done("")
	h.goTo("implement")
	h.send(changing(2, ""))
	h.goTo("review-behaviour")
	h.confirm(r.ID, "implement", "the change word")
	h.goTo("implement")
	if n := h.node(r.ID); !h.hasAgreement(n, "the change word") || h.hasAgreement(n, "the analysis word") {
		t.Fatalf("%+v", h.reads())
	}
	h.send(changing(3, ""))
	for range 6 {
		if h.last().Status != nodes.RunRunning {
			break
		}
		n := h.node(r.ID)
		if !h.hasAgreement(n, "the change word") || !h.hasAgreement(n, "the analysis word") {
			t.Errorf("%s is not told", n.Stage)
		}
		stage, _ := h.last().Route.Stage(n.Stage)
		if stage.Output == artifacts.Review {
			h.send(clean())
		} else {
			h.done("")
		}
	}
	h.is(r.ID, nodes.RunCompleted, nodes.NeedNothing)
}

// A run that finishes while a conversation goes on has its merge held for the conversation, which
// its end may let go; a person's own hold is not one of these.
func TestAHoldForAConversationIsTold(t *testing.T) {
	h := talking(newHarness(t, nodes.Off))
	h.shipping()
	h.must(h.engine.SetReach(h.ctx, h.project, reach.Merge))
	r := h.manual("a")
	for _, kind := range []artifacts.Kind{artifacts.Specification, artifacts.Change, artifacts.Verification, artifacts.Knowledge} {
		h.end(r.ID, output(kind))
	}
	analyze := h.latest(r.ID, "analyze")
	ship := h.claim(r.ID)
	h.must(h.engine.TalkStarted(h.ctx, r.ID, analyze.ID, "dialog-one"))
	h.live[r.ID] = "dialog-one"
	h.must(h.engine.Finish(h.ctx, ship.ID, output(artifacts.PullRequest)))
	held := func() (by bool) {
		t.Helper()
		h.must(h.store.Read(h.ctx, func(tx nodes.Tx) (err error) { by, err = nodes.HeldByTalk(tx, r.ID); return err }))
		return by
	}
	if !held() {
		t.Fatalf("not held for the conversation: %+v", h.run(r.ID))
	}
}

// A run that waits after a conversation is told to a person who is away from it: when the conversation
// broke off, or when the stage under way ends later. While they talk they are told nothing.
func TestARunLeftByAConversationIsTold(t *testing.T) {
	const line = "The conversation about the run is over, and it waits for you"
	said := func(h *talker, want ...string) {
		t.Helper()
		var got []string
		for _, text := range h.heard(nodes.ChannelMac) {
			got = append(got, lastLine(text))
		}
		if !slices.Equal(got, want) {
			t.Errorf("told %q, want %q", got, want)
		}
	}
	idle := func(t *testing.T) (*talker, nodes.Run) {
		h, r := analysed(t)
		h.listen()
		h.heard(nodes.ChannelMac)
		h.open(r.ID, "analyze")
		h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
		said(h)
		return h, r
	}
	for how, want := range map[nodes.TalkEnd][]string{nodes.TalkBroke: {line}, nodes.TalkDone: nil, nodes.TalkDrafted: nil} {
		t.Run(string(how), func(t *testing.T) {
			h, r := idle(t)
			h.close(r.ID, how, "Keep it short.")
			said(h, want...)
			said(h)
		})
	}
	t.Run("the stage ends later", func(t *testing.T) {
		h, r := analysed(t)
		h.listen()
		implement := h.claim(r.ID)
		h.open(r.ID, "analyze")
		h.close(r.ID, nodes.TalkBroke, "")
		said(h)
		h.must(h.engine.Finish(h.ctx, implement.ID, output(artifacts.Change)))
		if _, err := h.engine.Claim(h.ctx, h.node(r.ID).ID); err == nil {
			t.Fatal("the next stage began")
		}
		h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
		said(h, line)
	})
	t.Run("held after the person ended it", func(t *testing.T) {
		h, r := idle(t)
		h.close(r.ID, nodes.TalkHeld, "")
		h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
		said(h)
	})
	// One stop is one message, however many conversations break off over it and whenever it is sent.
	for _, sent := range []bool{true, false} {
		t.Run("two break off over one stop, sent between them "+strconv.FormatBool(sent), func(t *testing.T) {
			h, r := analysed(t)
			h.listen()
			implement := h.claim(r.ID)
			h.open(r.ID, "analyze")
			h.close(r.ID, nodes.TalkBroke, "")
			h.must(h.engine.Finish(h.ctx, implement.ID, output(artifacts.Change)))
			_, _ = h.engine.Claim(h.ctx, h.node(r.ID).ID)
			h.is(r.ID, nodes.RunWaiting, nodes.NeedDiscussed)
			h.selected()
			if sent {
				said(h, line)
			}
			h.open(r.ID, "analyze")
			h.close(r.ID, nodes.TalkBroke, "")
			if sent {
				said(h)
			} else {
				said(h, line)
			}
			h.open(r.ID, "analyze")
			h.close(r.ID, nodes.TalkBroke, "")
			said(h)
		})
	}
	t.Run("talked about again before it is said", func(t *testing.T) {
		h, r := idle(t)
		h.close(r.ID, nodes.TalkBroke, "")
		h.selected()
		h.open(r.ID, "analyze")
		said(h)
	})
}

// A pull request that a conversation held is left open when it broke off, and that is told once,
// whichever comes first; what the person held themself is not.
func TestAPullRequestLeftByAConversationIsTold(t *testing.T) {
	for name, c := range map[string]struct {
		hold  string
		how   nodes.TalkEnd
		first bool
		want  int
		// unread: nobody looks at the journal between the two.
		unread bool
	}{
		"left while they talk":        {nodes.TalkHold, nodes.TalkBroke, true, 1, false},
		"left and broken off at once": {nodes.TalkHold, nodes.TalkBroke, true, 1, true},
		"left after it broke off":     {nodes.TalkHold, nodes.TalkBroke, false, 1, false},
		"the person ended it":         {nodes.TalkHold, nodes.TalkDone, true, 0, false},
		"the person held the merge":   {"not today", nodes.TalkBroke, true, 0, false},
		"held by them, left at last":  {"not today", nodes.TalkBroke, false, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			plain, r := sentRun(t, nil)
			h := talking(plain)
			h.heard(nodes.ChannelMac)
			h.open(r.ID, "analyze")
			h.wrote(r, "pull.hold", c.hold)
			left := func() { h.wrote(r, nodes.PullLeft, nodes.LeftHeld) }
			if c.first {
				left()
				if c.unread {
					// Left and broken off before the next look at the journal.
				} else if got := h.heard(nodes.ChannelMac); len(got) != 0 {
					t.Errorf("told %q while they talk", got)
				}
			}
			h.close(r.ID, c.how, "")
			if !c.first {
				h.selected()
				left()
			}
			got := h.heard(nodes.ChannelMac)
			// Another one that breaks off over it says nothing new.
			h.open(r.ID, "analyze")
			h.close(r.ID, nodes.TalkBroke, "")
			if c.how == nodes.TalkBroke {
				got = append(got, h.heard(nodes.ChannelMac)...)
			}
			if len(got) != c.want || c.want == 1 && !strings.Contains(got[0], "The pull request was left open") {
				t.Errorf("told %q", got)
			}
		})
	}
}
