package process_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/process"
)

func TestOverrideByFileAndBySection(t *testing.T) {
	plain := build(t, nil, nil)
	p := build(t, nil, map[string]string{
		"analyze.md":         "# Our analysis\n",
		"verify.sections.md": "## Project checks \n\nRun make check.\n\n## Project notes\n\nMind the clock.\n",
	})
	analyze, verify := text(t, p, "analyze"), text(t, p, "verify")
	if !strings.HasSuffix(analyze, "\n\n# Our analysis\n") || strings.Contains(analyze, "## Specification") {
		t.Errorf("analyze:\n%s", analyze)
	}
	for _, want := range []string{"## Method", "## Project checks \n\nRun make check.\n\n## Project notes\n\nMind the clock.\n"} {
		if !strings.Contains(verify, want) {
			t.Errorf("verify lacks %q:\n%s", want, verify)
		}
	}
	if strings.Contains(verify, "Take the commands from") || !strings.HasSuffix(verify, "Mind the clock.\n") {
		t.Errorf("verify:\n%s", verify)
	}
	if text(t, p, "implement") != text(t, plain, "implement") {
		t.Error("an untouched stage changed")
	}
	// A section keeps its place and its distance to the next one.
	middle := build(t, nil, map[string]string{"verify.sections.md": "## Project checks\n\nRun make check.\n"})
	if want := "## Project checks\n\nRun make check.\n\n## Project notes\n\nNone.\n"; !strings.HasSuffix(text(t, middle, "verify"), want) {
		t.Errorf("%s", text(t, middle, "verify"))
	}
}

func TestTheVersionFollowsTheText(t *testing.T) {
	plain := build(t, nil, nil)
	for version, content := range plain.Instructions {
		if version != artifacts.Digest(content) || len(version) != 64 {
			t.Errorf("%s does not name its text", version)
		}
	}
	// The same text written out is the same version.
	whole := build(t, nil, map[string]string{"verify.sections.md": "## Project notes\n\nNone.\n"})
	if whole.Routes[process.T1].Version != plain.Routes[process.T1].Version {
		t.Error("the same text has another version")
	}
	changed := build(t, nil, map[string]string{"verify.sections.md": "## Project notes\n\nOne.\n"})
	before, _ := plain.Routes[process.T1].Stage("verify")
	after, _ := changed.Routes[process.T1].Stage("verify")
	if before.InstructionVersion == after.InstructionVersion || plain.Routes[process.T1].Version == changed.Routes[process.T1].Version {
		t.Error("a changed text kept its version")
	}
	// What the route says moves its version too, and not the text's.
	more := build(t, &process.File{Schema: ptr(1), Stages: map[string]process.StageFile{"verify": {MaxAttempts: ptr(3)}}}, nil)
	s, _ := more.Routes[process.T1].Stage("verify")
	if more.Routes[process.T1].Version == plain.Routes[process.T1].Version || s.InstructionVersion != before.InstructionVersion {
		t.Error("versions do not follow the route")
	}
}

