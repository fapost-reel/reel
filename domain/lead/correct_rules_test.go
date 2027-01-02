package lead_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
)

const (
	byPerson = "vX.Y.Z by a person"
	byCI     = "vX.Y.Z by CI, after the merge"
)

// foundRules leaves the project without a document of its rules, so that Reel finds them.
func foundRules(p *preparing) {
	delete(p.files, artifacts.ReleaseRulesFile)
	p.files["CHANGES.txt"] = ""
}

// correct is the press beside the number.
func (p *preparing) correct(l *lead.Leader, r nodes.Run, answers map[string]string) nodes.Run {
	p.t.Helper()
	next, err := l.CorrectRules(p.ctx, p.project, r.ID, answers, nil)
	p.must(err)
	p.document = p.told(next.ID).Document
	return next
}

// asksNumber holds a run to waiting for the number of its release.
func (p *preparing) asksNumber(r nodes.Run) {
	p.t.Helper()
	if got := p.run(r.ID); got.Status != nodes.RunWaiting || got.Need != nodes.NeedAnswer {
		p.t.Errorf("not asking the number: %s", p.state(r.ID))
	}
}

// What Reel found is corrected beside the number: another run takes the place of the first in one step,
// told the corrected line and the others as they were, and asks the number anew along the whole route.
func TestTheRulesFoundAreCorrectedBesideTheNumber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, l, stop := askingRelease(t, nil, foundRules)
		defer func() { stop() }()
		p.asksNumber(r)
		got, err := l.RulesToCorrect(p.ctx, p.project, r.ID)
		p.must(err)
		if want := []lead.ReleaseChoice{
			{ID: "number", Text: "Which file holds the number of the release?", Recommended: "VERSION", Settled: true,
				Options: []lead.ReleaseOption{{Value: "VERSION", Label: "VERSION"}, {Value: "", Label: "Only in the tag"}}},
			{ID: "notes", Text: "Which file gets the notes?", Recommended: "CHANGES.txt", Settled: true,
				Options: []lead.ReleaseOption{{Value: "CHANGES.txt", Label: "CHANGES.txt"}, {Value: "", Label: "None"}}},
			{ID: "tag", Text: "Who sets the tag of a release?", Recommended: byPerson, Settled: true,
				Options: []lead.ReleaseOption{{Value: byPerson, Label: "A person"}, {Value: byCI, Label: "CI, after the merge"}, {Value: "none", Label: "No tag"}}},
		}; !reflect.DeepEqual(got, want) {
			t.Errorf("%+v, want %+v", got, want)
		}

		next := p.correct(l, r, map[string]string{"tag": byCI})
		told := p.told(next.ID)
		if told.Rules != (artifacts.ReleaseRules{Number: "VERSION", Notes: "CHANGES.txt", Tag: byCI}) || told.Earlier != nil || len(told.Changes) != 2 ||
			!strings.Contains(told.Document, "Tag: "+byCI+"\n") {
			t.Errorf("%+v", told)
		}
		if old := p.run(r.ID); old.Status != nodes.RunSuperseded || next.Previous != r.ID || next.Tree == r.Tree || next.BaseCommit != r.BaseCommit {
			t.Errorf("%s; %+v", p.state(r.ID), next)
		}
		if said := p.events(r.ID, "run."+string(nodes.RunSuperseded)); len(said) != 1 || said[0].Reason != "the rules of the release were corrected" {
			t.Errorf("%+v", said)
		}
		settle()
		p.asksNumber(next)
		p.must(p.engine(p.store).Answer(p.ctx, next.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
		p.waitingToSend(next)
		var stages []string
		for _, n := range p.nodesOf(next.ID) {
			if !slices.Contains(stages, n.Stage) {
				stages = append(stages, n.Stage)
			}
		}
		if !slices.Equal(stages, []string{"analyze", "implement", "verify", "consolidate", "ship"}) {
			t.Errorf("%v", stages)
		}
	})
}

// A first release goes on counting from the commit the person named, takes what was merged since, and
// may be corrected more than once; with no tag yet the form of the tag is chosen too.
func TestACorrectedFirstReleaseCountsFromTheSameCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, tip, l, stop := askingRelease(t, nil, foundRules, func(p *preparing) {
			p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
			p.files["VERSION"] = "0.1.0\n"
			p.ask = lead.ReleaseAsk{From: strings.Repeat("d", 40), Answers: map[string]string{"tag": byPerson}}
		})
		defer stop()
		counted := func(r nodes.Run) (out string) {
			for _, c := range p.told(r.ID).Changes {
				out += c.Commit[:1]
			}
			return out
		}
		next := p.correct(l, r, map[string]string{"tag": "X.Y.Z by a person"})
		if got := p.told(next.ID).Rules; got.Tag != "X.Y.Z by a person" || got.Number != "VERSION" || got.Notes != "CHANGES.txt" || counted(next) != "c" {
			t.Errorf("%+v, %q", got, counted(next))
		}
		settle()
		p.asksNumber(next)
		p.mergedSince(tip)
		last := p.correct(l, next, map[string]string{"number": ""})
		if got := p.told(last.ID).Rules; got.Tag != "X.Y.Z by a person" || got.Number != "" || got.Notes != "CHANGES.txt" || counted(last) != "ec" {
			t.Errorf("%+v, %q", got, counted(last))
		}
	})
}

