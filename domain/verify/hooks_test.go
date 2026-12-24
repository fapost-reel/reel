package verify_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// gate runs the scripts over a report of checks that passed, by a runner that answers for each script.
func gate(t *testing.T, h verify.Hooks, modes map[string]string, changed []string, answer map[string]verify.Done) (verify.Report, *project) {
	t.Helper()
	p := &project{answer: func(line string) verify.Done { return answer[strings.TrimPrefix(line, "bash ")] }}
	if h.Gate == "" {
		h.Gate = "ready"
	}
	if h.Shown == "" {
		h.Limit, h.Shown = 5*time.Minute, "5m"
	}
	h.Task, h.Base = "add-it", strings.Repeat("a", 40)
	report := verify.Report{Verdict: verify.Passed}
	if err := report.Hooks(context.Background(), h, modes, changed, p); err != nil {
		t.Fatal(err)
	}
	return report, p
}

func scripts(names ...string) map[string]string {
	out := map[string]string{}
	for _, name := range names {
		out[name] = "100755"
	}
	return out
}

func lines(t *testing.T, r verify.Report, want verify.Verdict, lines ...string) {
	t.Helper()
	if r.Verdict != want || !slices.Equal(r.Lines(), lines) {
		t.Errorf("%s %q, want %s %q", r.Verdict, r.Lines(), want, lines)
	}
}

func TestEveryScriptRunsAndSaysWhatItCameTo(t *testing.T) {
	t.Parallel()
	r, p := gate(t, verify.Hooks{Paths: []string{"a.sh", "b.sh", "c.sh"}}, scripts("a.sh", "b.sh", "c.sh"), nil, map[string]verify.Done{
		"./a.sh": {Code: 3, Output: []byte("first\n")}, "./b.sh": {Output: []byte("second\n")}, "./c.sh": {Code: 2, Output: []byte("third\n")},
	})
	lines(t, r, verify.Failed, "hooks.ready: a.sh: fail (exited 3)", "hooks.ready: b.sh: pass", "hooks.ready: c.sh: fail (exited 2)")
	if !slices.Equal(p.ran, []string{"./a.sh", "./b.sh", "./c.sh"}) {
		t.Errorf("%q", p.ran)
	}
	section, log := r.Section(), r.Log()
	for _, want := range []string{"Output of hooks.ready: a.sh:\n\n    first", "Output of hooks.ready: c.sh:\n\n    third"} {
		if !strings.Contains(section, want) {
			t.Errorf("no %q in\n%s", want, section)
		}
	}
	if strings.Contains(section, "second") || !strings.Contains(log, "second") || strings.Contains(section, "verify:") || strings.Contains(section, "sandbox refuses") {
		t.Errorf("section\n%s\nlog\n%s", section, log)
	}
	if said := r.Said(); !slices.Equal(said, []string{"hooks.ready: b.sh: pass\nsecond"}) {
		t.Errorf("%q", said)
	}
}

func TestHowAScriptEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		done    verify.Done
		verdict verify.Verdict
		line    string
	}{
		"zero":      {verify.Done{}, verify.Passed, "pass"},
		"one":       {verify.Done{Code: 1}, verify.Failed, "fail (exited 1)"},
		"refused":   {verify.Done{Code: 1, Refused: true}, verify.Blocked, "blocked (the sandbox or the closed network refused it)"},
		"absent":    {verify.Done{Code: 127}, verify.Blocked, "blocked (it could not start, exit 127)"},
		"denied":    {verify.Done{Code: 126}, verify.Blocked, "blocked (it could not start, exit 126)"},
		"killed":    {verify.Done{Code: -1}, verify.Blocked, "blocked (killed by a signal)"},
		"a child":   {verify.Done{Code: 137}, verify.Blocked, "blocked (killed by a signal)"},
		"php":       {verify.Done{Code: 255}, verify.Failed, "fail (exited 255)"},
		"no signal": {verify.Done{Code: 128}, verify.Failed, "fail (exited 128)"},
		"late":      {verify.Done{Code: 0, Late: true}, verify.Blocked, "blocked (did not finish in 5m and was stopped)"},
	} {
		r, _ := gate(t, verify.Hooks{Paths: []string{"a.sh"}}, scripts("a.sh"), nil, map[string]verify.Done{"./a.sh": c.done})
		if r.Verdict != c.verdict || !slices.Equal(r.Lines(), []string{"hooks.ready: a.sh: " + c.line}) {
			t.Errorf("%s: %s %q", name, r.Verdict, r.Lines())
		}
		advice := strings.Contains(r.Section(), "raise hooks.timeout in .ai/config.yaml")
		if advice != c.done.Late || strings.Contains(r.Section(), "verify.full_run: ci") {
			t.Errorf("%s:\n%s", name, r.Section())
		}
	}
	// A fail stands before a block.
	r, _ := gate(t, verify.Hooks{Paths: []string{"a.sh", "b.sh"}}, scripts("a.sh", "b.sh"), nil, map[string]verify.Done{"./a.sh": {Code: 127}, "./b.sh": {Code: 1}})
	if r.Verdict != verify.Failed {
		t.Errorf("%s", r.Verdict)
	}
}

// What cannot be run by its path refuses, and nothing of it is started.
func TestAPathNoScriptCanBeRunBy(t *testing.T) {
	t.Parallel()
	r, p := gate(t, verify.Hooks{Paths: []string{"gone.sh", "removed.sh", "/abs.sh", "../out.sh"}}, scripts("here.sh"), []string{"removed.sh"}, nil)
	lines(t, r, verify.Failed, "hooks.ready: gone.sh: blocked (does not exist)", "hooks.ready: removed.sh: fail (does not exist)",
		"hooks.ready: /abs.sh: blocked (is absolute)", "hooks.ready: ../out.sh: blocked (leaves the project)")
	if len(p.ran) != 0 {
		t.Errorf("%q", p.ran)
	}
}

// Each script has its own limit and is told the gate, and one that cannot be executed runs through bash.
func TestWhatAGateHandsAScript(t *testing.T) {
	t.Parallel()
	_, p := gate(t, verify.Hooks{Gate: "ship", Paths: []string{"./a.sh", "b.sh"}, Limit: time.Minute, Shown: "1m", Documents: map[string][]byte{"task.md": []byte("do")}},
		map[string]string{"a.sh": "100644", "b.sh": "100755"}, nil, nil)
	if !slices.Equal(p.ran, []string{"bash ./a.sh", "./b.sh"}) {
		t.Fatalf("%q", p.ran)
	}
	for _, c := range p.got {
		if !c.Own || c.Limit != time.Minute || string(c.Dirs["JIG_TASK_DIR"]["task.md"]) != "do" ||
			!slices.Equal(c.Env, []string{"JIG_TASK_ID=add-it", "JIG_GATE=ship", "JIG_BASE=" + strings.Repeat("a", 40)}) {
			t.Errorf("%+v", c)
		}
	}
	// No limit is none.
	_, p = gate(t, verify.Hooks{Paths: []string{"a.sh"}, Shown: "0"}, scripts("a.sh"), nil, nil)
	if !p.got[0].Own || p.got[0].Limit != 0 {
		t.Errorf("%+v", p.got[0])
	}
	r, _ := gate(t, verify.Hooks{Paths: []string{"a.sh"}, Shown: "5m", Note: "hooks.timeout abc is not a duration; using 5m"}, scripts("a.sh"), nil, nil)
	if !strings.Contains(r.Section(), "hooks.timeout abc is not a duration; using 5m") {
		t.Errorf("%s", r.Section())
	}
}

