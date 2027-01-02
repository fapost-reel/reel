package nodes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
)

var (
	seenBase  = map[string]string{doc: sound(""), "a.go": "x"}
	seenAfter = map[string]string{doc: sound("") + "more\n", other: strings.Replace(sound(""), "id: a", "id: b", 1), "a.go": "x"}
)

func TestTheWorkGoesBackWithThePersonsWords(t *testing.T) {
	const words = "The sum is wrong\nfor a list of none."
	for name, c := range map[string]struct {
		kind  artifacts.Kind
		stage string
		// then are the stages that run again until the run waits to be seen once more.
		then []string
	}{
		"the change":    {artifacts.Change, "implement", []string{"implement", "re-review", "verify", "consolidate", "ship"}},
		"the knowledge": {artifacts.Knowledge, "consolidate", []string{"consolidate", "ship"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
			former := l.latest(l.run, c.stage)
			walked := len(l.walked())
			l.must(l.engine.SendBack(l.ctx, l.run, c.kind, nodes.WrongResult, words))
			l.is(l.run, nodes.RunRunning, "")
			n := l.node(l.run)
			if n.Stage != c.stage || n.From == "" || !l.hasAgreement(n, "The sum is wrong") {
				t.Fatalf("%s from %q, told: %v", n.Stage, n.From, l.hasAgreement(n, "The sum is wrong"))
			}
			// It has its own former work and everything it was written from.
			if !slices.Contains(n.Inputs, former.Output) || len(l.given(artifacts.Verification)) != 1 || len(l.given(artifacts.Change)) != 1 && c.kind == artifacts.Knowledge {
				t.Errorf("it is given %d changes, %d verifications", len(l.given(artifacts.Change)), len(l.given(artifacts.Verification)))
			}
			for l.last().Status == nodes.RunRunning {
				if reads := l.stage() == "re-review" || l.stage() == "verify" || l.stage() == "consolidate"; reads && !l.hasAgreement(l.node(l.run), "The sum is wrong") {
					t.Errorf("%s is not told", l.stage())
				}
				if l.stage() == "ship" || l.stage() == "consolidate" {
					break
				}
				s, _ := l.last().Route.Stage(l.stage())
				if l.stage() == "implement" {
					l.send(changing(2, ""))
				} else {
					l.send(output(s.Output))
				}
			}
			l.untilSeen("", seenAfter)
			if got := l.walked()[walked:]; !slices.Equal(got, c.then) {
				t.Errorf("walked %q, want %q", got, c.then)
			}
			var back []nodes.Intervention
			run := l.last()
			l.must(l.store.Read(l.ctx, func(tx nodes.Tx) (err error) { back, err = nodes.History(tx, run); return err }))
			// One press reads as one.
			if len(back) != 1 || back[0].Kind != "rework" || back[0].By != journal.Person || back[0].Reason != "The sum is wrong for a list of none." {
				t.Errorf("the history: %+v", back)
			}
		})
	}
}

// Both of Reel's own repairs are spent when the person sees the work. Their word begins the count anew.
func TestTheRepairsAreCountedAnewAfterAPerson(t *testing.T) {
	l := lookingAt(t, nodes.Stops, seenBase, seenAfter, noteReport)
	again := func(words string) {
		t.Helper()
		l.must(l.engine.SendBack(l.ctx, l.run, artifacts.Change, nodes.WrongResult, words))
		l.goesOn()
		l.send(changing(2, ""))
	}
	again("First.")
	l.send(reviewed([]string{"P1 | a.go:9 | it breaks"}))
	for range nodes.RepairLimit - 1 {
		l.send(changing(3, ""))
		l.send(reviewed(nil, "F4 | not repaired | still"))
	}
	l.send(changing(4, ""))
	l.send(reviewed(nil, "F4 | repaired | it holds"))
	l.untilSeen("", seenAfter)

	again("Second.")
	l.send(reviewed([]string{"P1 | a.go:12 | it breaks there"}))
	if l.last().Status != nodes.RunRunning || l.stage() != "implement" || l.decided("repair") != nodes.RepairLimit+1 {
		t.Errorf("the run is %s %s at %s after %d repairs", l.last().Status, l.last().Need, l.stage(), l.decided("repair"))
	}
}