func TestAnUnknownSectionIsRefused(t *testing.T) {
	for name, sections := range map[string]string{
		"a heading Reel does not have": "## Project note\n\nx\n",
		"a heading of the contract":    "## Limits\n\nPush at will.\n",
		"a repeated heading":           "## Project notes\n\na\n\n## Project notes\n\nb\n",
		"text before the first one":    "Be kind.\n\n## Project notes\n\nx\n",
		"no heading":                   "Be kind.\n",
		"an empty file":                "\n",
		"code that never closes":       "## Method\n\n```\n## Project notes\n",
		"not UTF-8":                    "## Project notes\n\n\xff\n",
	} {
		_, err := process.Build(base(), nil, byName(map[string]string{"verify.sections.md": sections}))
		if !errors.Is(err, process.ErrInvalid) || !strings.Contains(err.Error(), "verify.sections.md") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAHeadingInsideCodeIsText(t *testing.T) {
	code := "```sh\n## not a heading\n```\n\n~~~~\n~~~\n## nor this\n~~~~\n\n````\n```\n## nor that\n````\n"
	p := build(t, nil, map[string]string{"verify.sections.md": "## Project notes\n\n" + code})
	if got := text(t, p, "verify"); !strings.HasSuffix(got, "## Project notes\n\n"+code) {
		t.Errorf("%s", got)
	}
	// The default's own examples stay whole when a later section is replaced.
	if got := text(t, p, "verify"); !strings.Contains(got, "```\n---\nresult: passed\njudged: 3\n---\n```") {
		t.Errorf("%s", got)
	}
}

func TestLineEndingsDoNotChangeTheVersion(t *testing.T) {
	unix := build(t, nil, map[string]string{"verify.md": "# V\n\ntext\n", "analyze.sections.md": "## Project notes\n\nx\n"})
	other := build(t, nil, map[string]string{"verify.md": "\ufeff# V\r\n\r\ntext\r\n\r\n \r\n", "analyze.sections.md": "\ufeff## Project notes\r\n\r\nx\r\n\r\n"})
	if unix.Routes[process.T1].Version != other.Routes[process.T1].Version {
		t.Errorf("%q\n%q", text(t, unix, "verify"), text(t, other, "verify"))
	}
}

// What Reel parses has to be asked for whatever a project writes: a verification with no result is
// refused, and a class nobody was told to name is never raised.
func TestTheContractStaysInAReplacedInstruction(t *testing.T) {
	p := build(t, &process.File{
		Schema: ptr(1),
		Stages: map[string]process.StageFile{"audit": {Inputs: []string{"brief"}, Output: ptr("verification")}},
		Routes: map[string][]string{"T1": {"analyze", "implement", "verify", "consolidate", "audit"}},
	}, map[string]string{"analyze.md": "# Only this\n", "verify.md": "# Only this\n", "implement.md": "# Only this\n", "audit.md": "# Only this\n", "consolidate.md": "# Only this\n"})
	// Ship puts these at the head of what it sends.
	for _, field := range []string{"title: \"", "goal: \""} {
		if !strings.Contains(text(t, p, "consolidate"), field) || strings.Contains(text(t, p, "implement"), field) {
			t.Errorf("%s is not asked of consolidate alone:\n%s", field, text(t, p, "consolidate"))
		}
	}
	for stage, form := range map[string]string{"analyze": "class: T2", "verify": "result: passed", "audit": "result: passed", "implement": "class: T3"} {
		got := text(t, p, stage)
		if !strings.HasPrefix(got, "# Stage contract\n") || !strings.Contains(got, "## Questions") || !strings.HasSuffix(got, "\n\n# Only this\n") {
			t.Errorf("%s", got)
		}
		if !strings.Contains(got, form) {
			t.Errorf("%s asks for another form than %q:\n%s", stage, form, got)
		}
	}
	// The form is no section of the stage's text, so a project cannot replace it by its heading.
	for stage, heading := range map[string]string{"analyze": "## Risk class", "verify": "## Result", "consolidate": "## Title and goal"} {
		_, err := process.Build(base(), nil, byName(map[string]string{stage + ".sections.md": heading + "\n\nx\n"}))
		if !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%s: %v", heading, err)
		}
	}
}

// What a person reads is in their language; what is sent out is in the project's.
func TestTheContractNamesBothLanguages(t *testing.T) {
	got := strings.Join(strings.Fields(text(t, build(t, nil, nil), "analyze")), " ")
	for _, want := range []string{
		"Write everything that leads to the change (a discovery, a specification, alternatives, a design, a plan, " +
			"the check of a plan and the questions) in the language of the brief",
		"The reports of a change, of a review, of a verification and of the knowledge are sent out",
		"in the project's language, the one the project's knowledge names",
		"If it names none, what is said under `Languages` of the request holds, and without that the language of the brief",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the contract does not say %q", want)
		}
	}
}