// A person's word sets aside one script's refusal: it still runs, and the others still refuse.
func TestAScriptAPersonSetAside(t *testing.T) {
	t.Parallel()
	waived := map[string]string{"a.sh": "not today", "gone.sh": "removed on purpose", "other.sh": "nothing"}
	r, p := gate(t, verify.Hooks{Paths: []string{"a.sh", "gone.sh"}, Waived: waived}, scripts("a.sh"), nil,
		map[string]verify.Done{"./a.sh": {Code: 3, Output: []byte("said\n")}})
	lines(t, r, verify.Passed, "hooks.ready: a.sh: waived (exited 3; set aside by a person: not today)",
		"hooks.ready: gone.sh: waived (does not exist; set aside by a person: removed on purpose)")
	if !slices.Equal(p.ran, []string{"./a.sh"}) || len(r.Said()) != 1 || !strings.Contains(r.Log(), "said") {
		t.Errorf("%q %q", p.ran, r.Said())
	}
	r, _ = gate(t, verify.Hooks{Paths: []string{"a.sh", "b.sh"}, Waived: waived}, scripts("a.sh", "b.sh"), nil,
		map[string]verify.Done{"./a.sh": {Code: 3}, "./b.sh": {Code: 1}})
	if r.Verdict != verify.Failed || !slices.Equal(artifacts.RefusedHooks(verify.Document(r, nil)), []artifacts.RefusedHook{{Gate: "ready", Path: "b.sh"}}) {
		t.Errorf("%s %q", r.Verdict, r.Lines())
	}
}

// A limit that was set aside asks nobody to raise it.
func TestTheLimitOfAScriptSetAsideIsNoAdvice(t *testing.T) {
	t.Parallel()
	late := map[string]verify.Done{"./a.sh": {Late: true}, "./b.sh": {}}
	r, _ := gate(t, verify.Hooks{Paths: []string{"a.sh", "b.sh"}, Waived: map[string]string{"a.sh": "slow today"}}, scripts("a.sh", "b.sh"), nil, late)
	if r.Verdict != verify.Passed || strings.Contains(r.Section(), "raise hooks.timeout") {
		t.Errorf("%s\n%s", r.Verdict, r.Section())
	}
}

// What the scripts wrote fails the gate, and no one sets it aside.
func TestAScriptThatWritesFailsTheGate(t *testing.T) {
	t.Parallel()
	r, _ := gate(t, verify.Hooks{Paths: []string{"a.sh"}}, scripts("a.sh"), nil, nil)
	r.ChangedByScripts([]string{"made.txt"})
	lines(t, r, verify.Failed, "hooks.ready: a.sh: pass", "tree: files changed by the project's scripts: fail (made.txt)")
	document := verify.Document(r, nil)
	if artifacts.OnlyHooks(document) || len(artifacts.RedChecks(document)) != 1 {
		t.Errorf("%s", document)
	}
}

// A change of a script of any gate is named, so that no task mends its own gate unseen.
func TestAChangedScriptIsNamed(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{"check.sh": "x"})
	report := p.run(t, verify.Request{Profiles: []string{"generic"}, Changed: []string{"check.sh", "a.go"}, Scripts: []string{"./check.sh", "other.sh"}})
	if !strings.Contains(report.Section(), "The change touches what decides the checks: check.sh\n") {
		t.Errorf("%s", report.Section())
	}
}

// A script that passed is no check of a profile whose tool is missing.
func TestAPassingScriptDoesNotStandForAMissingTool(t *testing.T) {
	t.Parallel()
	p := goProject(map[string]string{".ai/profiles/own/verify.sh": "x", ".ai/profiles/own/profile.yaml": "name: own\n"})
	p.answer = func(line string) verify.Done {
		if strings.HasSuffix(line, "verify.sh") {
			return verify.Done{Code: 2}
		}
		return verify.Done{}
	}
	report := p.run(t, verify.Request{Profiles: []string{"own"}})
	if report.Verdict != verify.Blocked {
		t.Fatalf("%s %q", report.Verdict, report.Lines())
	}
	if err := report.Hooks(context.Background(), verify.Hooks{Gate: "ready", Paths: []string{"a.sh"}, Shown: "5m"}, scripts("a.sh"), nil, p); err != nil {
		t.Fatal(err)
	}
	if report.Verdict != verify.Blocked {
		t.Errorf("%s %q", report.Verdict, report.Lines())
	}
}
