package nodes_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

const (
	other  = ".ai/knowledge/features/b.md"
	oldWay = ".ai/knowledge/adr/0001-old.md"
	newWay = ".ai/knowledge/adr/0002-new.md"
)

func decided(id, status, more string) string {
	return "---\nid: " + id + "\ntype: adr\nstatus: " + status + "\ndate: 2026-12-01\nsummary: S.\ndomains: [x]\n" + more + "---\n# " + id + "\n"
}

// looking is a run of a lean T2 whose work waits to be seen: base is the knowledge it began from, after
// what the stage of the knowledge left.
type looking struct {
	*harness
	keeper *keeper
	run    string
	base   map[string]string
}

func lookingAt(t *testing.T, position nodes.Switch, base, after map[string]string, report string) *looking {
	t.Helper()
	h := newHarness(t, position)
	l := &looking{harness: h, keeper: &keeper{left: knows(base), base: knows(base), after: knows(after)}, base: base}
	h.engine.Keeper, h.source.Knows, h.source.Proc = l.keeper, knows(base), processtest.Gated()
	routes := h.source.Proc.Depths[process.Lean]
	route := routes[process.T2]
	route.Stages = slices.Clone(route.Stages)
	route.Stages[len(route.Stages)-1].Settles = true
	for i := range route.Stages {
		// What a stage has to have read is a matter of other tests.
		route.Stages[i].Knowledge = false
	}
	ship := processtest.Shipping(process.T2).Stages
	route.Stages = append(route.Stages, ship[len(ship)-1])
	routes[process.T2] = route
	h.must(h.engine.CreateTask(h.ctx, h.project, nodes.NewTask{ID: "a", Title: "a", Class: process.T2, Depth: process.Lean}))
	start := func() (nodes.Run, error) { return h.engine.StartManual(h.ctx, h.project, "a", "abc") }
	if position != nodes.Off {
		start = func() (nodes.Run, error) {
			return h.engine.StartAutopilot(h.ctx, h.project, "a", "abc", "/work/trees/a")
		}
		h.must(h.engine.SetReach(h.ctx, h.project, reach.Ask))
	}
	r, err := start()
	h.must(err)
	l.run = r.ID
	l.untilSeen(report, after)
	return l
}

// untilSeen leads the run from where it is to the stop before the sending.
func (l *looking) untilSeen(report string, after map[string]string) {
	l.Helper()
	for range 10 {
		if r := l.last(); r.Status != nodes.RunRunning {
			l.Fatalf("the run is %s %s: %s, at %s", r.Status, r.Need, r.Reason, l.stage())
		}
		stage := l.node(l.run).Stage
		switch stage {
		case "implement":
			l.send(changing(1, ""))
		case "review-behaviour":
			l.send(reviewed([]string{"P2 | a.go:1 | no document says why", "P3 | a.go:2 | nor this", "P2 | a.go:3 | and this"}))
		case "consolidate":
			l.knowledge(report, after)
		case process.Ship:
			_, _, held, err := l.engine.ClaimShip(l.ctx, l.node(l.run).ID, nodes.Previewed{})
			l.must(err)
			if !held {
				l.Fatal("not held")
			}
			l.is(l.run, nodes.RunWaiting, nodes.NeedSend)
			return
		default:
			s, _ := l.last().Route.Stage(stage)
			l.send(output(s.Output))
		}
	}
	l.Fatalf("the run does not come to the sending: it is at %s", l.stage())
}

// goesOn gives an autopilot run the place it waits for after a person's word.
func (l *looking) goesOn() {
	l.Helper()
	if l.last().Status == nodes.RunReady {
		l.must(l.activate())
	}
}