// Whatever refuses the correction, the run goes on waiting for its number as it was.
func TestARefusedCorrectionLeavesTheRunWaiting(t *testing.T) {
	for name, c := range map[string]struct {
		break_  func(*preparing)
		answers map[string]string
		why     string
		// Before the press the look says the same.
		looks bool
	}{
		"the branch has rules by now":     {func(p *preparing) { p.files[artifacts.ReleaseRulesFile] = releaseRules }, nil, "has rules of its own", true},
		"the branch has unreadable rules": {func(p *preparing) { p.files[artifacts.ReleaseRulesFile] = "somebody's words\n" }, nil, "cannot be followed", true},
		"a secret was merged meanwhile":   {func(p *preparing) { p.origin.since.Commits[1].Body = "Use " + secretTitle }, nil, "the title of the commit ddddddd", true},
		"the file is not offered":         {nil, map[string]string{"number": "README.md"}, "choose again", false},
		"a line nobody knows":             {nil, map[string]string{"colour": "red"}, "choose again", false},
		"the rules name no place":         {nil, map[string]string{"number": "", "tag": "none"}, "tags nothing", false},
		"the work cannot be sent":         {func(p *preparing) { p.outbox.refuse = errNoToken }, nil, errNoToken.Error(), false},
		"the branch cannot be read":       {func(p *preparing) { p.origin.err = errors.New("no network") }, nil, "no network", true},
		"the level moved meanwhile":       {func(p *preparing) { p.trees.creating = func() { p.reach(reach.Branch) } }, nil, "level", false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, r, _, l, stop := askingRelease(t, nil, foundRules)
				defer stop()
				if c.break_ != nil {
					c.break_(p)
				}
				answers := c.answers
				if answers == nil {
					answers = map[string]string{"tag": byCI}
				}
				if _, err := l.RulesToCorrect(p.ctx, p.project, r.ID); c.looks != (err != nil) || err != nil && !strings.Contains(err.Error(), c.why) {
					t.Errorf("the look: want %q: %v", c.why, err)
				}
				_, err := l.CorrectRules(p.ctx, p.project, r.ID, answers, nil)
				if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.why) {
					t.Errorf("want %q: %v", c.why, err)
				}
				p.untouched(r, nodes.RunWaiting)
				p.asksNumber(r)
			})
		})
	}
}

// A number that is given while the other run is being made wins, and nothing is replaced.
func TestANumberGivenMeanwhileIsNotLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, r, _, l, stop := askingRelease(t, nil, foundRules)
		defer stop()
		made := len(p.trees.made())
		p.trees.creating = func() {
			p.must(p.engine(p.store).Answer(p.ctx, r.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
		}
		if _, err := l.CorrectRules(p.ctx, p.project, r.ID, map[string]string{"tag": byCI}, nil); !errors.Is(err, nodes.ErrRefused) {
			t.Errorf("%v", err)
		}
		if len(p.trees.made()) != made+1 || len(p.runs()) != 1 {
			t.Errorf("%d trees, %d runs", len(p.trees.made())-made, len(p.runs()))
		}
		p.waitingToSend(r)
	})
}

// The rules are corrected only where Reel found them and only before the first number: later the
// person's number would go into another run unasked.
func TestWhatIsNotCorrectedBesideTheNumber(t *testing.T) {
	refused := func(p *preparing, l *lead.Leader, run, why string) {
		p.t.Helper()
		before := len(p.runs())
		if _, err := l.CorrectRules(p.ctx, p.project, run, map[string]string{"tag": byCI}, nil); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), why) {
			p.t.Errorf("want %q: %v", why, err)
		}
		if _, err := l.RulesToCorrect(p.ctx, p.project, run); !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), why) {
			p.t.Errorf("the look: want %q: %v", why, err)
		}
		if len(p.runs()) != before {
			p.t.Errorf("%d runs more", len(p.runs())-before)
		}
	}
	t.Run("the project's own rules", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p, r, _, l, stop := askingRelease(t, nil)
			defer stop()
			p.files["CHANGES.txt"] = ""
			refused(p, l, r.ID, artifacts.ReleaseRulesFile)
			p.asksNumber(r)
		})
	})
	t.Run("a run that is over", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p, r, _, l, stop := askingRelease(t, nil, foundRules)
			defer stop()
			next := p.correct(l, r, map[string]string{"tag": byCI})
			refused(p, l, r.ID, "waits for its number: reload the page")
			p.must(p.engine(p.store).Cancel(p.ctx, next.ID, "not now"))
			refused(p, l, next.ID, "waits for its number")
		})
	})
	t.Run("a number asked again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p, r, tip, l, stop := askingRelease(t, nil, foundRules, writtenAgain)
			defer stop()
			p.must(p.engine(p.store).Answer(p.ctx, r.ID, []artifacts.Answer{{ID: "release_number", Choice: "1.1.0"}}))
			p.waitingToSend(r)
			refused(p, l, r.ID, "waits for its number")
			p.mergedSince(tip)
			before := p.agent.do
			p.agent.do = func(req executors.Request) turn {
				if req.Output == artifacts.Change {
					return turn{result: &executors.Result{Status: executors.Completed, Kind: artifacts.Questions, Usage: usage,
						Artifact: []byte(`{"questions":[{"id":"release_number","text":"Which?","options":["1.2.0"],"recommended":"1.2.0","reason":"a feature came"}]}`)}}
				}
				return before(req)
			}
			next := p.again(l, r)
			settle()
			p.asksNumber(next)
			refused(p, l, next.ID, "chosen already")
			p.asksNumber(next)
		})
	})
}