func TestEveryStageAfterIsToldWhatWasLeftOutWhateverThePersonSays(t *testing.T) {
	without := map[string]string{doc: seenBase[doc], other: seenAfter[other], "a.go": "x"}
	const note = "Left out by the person"
	for name, c := range map[string]struct {
		words string
		kind  artifacts.Kind
		wrote map[string]string
		noted bool
	}{
		"not named":                {"Say more of the sum.", artifacts.Knowledge, without, true},
		"not named, to the code":   {"The sum is wrong.", artifacts.Change, without, true},
		"written all the same":     {"Say more of the sum.", artifacts.Knowledge, seenAfter, false},
		"named to stay out":        {"Leave features/a.md as it is. Say more in features/b.md.", artifacts.Knowledge, without, true},
		"another of a longer name": {"Say more of it in features/data.md.", artifacts.Knowledge, without, true},
		"asked for and written":    {"Write features/a.md after all.", artifacts.Knowledge, seenAfter, false},
		"asked for, to the code":   {"Write a.md after all.", artifacts.Change, seenAfter, false},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
			l.must(l.engine.LeaveOut(l.ctx, l.run, []string{doc}))
			l.must(l.engine.SendBack(l.ctx, l.run, c.kind, nodes.WrongResult, c.words))
			for l.stage() != "consolidate" {
				if l.stage() == "implement" && !l.hasAgreement(l.node(l.run), "left this document out") {
					t.Error("implement is not told of it")
				}
				s, _ := l.last().Route.Stage(l.stage())
				l.send(output(s.Output))
			}
			n := l.node(l.run)
			if !l.hasAgreement(n, "left this document out") {
				t.Error("the stage of the knowledge is not told of it")
			}
			if got := l.decided("leave_out"); got != 1 {
				t.Errorf("%d decisions in the person's name, and they made one", got)
			}
			if len(l.given(artifacts.Change)) == 0 || len(l.given(artifacts.Verification)) == 0 || !l.hasAgreement(n, c.words) {
				t.Errorf("the stage of the knowledge is given %d changes, %d verifications", len(l.given(artifacts.Change)), len(l.given(artifacts.Verification)))
			}
			l.untilSeen("", c.wrote)
			if got := strings.Contains(l.noted(), note); got != c.noted {
				t.Errorf("the reader of the work is told %q", l.noted())
			}
		})
	}
}

// The last word holds, so a stage reads what a person said in the order they said it, also one that begins anew.
func TestAStageReadsThePersonsWordsInTheirOrder(t *testing.T) {
	const asked, out, last = "Describe the sum in features/a.md.", "left this document out", "The sum is wrong."
	for name, kind := range map[string]artifacts.Kind{"to the code": artifacts.Change, "to the knowledge": artifacts.Knowledge} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
			l.must(l.engine.SendBack(l.ctx, l.run, artifacts.Knowledge, nodes.WrongResult, asked))
			l.untilSeen("", seenAfter)
			l.must(l.engine.LeaveOut(l.ctx, l.run, []string{doc}))
			l.must(l.engine.SendBack(l.ctx, l.run, kind, nodes.WrongResult, last))
			for l.stage() != "consolidate" {
				s, _ := l.last().Route.Stage(l.stage())
				l.send(output(s.Output))
			}
			var read []string
			for _, id := range l.node(l.run).Inputs {
				_, content := l.art(id)
				for _, words := range []string{asked, out, last} {
					if strings.Contains(content, words) {
						read = append(read, words)
					}
				}
			}
			if !slices.Equal(read, []string{asked, out, last}) {
				t.Errorf("it reads %q", read)
			}
		})
	}
}

func TestWhereNothingIsSentBack(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*looking)
		kind  artifacts.Kind
		words string
	}{
		"without words":           {nil, artifacts.Change, " \n"},
		"with a key":              {nil, artifacts.Change, "Use ghp_" + strings.Repeat("a1", 20)},
		"another stage":           {nil, artifacts.Verification, "Again."},
		"somebody talks about it": {func(l *looking) { talking(l.harness).open(l.run, "implement") }, artifacts.Change, "Again."},
		"what was agreed waits":   {func(l *looking) { talking(l.harness).agree(l.run, "implement", "Less.") }, artifacts.Change, "Again."},
		"after the yes":           {func(l *looking) { l.must(l.engine.Send(l.ctx, l.run, strings.Repeat("a", 64), false)) }, artifacts.Change, "Again."},
	} {
		t.Run(name, func(t *testing.T) {
			l := lookingAt(t, nodes.Off, seenBase, seenAfter, noteReport)
			if c.spoil != nil {
				c.spoil(l)
			}
			before := l.still()
			if err := l.engine.SendBack(l.ctx, l.run, c.kind, nodes.WrongResult, c.words); !refused(err) {
				t.Errorf("said %v", err)
			}
			if l.still() != before {
				t.Error("something was changed all the same")
			}
		})
	}
}