// knowledge ends the stage of the knowledge with the tree that holds after.
func (l *looking) knowledge(report string, after map[string]string) {
	l.Helper()
	change, err := artifacts.ParseChange(changing(1, "").Artifact)
	l.must(err)
	var docs []string
	for p, text := range after {
		if was, stood := l.base[p]; !stood || was != text {
			docs = append(docs, p)
		}
	}
	slices.Sort(docs)
	patch := ""
	for _, p := range docs {
		one := patchOf(p)
		if _, stood := l.base[p]; !stood {
			// A new document is in its patch whole.
			one = strings.Replace(one, "+x\n", "+"+strings.ReplaceAll(strings.TrimSuffix(after[p], "\n"), "\n", "\n+")+"\n", 1)
		}
		patch += one
	}
	l.keeper.after = knows(after)
	hash := strings.Repeat("0", 40)
	res := output(artifacts.Knowledge)
	res.Artifact, err = artifacts.EncodeChange(artifacts.ChangeContent{Summary: cmp.Or(report, "# Knowledge\n"), Base: hash, Tree: hash, Patch: change.Patch + patch})
	l.must(err)
	l.send(res)
}

// sent is the knowledge that the stage at the stop is given.
func (l *looking) sent() (a artifacts.Envelope, written artifacts.ChangeContent) {
	l.Helper()
	for _, id := range l.node(l.run).Inputs {
		if x := l.artifact(id); x.Kind == artifacts.Knowledge {
			a = x
		}
	}
	content, err := l.engine.Content.Get(l.ctx, a.Digest)
	l.must(err)
	written, err = artifacts.ParseChange(content)
	l.must(err)
	return a, written
}

func (l *looking) noted() string {
	l.Helper()
	notes, err := l.engine.Notes(l.ctx, l.run)
	l.must(err)
	return strings.Join(notes, "\n")
}

// still is all that a refusal has to leave as it was.
func (l *looking) still() string {
	l.Helper()
	var out []string
	for _, e := range l.events() {
		out = append(out, e.Type)
	}
	for _, n := range l.nodesOf(l.run) {
		out = append(out, n.ID+string(n.Status))
	}
	a, _ := l.sent()
	return strings.Join(append(out, a.ID, string(l.keeper.after.Docs[doc]), string(l.keeper.after.Docs[newWay])), "\n")
}

const noteReport = "---\ntitle: Add the thing\nknowledge: a.md says more and b.md is new.\n---\n# Knowledge\n\n## Repairs\n\n" +
	"- F1 | fixed | " + doc + " says why\n- F2 | fixed | " + doc + " and " + other + " say it\n- F3 | fixed | " + other + " says this\n"

