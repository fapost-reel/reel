package verify_test

// How each check ended is kept beside the lines, also when the checks did not finish, and the time of one
// check is never another's, nor 0 where nobody knows it.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/verify"
)

// clock moves only when a command takes time.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

func (c *clock) take(seconds int, done verify.Done) verify.Done {
	c.at = c.at.Add(time.Duration(seconds) * time.Second)
	return done
}

// kept are the results as text, "-" for a time nobody measured beside why.
func kept(t *testing.T, r verify.Report) (out []string) {
	t.Helper()
	all := r.CheckResults()
	if len(all) != len(r.Lines()) {
		t.Fatalf("%d results for the lines %q", len(all), r.Lines())
	}
	for _, c := range all {
		if err := c.Validate(); err != nil {
			t.Error(err)
		}
		seconds := string(c.Availability)
		if c.Seconds != nil {
			seconds = fmt.Sprint(*c.Seconds)
		}
		out = append(out, strings.Join([]string{c.Profile, c.Check, c.State, c.Reason, seconds}, " | "))
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("results:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// withScripts is a project whose profiles are these, each with a verify.sh.
func withScripts(names ...string) *project {
	files := map[string]string{}
	for _, name := range names {
		files[".ai/profiles/"+name+"/profile.yaml"] = "name: " + name + "\n"
		files[".ai/profiles/"+name+"/verify.sh"] = ""
	}
	return &project{files: files}
}

// timed runs the checks, each command taking what takes says of it.
func timed(t *testing.T, p *project, req verify.Request, takes func(line string) (int, verify.Done)) verify.Report {
	t.Helper()
	c := &clock{}
	p.answer = func(line string) verify.Done {
		if strings.HasPrefix(line, "/bin/sh ") || line == "go version" || strings.HasPrefix(line, "go list") {
			// A question takes time that is no check's.
			return c.take(100, verify.Done{})
		}
		seconds, done := takes(line)
		return c.take(seconds, done)
	}
	req.Now = c.now
	return p.run(t, req)
}

func TestTheChecksThatRanOutOfTimeAreKept(t *testing.T) {
	t.Parallel()
	r := timed(t, withScripts("a", "b"), verify.Request{Profiles: []string{"a", "b"}, FullRun: "local"}, func(string) (int, verify.Done) {
		return 30, verify.Done{Code: -1, Late: true}
	})
	if r.Verdict != verify.TimedOut {
		t.Fatal(r.Verdict)
	}
	same(t, kept(t, r),
		"a | verify.sh | incomplete | out of time | 30",
		// Nothing of it was started.
		"b | checks | incomplete | out of time | not_applicable")

	p := goProject(nil)
	r = timed(t, p, verify.Request{Profiles: []string{"go"}, FullRun: "local"}, func(line string) (int, verify.Done) {
		if strings.HasPrefix(line, "go vet") {
			return 3, verify.Done{}
		}
		return 5, verify.Done{Code: -1, Late: true}
	})
	got := kept(t, r)
	if len(got) != 2 || !strings.HasPrefix(got[0], "go | static (go vet) | pass | ") || !strings.HasSuffix(got[0], " | 3") ||
		got[1] != "go | tests (go test) | incomplete | out of time | 5" {
		t.Errorf("results %q", got)
	}
}

// A command the runner did not start, its time being up, took none.
func TestACommandThatWasNotStartedHasNoTime(t *testing.T) {
	t.Parallel()
	r := timed(t, withScripts("a"), verify.Request{Profiles: []string{"a"}, FullRun: "local"}, func(string) (int, verify.Done) {
		return 0, verify.Done{Code: -1, Late: true, Unstarted: true}
	})
	same(t, kept(t, r), "a | verify.sh | incomplete | out of time | not_applicable")
}

func TestTheLinesOfAScriptDoNotShareItsTime(t *testing.T) {
	t.Parallel()
	r := timed(t, withScripts("a", "b", "c"), verify.Request{Profiles: []string{"a", "b", "c"}, FullRun: "local", Access: "closed"},
		func(line string) (int, verify.Done) {
			switch {
			case strings.Contains(line, "/a/"):
				return 7, verify.Done{Code: 1, Output: []byte("a: one: pass (quick)\na: two: fail (x)\n")}
			case strings.Contains(line, "/b/"):
				return 2, verify.Done{}
			}
			// A failed script that met a refusal keeps its time on the line that is made of it.
			return 4, verify.Done{Code: 1, Refused: true, Output: []byte("c: one: fail\n")}
		})
	same(t, kept(t, r),
		"a | one | pass | quick | unavailable",
		"a | two | fail | x | unavailable",
		"b | verify.sh | pass |  | 2",
		"c | one | blocked | the sandbox or the closed network refused it | 4")
}

// A red package that is run again without the change is one check: what runs after it keeps its own time.
func TestTheRunWithoutTheChangeIsTimeOfItsCheck(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{".ai/profiles/z/profile.yaml": "name: z\n", ".ai/profiles/z/verify.sh": ""})
	red := verify.Done{Code: 1, Output: []byte("--- FAIL: TestX (0.00s)\n    o_test.go:9: boom\nFAIL\nFAIL\texample.com/x/other\t0.1s\n")}
	req := verify.Request{Profiles: []string{"go", "z"}, FullRun: "local", Access: "closed", Compares: true, Before: copyRoot,
		Changed: []string{"internal/foo/foo.go"}}
	r := timed(t, p, req, func(line string) (int, verify.Done) {
		switch {
		case strings.HasPrefix(line, "go test") && p.got[len(p.got)-1].Without != nil:
			return 11, red
		case strings.HasPrefix(line, "go test"):
			return 6, red
		case strings.HasPrefix(line, "go vet"):
			return 3, verify.Done{}
		}
		return 2, verify.Done{}
	})
	got := kept(t, r)
	if len(got) != 3 || !strings.HasSuffix(got[0], " | 3") || !strings.HasPrefix(got[1], "go | tests (go test) | blocked | red without the change too: ") ||
		!strings.HasSuffix(got[1], " | 17") || got[2] != "z | verify.sh | pass |  | 2" {
		t.Errorf("results %q", got)
	}
}

// Two lines of one command divide its time in a way nobody knows.
func TestTheLinesOfOneCommandHaveNoTimeOfTheirOwn(t *testing.T) {
	t.Parallel()
	red := verify.Done{Code: 1, Output: []byte("--- FAIL: TestX (0.00s)\n    o_test.go:9: boom\nFAIL\nFAIL\texample.com/x/other\t0.1s\n" +
		"--- FAIL: TestY (0.00s)\n    bar_test.go:9: listen tcp 127.0.0.1:0: bind: operation not permitted\nFAIL\nFAIL\texample.com/x/cmd/bar\t0.1s\n")}
	r := timed(t, goProject(nil), verify.Request{Profiles: []string{"go"}, FullRun: "local", Access: "closed"}, func(line string) (int, verify.Done) {
		if strings.HasPrefix(line, "go test") {
			return 6, red
		}
		return 3, verify.Done{}
	})
	got := kept(t, r)
	if len(got) != 3 || !strings.HasSuffix(got[0], " | 3") ||
		!strings.HasPrefix(got[1], "go | tests (go test) | fail | ") || !strings.HasSuffix(got[1], " | unavailable") ||
		!strings.HasPrefix(got[2], "go | tests (go test) | blocked | ") || !strings.HasSuffix(got[2], " | unavailable") {
		t.Errorf("results %q", got)
	}
}

// A check that ran nothing has no time, whatever ran before it.
func TestASkippedCheckTakesNoTime(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{".ai/profiles/a/profile.yaml": "name: a\n", ".ai/profiles/a/verify.sh": ""})
	r := timed(t, p, verify.Request{Profiles: []string{"a", "go"}, FullRun: "ci", Changed: []string{"go.mod"}}, func(string) (int, verify.Done) {
		return 9, verify.Done{}
	})
	got := kept(t, r)
	if len(got) != 3 || got[0] != "a | verify.sh | pass |  | 9" {
		t.Fatalf("results %q", got)
	}
	for _, line := range got[1:] {
		if !strings.Contains(line, " | skip | scope: ") || !strings.HasSuffix(line, " | not_applicable") {
			t.Errorf("result %q", line)
		}
	}
}

// Lines that are of no check of a profile.
func TestTheLinesThatNoCommandStandsBehind(t *testing.T) {
	t.Parallel()
	same(t, kept(t, verify.Unplaced("the container stopped")), "checks | checks | blocked | the container stopped | not_applicable")
	differs := verify.Differs([]string{"a.go"})
	differs.Changed([]string{"b.go"})
	same(t, kept(t, differs),
		"tree | files differ from the change | blocked | a.go | not_applicable",
		"tree | files changed by the checks | fail | b.go | not_applicable")
}

func TestAScriptOfAGateHasItsOwnTime(t *testing.T) {
	t.Parallel()
	c := &clock{}
	p := &project{answer: func(string) verify.Done { return c.take(4, verify.Done{}) }}
	report := verify.Report{Verdict: verify.Passed}
	err := report.Hooks(context.Background(), verify.Hooks{Gate: "ready", Paths: []string{"one.sh", "gone.sh", "two.sh"}, Now: c.now,
		Waived: map[string]string{"gone.sh": "no need"}},
		map[string]string{"one.sh": "100755", "two.sh": "100755"}, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	got := kept(t, report)
	if len(got) != 3 || got[0] != "hooks.ready | one.sh | pass |  | 4" || !strings.HasPrefix(got[1], "hooks.ready | gone.sh | waived | ") ||
		!strings.HasSuffix(got[1], " | not_applicable") || got[2] != "hooks.ready | two.sh | pass |  | 4" {
		t.Errorf("results %q", got)
	}
}

// Each risk test has the time of its own runs, and the bug tests of a hotfix too, whose lines come after
// all of them ran.
func TestEachTestHasItsOwnTime(t *testing.T) {
	t.Parallel()
	const other = "other/o_test.go"
	for _, bug := range []bool{false, true} {
		p := proof(map[string]string{other: testA})
		c := &clock{}
		takes := func(answer func(verify.Command) verify.Done, seconds int) func(verify.Command) verify.Done {
			return func(cmd verify.Command) verify.Done {
				n := seconds
				if strings.Contains(strings.Join(cmd.Args, " "), "./other") {
					n *= 10
				}
				return c.take(n, answer(cmd))
			}
		}
		p.green, p.red = takes(passes, 1), takes(breaks, 2)
		evidence, want := risks(fooTest, other), []string{"3", "30"}
		if bug {
			evidence, want = bugs(fooTest, other), []string{"1", "10"}
		}
		got := kept(t, p.prove(t, evidence, []string{"internal/foo/foo.go", fooTest, other}, func(r *verify.Request) { r.Now = c.now }))
		got = got[len(got)-2:]
		if !strings.Contains(got[0], " | "+fooTest+" | pass | ") || !strings.HasSuffix(got[0], " | "+want[0]) ||
			!strings.Contains(got[1], " | "+other+" | pass | ") || !strings.HasSuffix(got[1], " | "+want[1]) {
			t.Errorf("bug %v: results %q", bug, got)
		}
	}
}

// Every state a line can have is one the journal takes.
func TestAStateNobodyKnowsIsRefused(t *testing.T) {
	t.Parallel()
	bad := journal.CheckEnd{Profile: "go", State: "full", Availability: journal.NotApplicable, Source: "checks", MethodVersion: "1"}
	if bad.Validate() == nil {
		t.Error("a state of a plan was taken")
	}
}
