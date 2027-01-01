package lead_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/process/processtest"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// checking is a world whose verify stage has Reel run the checks.
func checking(t *testing.T) *world {
	w := newWorld(t)
	route := processtest.Shipping(process.T1)
	for i := range route.Stages {
		route.Stages[i].Checks = route.Stages[i].Name == "verify"
	}
	w.source.Proc.Routes[process.T1] = route
	return w
}

// Only the stage that has its checks run is told of them, by what the team's file says at the run's
// base; a project with no profile goes on as before.
func TestWhoIsToldOfTheChecks(t *testing.T) {
	for name, c := range map[string]struct {
		team settings.Team
		want *executors.Checks
	}{
		"no file": {team: settings.Team{}},
		"generic": {team: settings.Team{Profiles: []string{"generic"}, FullRun: "ci"}},
		"go": {team: settings.Team{Profiles: []string{"generic", "go"}},
			want: &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "local"}},
		"ci": {team: settings.Team{Profiles: []string{"generic", "go"}, FullRun: "ci"},
			want: &executors.Checks{Profiles: []string{"generic", "go"}, FullRun: "ci"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := checking(t)
				w.source.Settings = c.team
				w.manual("a")
				stop := w.daemon(w.store)
				defer stop()
				settle()
				seen := false
				for _, req := range w.agent.requests() {
					want := c.want
					if req.Stage != "verify" {
						want = nil
					}
					seen = seen || req.Stage == "verify"
					if got := req.Checks; (got == nil) != (want == nil) ||
						got != nil && (!slices.Equal(got.Profiles, want.Profiles) || got.FullRun != want.FullRun) {
						t.Errorf("%s: %s", req.Stage, fmt.Sprint(got))
					}
				}
				if !seen {
					t.Fatal("verify was not started")
				}
			})
		})
	}
}

// perCommit has the team's file say one thing at the run's base and another everywhere else.
type perCommit struct {
	*processtest.Source
	base string
	at   settings.Team
}

func (s perCommit) Team(_ context.Context, _, commit string) (settings.Team, error) {
	if commit == s.base {
		return s.at, nil
	}
	return s.Settings, s.TeamErr
}

// A run goes to its end by the value of the commit it started from, though the file says another by now.
func TestARunKeepsWhereItsFullSetRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := checking(t)
		w.source.Settings = settings.Team{Profiles: []string{"generic", "go"}, FullRun: "ci"}
		r := w.manual("a")
		l := w.leader(w.store)
		l.Engine.Source = perCommit{w.source, r.BaseCommit, settings.Team{Profiles: []string{"generic", "go"}}}
		stop := run(w, l)
		defer stop()
		settle()
		seen := false
		for _, req := range w.agent.requests() {
			if req.Checks != nil {
				if seen = true; req.Checks.FullRun != "local" {
					t.Errorf("%s: %q", req.Stage, req.Checks.FullRun)
				}
			}
		}
		if !seen {
			t.Fatal("no stage was told of the checks")
		}
	})
}

// A run whose route was made before Reel ran the checks is told of none.
func TestARunBegunWithoutChecksGoesOnAsItDid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.unmarked()
		w.source.Settings = settings.Team{Profiles: []string{"generic", "go"}}
		w.manual("a")
		stop := w.daemon(w.store)
		defer stop()
		settle()
		for _, req := range w.agent.requests() {
			if req.Checks != nil {
				t.Errorf("%s: %v", req.Stage, req.Checks)
			}
		}
		if !slices.Contains(w.agent.stages(), "verify") {
			t.Fatal("verify was not started")
		}
	})
}

// Settings that cannot be used name their key and wait for the person: it is no unknown outcome.
func TestChecksThatCannotBeReadNameTheirKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := checking(t)
		run := w.manual("a")
		w.source.TeamErr = fmt.Errorf("%w: verify.full_run is wrong", settings.ErrInvalid)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		r := w.run(run.ID)
		attempts := w.attempts(run.ID)
		last := attempts[len(attempts)-1]
		if r.Status != nodes.RunWaiting || r.Need != nodes.NeedAccess || last.Failure.Kind != executors.Configuration ||
			!strings.Contains(last.Failure.Message, "verify.full_run") || slices.Contains(w.agent.stages(), "verify") {
			t.Errorf("%s", w.state(run.ID))
		}
	})
}

// A red CI ends the wait, and the journal names what was red: also where the look that led to the
// merge was green and the forge refused. The verdict and its reason are as they were.
func TestARedCheckOfAPullRequestIsRecorded(t *testing.T) {
	green := forge.State{Passed: 1}
	red := forge.State{Passed: 1, Failed: 2, Red: []string{"lint", "te\x1b\u202est\nunit"}}
	for name, c := range map[string]struct {
		looks  []forge.State
		reason string
	}{
		"at a look":            {nil, "a check failed"},
		"at the merge refused": {[]forge.State{green, green}, "GitHub refused to merge it: a check failed"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.reach(reach.Merge)
				head := w.outbox.state.Head
				red := red
				red.Head = head
				for _, look := range c.looks {
					look.Head = head
					w.outbox.states = append(w.outbox.states, look)
				}
				w.outbox.state = red
				r := w.auto("a", nodes.Free)
				stop := w.daemon(w.store)
				defer stop()
				settle()
				settle()
				left := w.events(r.ID, nodes.PullLeft)
				checks := w.events(r.ID, nodes.PullChecks)
				if len(left) != 1 || !strings.HasSuffix(left[0].Reason, "a check failed") || left[0].Reason != c.reason {
					t.Fatalf("%+v", left)
				}
				if len(checks) == 0 {
					t.Fatal("the journal says nothing of the checks")
				}
				last := checks[len(checks)-1]
				if got := nodes.ChecksSaid(last); got != "failed: lint, test unit; time: no data" || last.Seq > left[0].Seq {
					t.Errorf("%q %+v", got, checks)
				}
				if times := w.measured(r.ID, "ci.time"); len(times) != len(checks) || times[0].Availability != journal.Unavailable {
					t.Errorf("%+v", times)
				}
			})
		})
	}
}