func TestWhatIsLeftOutIsNotSentAndTheRunWaitsToBeSeenAgain(t *testing.T) {
	base := map[string]string{doc: sound(""), "a.go": "x"}
	after := map[string]string{doc: sound("") + "more\n", other: strings.Replace(sound(""), "id: a", "id: b", 1), "a.go": "x"}
	for name, c := range map[string]struct {
		position nodes.Switch
		level    reach.Level
	}{
		"a person's run": {nodes.Off, ""}, "autopilot": {nodes.Stops, ""},
		// Nothing would have to be shown any more, yet nobody saw what is left.
		"its level was changed": {nodes.Off, reach.Commit}, "the autopilot's was": {nodes.Stops, reach.PullRequest},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, c.position, base, after, noteReport)
			if c.level != "" {
				l.must(l.engine.SetReach(l.ctx, l.project, c.level))
			}
			was, before := l.sent()
			stop := l.node(l.run)
			wrote := l.latest(l.run, "consolidate")
			l.must(l.engine.LeaveOut(l.ctx, l.run, []string{doc}))

			l.is(l.run, nodes.RunWaiting, nodes.NeedSend)
			now := l.node(l.run)
			if now.Stage != process.Ship || now.ID == stop.ID || now.Status != nodes.NodePending || len(l.attemptsOf(now.ID)) != 0 {
				t.Errorf("it stands at %+v", now)
			}
			a, written := l.sent()
			if files := artifacts.ChangedPaths(written.Patch); !slices.Equal(files, []string{other, "a.go"}) || strings.Contains(written.Summary, "says more and") || !strings.Contains(written.Summary, "title: Add the thing") {
				t.Errorf("would send %q with\n%s", files, written.Summary)
			}
			// The former work stays as it was, and the new node stands on all that it was given.
			made := l.latest(l.run, "consolidate")
			if old, _ := l.art(was.ID); old.Digest != was.Digest || l.latest(l.run, "consolidate").ID == wrote.ID || before.Tree == written.Tree {
				t.Errorf("the former knowledge: %+v", old)
			}
			if made.From != wrote.ID || made.Status != nodes.NodeCompleted || made.Output != a.ID || made.Executor != wrote.Executor || len(l.attemptsOf(made.ID)) != 0 ||
				slices.ContainsFunc(wrote.Inputs, func(id string) bool { return !slices.Contains(made.Inputs, id) }) {
				t.Errorf("the node without it: %+v, the former %+v", made, wrote)
			}
			if !l.hasAgreement(made, doc) {
				t.Error("no stage after it is told what was left out")
			}
			if got := l.noted(); !strings.Contains(got, "Left out by the person, so not in this work: "+doc+".") {
				t.Errorf("the reader of the work is not told: %s", got)
			}
			for _, d := range l.decisions(l.run) {
				if d.Kind == "leave_out" && (d.By != journal.Person || d.Choice != doc) {
					t.Errorf("%+v", d)
				}
			}
			if l.decided("leave_out") != 1 {
				t.Errorf("%d decisions", l.decided("leave_out"))
			}
			// Of the findings only the one that nothing else settles comes back.
			l.holds("F1 P2 deferred a.go:1 no document says why", "F2 P3 closed a.go:2 nor this", "F3 P2 closed a.go:3 and this")

			if c.level == reach.Commit {
				return
			}
			l.must(l.engine.Send(l.ctx, l.run, strings.Repeat("a", 64), false))
			l.goesOn()
			if _, _, held, err := l.engine.ClaimShip(l.ctx, now.ID, nodes.Previewed{}); err != nil || held {
				t.Errorf("after the yes: %v %v", held, err)
			}
			if err := l.engine.LeaveOut(l.ctx, l.run, []string{other}); !refused(err) {
				t.Errorf("after Reel began to send: %v", err)
			}
		})
	}
}

// The report names a document by its id too, which a new one declares in its patch alone.
func TestTheReportForgetsTheIdOfWhatWasLeftOut(t *testing.T) {
	for left, id := range map[string]string{doc: "`a`", other: "`b`"} {
		t.Run(id, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport+"\n## Left for a person\n\n- Look at `a` again.\n- Look at `b` again.\n")
			l.must(l.engine.LeaveOut(l.ctx, l.run, []string{left}))
			_, written := l.sent()
			if said := artifacts.LeftForPerson(written.Summary); strings.Contains(said, id) || strings.Count(said, "Look at") != 1 {
				t.Errorf("leaves for a person\n%s", said)
			}
		})
	}
}

