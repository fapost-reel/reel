package lead_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	releasing "github.com/fapost-reel/reel/domain/release"
)

var errNoToken = errors.New("no token")

// secretTitle is made up and looks like a key of a forge.
var secretTitle = "ghp_" + strings.Repeat("a1B2", 9)

// start asks what a press would meet, and holds the look to making nothing.
func (p *preparing) start() lead.ReleaseStart {
	p.t.Helper()
	return p.startFrom("")
}

func (p *preparing) startFrom(from string) lead.ReleaseStart {
	p.t.Helper()
	queue := func() int64 {
		q, err := p.tasks.Queue(root)
		p.must(err)
		return q.Revision
	}
	before, runs, trees := queue(), len(p.runs()), len(p.trees.created)
	got, err := p.leading().ReleaseStart(p.ctx, p.project, nil, from)
	p.must(err)
	if len(p.runs()) != runs || len(p.trees.created) != trees || queue() != before {
		p.t.Errorf("the look made something: runs %d, trees %v", len(p.runs()), p.trees.created)
	}
	return got
}

// The page says before the press what the press would refuse, in the same words.
func TestWhatHoldsAReleaseIsSaidBeforeThePress(t *testing.T) {
	for name, c := range map[string]struct {
		change   func(*preparing)
		chosen   []string
		settings bool
	}{
		"the level Commit":       {change: func(p *preparing) { p.reach(reach.Commit) }, settings: true},
		"a task not merged":      {chosen: []string{"a"}},
		"a silent origin":        {change: func(p *preparing) { p.origin.err = fault{executors.Network} }},
		"nothing merged":         {change: func(p *preparing) { p.origin.since.Commits = nil }},
		"not tagged":             {change: func(p *preparing) { p.origin.since.Untagged = true }},
		"no route":               {change: func(p *preparing) { p.source.Proc.Release, p.source.Proc.ReleaseWhy = process.Route{}, "no reader" }},
		"the send cannot be":     {change: func(p *preparing) { p.outbox.refuse = errNoToken }, settings: true},
		"the number's file gone": {change: func(p *preparing) { delete(p.files, "VERSION") }},
		"a secret in a title":    {change: func(p *preparing) { p.origin.since.Commits[1].Body = "Use " + secretTitle }},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t, c.chosen...)
			if c.change != nil {
				c.change(p)
			}
			got := p.start()
			_, err := p.prepare(lead.ReleaseAsk{})
			if err == nil || got.Why != err.Error() || got.Settings != c.settings {
				t.Errorf("%q, settings %v; the press: %v", got.Why, got.Settings, err)
			}
		})
	}
	// It is named by its commit: the words of the refusal go to the log.
	p := newPreparing(t)
	p.origin.since.Commits[1].Body = "Use " + secretTitle
	if why := p.start().Why; !strings.Contains(why, "ddddddd") || strings.Contains(why, secretTitle) {
		t.Errorf("%q", why)
	}
	p = newPreparing(t)
	if got := p.start(); got.Why != "" || got.Settings || got.Found || len(got.Choices) != 0 {
		t.Errorf("%+v", got)
	}
	p.reach(reach.Commit)
	asked := p.origin.asked
	if p.start(); p.origin.asked != asked {
		t.Errorf("the forge was asked at the level Commit")
	}
}

// A first release is looked at from the commit it is to count from: what stands before it holds nothing.
func TestTheStartOfAFirstReleaseIsLookedAtFromItsCommit(t *testing.T) {
	p := newPreparing(t)
	p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
	p.origin.since.Commits[1].Body = "Use " + secretTitle
	at := p.origin.since.Commits[1].SHA
	if why := p.start().Why; !strings.Contains(why, "ddddddd") {
		t.Errorf("%q", why)
	}
	if why := p.startFrom(at).Why; why != "" {
		t.Errorf("%q", why)
	}
	if why := p.startFrom("ddd").Why; !strings.Contains(why, "first-parent") {
		t.Errorf("%q", why)
	}
	_, err := p.prepare(lead.ReleaseAsk{From: at})
	p.must(err)
}

// With no release planned yet the look asks the same of the branch and the machine.
func TestTheStartIsLookedAtWithNoPlan(t *testing.T) {
	p := newPreparing(t)
	q, err := p.tasks.Queue(root)
	p.must(err)
	p.must(p.leading().DropRelease(p.ctx, p.project, q.Items[len(q.Items)-1].ID, q.Revision))
	if got := p.start(); got.Why != "" {
		t.Errorf("%+v", got)
	}
	p.outbox.refuse = errNoToken
	if got := p.start(); !strings.Contains(got.Why, errNoToken.Error()) || !got.Settings {
		t.Errorf("%+v", got)
	}
}

// What is unclear is no refusal of the look: it is offered to choose, and the rest is asked all the
// same. What an earlier run was told is what stands chosen.
func TestTheStartOffersWhatIsChosen(t *testing.T) {
	p := newPreparing(t)
	delete(p.files, artifacts.ReleaseRulesFile)
	p.files["package.json"] = `{"version": "1.0.0"}`
	got := p.start()
	if got.Why != "" || !got.Found || len(got.Choices) != 1 || got.Choices[0].Recommended != "VERSION" || len(got.Choices[0].Options) != 3 {
		t.Fatalf("%+v", got)
	}
	p.outbox.refuse = errNoToken
	if got := p.start(); got.Why == "" || len(got.Choices) != 1 {
		t.Errorf("%+v", got)
	}
	p.outbox.refuse = nil

	run, err := p.prepare(lead.ReleaseAsk{Answers: map[string]string{"number": "package.json"}})
	p.must(err)
	p.must(p.leading().Engine.Cancel(p.ctx, run.ID, "not now"))
	// The file chosen then no longer shows the number, two others do: it is still what stands.
	p.files["package.json"], p.files["build"] = "{}", "1.0.0\n"
	p.origin.since.Tag = releasing.Tag{Name: "v1.0.0", Prefix: "v", Number: "1.0.0"}
	got = p.start()
	if len(got.Choices) != 1 || got.Choices[0].Recommended != "package.json" || len(got.Choices[0].Options) != 4 {
		t.Errorf("%+v", got.Choices)
	}
}