// One document replaces another, or asks for it: what remains has to hold by itself.
func TestTheRestOfTheKnowledgeHasToHold(t *testing.T) {
	base := map[string]string{oldWay: decided("adr-old", "accepted", ""), doc: sound(""), "a.go": "x"}
	replaced := map[string]string{oldWay: decided("adr-old", "superseded", ""), newWay: decided("adr-new", "accepted", "supersedes: adr-old\n"), doc: sound(""), "a.go": "x"}
	proposed := map[string]string{oldWay: base[oldWay], newWay: decided("adr-new", "proposed", ""), doc: sound("") + "more\n", "a.go": "x"}
	asked := map[string]string{oldWay: base[oldWay], newWay: decided("adr-new", "accepted", ""), doc: sound("requires: [adr-new]\n"), "a.go": "x"}
	const words = "# Knowledge\n\n## Supersedes\n\n- adr-old | adr-new\n"
	for name, c := range map[string]struct {
		after     map[string]string
		report    string
		documents []string
		// say is what the refusal says, "" where it is done.
		say string
	}{
		"only the new decision":      {replaced, words, []string{newWay}, oldWay},
		"only the old one":           {replaced, words, []string{oldWay}, oldWay},
		"both":                       {replaced, words, []string{newWay, oldWay}, ""},
		"what another asks for":      {asked, "", []string{newWay}, "adr-new"},
		"with the one that asks":     {asked, "", []string{newWay, doc}, ""},
		"a proposal that replaces":   {proposed, words, []string{newWay}, ""},
		"what stands beside it goes": {proposed, words, []string{doc}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, base, c.after, c.report)
			before := l.still()
			err := l.engine.LeaveOut(l.ctx, l.run, c.documents)
			if c.say == "" {
				l.must(err)
				// Reel's own words about a document that is not sent go with it.
				_, stays := l.keeper.after.Docs[newWay]
				if waits := strings.Contains(l.noted(), "adr-new is proposed and would replace adr-old"); waits != (stays && c.after[oldWay] == base[oldWay] && c.report != "") {
					t.Errorf("noted: %s", l.noted())
				}
				return
			}
			if !refused(err) || !strings.Contains(err.Error(), c.say) {
				t.Errorf("said %v", err)
			}
			if l.still() != before {
				t.Error("something was changed all the same")
			}
		})
	}
}

func TestWhereNothingIsLeftOut(t *testing.T) {
	base := map[string]string{doc: sound(""), "a.go": "x"}
	after := map[string]string{doc: sound("") + "more\n", other: strings.Replace(sound(""), "id: a", "id: b", 1), "a.go": "x"}
	for name, c := range map[string]struct {
		spoil     func(*looking)
		documents []string
		say       string
	}{
		"a script judged the knowledge": {func(l *looking) { l.source.Settings = settings.Team{HooksConsolidate: []string{"note.sh"}} }, []string{doc}, "hooks.consolidate"},
		"the tree is another":           {func(l *looking) { l.keeper.stale = true }, []string{doc}, ""},
		"it is no document":             {nil, []string{"a.go"}, ""},
		"none is named":                 {nil, nil, ""},
		"no keeper":                     {func(l *looking) { l.engine.Keeper = nil }, []string{doc}, "cannot write"},
		"somebody talks about it": {func(l *looking) {
			talking(l.harness).open(l.run, "consolidate")
		}, []string{doc}, "conversation"},
		"what was agreed waits": {func(l *looking) { talking(l.harness).agree(l.run, "consolidate", "Say less.") }, []string{doc}, "conversation"},
		"the run is cancelled":  {func(l *looking) { l.must(l.engine.Cancel(l.ctx, l.run, "no")) }, []string{doc}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, base, after, noteReport)
			if c.spoil != nil {
				c.spoil(l)
			}
			before := l.still()
			if err := l.engine.LeaveOut(l.ctx, l.run, c.documents); !refused(err) || !strings.Contains(err.Error(), c.say) {
				t.Errorf("said %v", err)
			}
			if l.still() != before {
				t.Error("something was changed all the same")
			}
		})
	}
	t.Run("a draft can be confirmed after the refusal", func(t *testing.T) {
		l := lookingAt(t, nodes.Off, base, after, noteReport)
		talk := talking(l.harness)
		draft := talk.agree(l.run, "consolidate", "Say less.")
		if err := l.engine.LeaveOut(l.ctx, l.run, []string{doc}); !refused(err) {
			t.Fatal(err)
		}
		l.must(l.engine.ConfirmAgreement(l.ctx, l.run, draft, "Say less.", nil))
		if n := l.node(l.run); n.Stage != "consolidate" || !l.hasAgreement(n, "Say less.") {
			t.Errorf("%+v", n)
		}
	})
	t.Run("a release", func(t *testing.T) {
		h := newHarness(t, nodes.Off)
		h.engine.Keeper = &keeper{}
		r := h.releasing()
		h.end(r.ID, asks())
		h.must(h.engine.Answer(h.ctx, r.ID, number("1.0.0")))
		for _, res := range []executors.Result{output(artifacts.Specification),
			releaseChange("## Release\n\n```json\n" + `{"number":"1.0.0","section":"Release 1.0.0","changes":[{"change":"` + oneChange + `","left_out":"unseen"}]}` + "\n```\n"),
			output(artifacts.Verification), output(artifacts.Knowledge)} {
			h.end(r.ID, res)
		}
		if _, _, held, err := h.engine.ClaimShip(h.ctx, h.node(r.ID).ID, nodes.Previewed{}); err != nil || !held {
			t.Fatal(held, err)
		}
		for _, err := range []error{h.engine.LeaveOut(h.ctx, r.ID, []string{doc}), h.engine.SendBack(h.ctx, r.ID, artifacts.Change, nodes.OtherCause, "Again.")} {
			if !refused(err) || !strings.Contains(err.Error(), "release") {
				t.Error(err)
			}
		}
		if leaves, err := h.engine.LeavesOut(h.ctx, r.ID); err != nil || leaves {
			t.Errorf("it is offered all the same: %v %v", leaves, err)
		}
	})
}

// torn loses what it is asked to write, as a machine that stops does.
type torn struct {
	nodes.Store
	now bool
}

func (s *torn) Write(ctx context.Context, fn func(nodes.Tx) error) error {
	if s.now {
		return errors.New("the disk is gone")
	}
	return s.Store.Write(ctx, fn)
}

func TestALeavingOutThatWasCutOffIsFinishedByTheSamePress(t *testing.T) {
	base := map[string]string{doc: sound(""), "a.go": "x"}
	l := lookingAt(t, nodes.Off, base, map[string]string{doc: sound("") + "more\n", "a.go": "x"}, "")
	store := &torn{Store: l.store, now: true}
	l.engine.Store = store
	if err := l.engine.LeaveOut(l.ctx, l.run, []string{doc}); err == nil || refused(err) {
		t.Fatalf("said %v", err)
	}
	l.is(l.run, nodes.RunWaiting, nodes.NeedSend)
	if string(l.keeper.after.Docs[doc]) != base[doc] || l.decided("leave_out") != 0 {
		t.Fatal("the files were to be written and the records not")
	}
	store.now = false
	l.must(l.engine.LeaveOut(l.ctx, l.run, []string{doc}))
	if _, written := l.sent(); !slices.Equal(artifacts.ChangedPaths(written.Patch), []string{"a.go"}) {
		t.Errorf("%q", written.Patch)
	}
}

// It runs git in the run's tree, so it waits for a yes like everything else.
func TestNothingIsLeftOutWithoutAYes(t *testing.T) {
	l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
	l.must(l.engine.SetTrust(l.ctx, l.project, "", false))
	if err := l.engine.LeaveOut(l.ctx, l.run, []string{doc}); !errors.Is(err, nodes.ErrUntrusted) {
		t.Errorf("%v", err)
	}
}

// It writes the files of the run's tree before its records, so a stop of the daemon has to see it.
func TestALeavingOutIsInTheWayOfASwitch(t *testing.T) {
	l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
	now := func() (in []nodes.Work) {
		l.must(l.store.Read(l.ctx, func(tx nodes.Tx) (err error) { in, err = l.engine.InTheWay(tx); return err }))
		return in
	}
	var during []nodes.Work
	l.keeper.leaving = func() { during = now() }
	l.engine.Drain(why)
	l.refused("a leaving out", l.engine.LeaveOut(l.ctx, l.run, []string{doc}))
	l.engine.Reopen()
	if during != nil {
		t.Fatal("the files were touched through a shut gate")
	}
	l.must(l.engine.LeaveOut(l.ctx, l.run, []string{doc}))
	if len(during) != 1 || during[0].Kind != nodes.WorkLeave || during[0].Run != l.run || during[0].Task != "a" {
		t.Errorf("in the way while it was done: %+v", during)
	}
	if after := now(); len(after) != 0 {
		t.Errorf("in the way after it: %+v", after)
	}
}
