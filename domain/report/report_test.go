package report_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/report"
)

const (
	key  = "sk-ant-" + "api03-AbCdEf0123456789AbCdEf0123456789"
	path = "/Users/ann/Projects/secret-shop"
	task = "Add the discount for the Contoso invoice"
)

func TestInputHoldsNoFreeText(t *testing.T) {
	typ := reflect.TypeOf(report.Input{})
	for i := range typ.NumField() {
		if k := typ.Field(i).Type; k.Kind() != reflect.String {
			t.Errorf("%s is %s", typ.Field(i).Name, k)
		}
	}
	if typ.Field(5).Type != reflect.TypeOf(executors.Unknown) {
		t.Errorf("the last field is not an ErrorKind")
	}
}

func TestATrapOfFreeTextLeavesNoTrace(t *testing.T) {
	traps := []string{key, path, task}
	for _, trap := range traps {
		r := report.Build(report.Input{Reel: trap, OS: trap, Runtime: trap, RuntimeVersion: trap, Stage: trap,
			Kind: executors.ErrorKind(trap)})
		all := r.Title() + "\n" + r.Text()
		link, _ := report.Link(r.Title(), r.Text())
		if strings.Contains(all+link, trap) || strings.Contains(all, "Contoso") {
			t.Errorf("%q got into the report:\n%s", trap, all)
		}
		if r.Stage != report.Custom || r.Reel != report.Unknown || r.Runtime != report.Unknown {
			t.Errorf("not closed: %+v", r)
		}
	}
}

func TestFormsAreStrict(t *testing.T) {
	good := report.Build(report.Input{Reel: "0.4.0+abc1234.changed", OS: "macOS 15", Runtime: "claude-code",
		RuntimeVersion: "2.1.3", Stage: "implement", Kind: executors.Timeout})
	if good.Reel != "0.4.0+abc1234.changed" || good.OS != "macOS 15" || good.Runtime != "claude-code" ||
		good.RuntimeVersion != "2.1.3" || good.Stage != "implement" || good.Kind != executors.Timeout {
		t.Errorf("a good one changed: %+v", good)
	}
	for name, in := range map[string]report.Input{
		"version with text": {Reel: "0.4.0 ann@example.com"},
		"build uppercase":   {Reel: "0.4.0+ABCDEF1"},
		"os with a name":    {OS: "macOS 15 ann"},
		"foreign runtime":   {Runtime: "acme-agent"},
		"runtime version":   {RuntimeVersion: "2.1.3 (/Users/ann)"},
		"two lines":         {RuntimeVersion: "2\n3"},
	} {
		r := report.Build(in)
		if r.Reel != report.Unknown || r.OS != report.Unknown || r.Runtime != report.Unknown || r.RuntimeVersion != report.Unknown {
			t.Errorf("%s passed: %+v", name, r)
		}
	}
	if r := report.Build(report.Input{Stage: "implement", Kind: "weird"}); r.Kind != executors.Unknown {
		t.Errorf("kind = %q", r.Kind)
	}
}

func TestTheStagesAreThoseOfTheDefaultProcess(t *testing.T) {
	names := regexp.MustCompile(`(?m)^  ([a-z][a-z-]*):$`)
	text := string(process.DefaultFile())
	_, stages, _ := strings.Cut(text, "\nstages:\n")
	stages, _, _ = strings.Cut(stages, "\nroutes:")
	var want []string
	for _, m := range names.FindAllStringSubmatch(stages, -1) {
		want = append(want, m[1])
	}
	got := report.Stages()
	if len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("stages = %v, the process file has %v", got, want)
	}
}

func TestTheTitleHoldsTheClosedFieldsAlone(t *testing.T) {
	for _, r := range []report.Report{
		report.Build(report.Input{Reel: "0.4.0", Stage: "Реализация\nline two " + strings.Repeat("x", 9000), Kind: "кириллица"}),
		report.Build(report.Input{Reel: "0.4.0"}),
	} {
		title := r.Title()
		if strings.ContainsAny(title, "\n\r") || len(title) > 80 || !regexp.MustCompile(`^[ -~]+$`).MatchString(title) {
			t.Errorf("title %q", title)
		}
	}
	if got := report.Build(report.Input{Stage: "ship", Kind: executors.Network}).Title(); got != "Fault report: ship network" {
		t.Errorf("title = %q", got)
	}
	if got := report.Build(report.Input{Reel: "0.4.0"}).Title(); got != "Fault report: Reel 0.4.0" {
		t.Errorf("title = %q", got)
	}
	if text := report.Build(report.Input{Reel: "0.4.0"}).Text(); strings.Contains(text, "Runtime") || strings.Contains(text, "Stage") {
		t.Errorf("a report about no stage names one, or a runtime: %q", text)
	}
}

func TestALinkIsMadeOfTheEditAndNeverCut(t *testing.T) {
	r := report.Build(report.Input{Reel: "0.4.0", Stage: "ship", Kind: executors.Network})
	link, ok := report.Link(r.Title(), r.Text()+"Edited by me ✓")
	if !ok || !strings.HasPrefix(link, report.Repository+"/issues/new?") || !strings.Contains(link, "Edited+by+me") {
		t.Errorf("link = %q, %v", link, ok)
	}
	long := r.Text() + strings.Repeat("я", 3000)
	if link, ok := report.Link(r.Title(), long); ok || len(link) <= report.LinkLimit {
		t.Errorf("an over-long link is ok (%d)", len(link))
	}
	if report.Empty() != report.Repository+"/issues/new" {
		t.Error(report.Empty())
	}
}

func TestACheckWarnsOfWhatIsInTheEdit(t *testing.T) {
	for name, c := range map[string]struct{ text, home, user string }{
		"key":  {"my key " + key, "/Users/ann", "ann"},
		"home": {"see /srv/ann-home/x", "/srv/ann-home", "zed"},
		"user": {"it is Annabelle", "/h", "annabelle"},
		"path": {"in ~/work", "/h", "zed"},
		"win":  {`C:\work`, "/h", "zed"},
	} {
		if got := report.Check(c.text, "", c.home, c.user); len(got) == 0 {
			t.Errorf("%s: no warning", name)
		}
	}
	if got := report.Check("It stopped at the review.", "", "/Users/ann", "ann-"); len(got) != 0 {
		t.Errorf("warned: %v", got)
	}
	for _, w := range report.Check("k "+key, "", "", "") {
		if strings.Contains(w, "AbCdEf") {
			t.Errorf("a warning names the key: %q", w)
		}
	}
}

func TestTheDraftItselfWarnsOfNoUserName(t *testing.T) {
	draft := report.Build(report.Input{Reel: "0.4.0", OS: "macOS 15", Runtime: "claude-code", RuntimeVersion: "2.1.3",
		Stage: "implement", Kind: executors.Timeout}).Text()
	for _, user := range []string{"tim", "mac", "claude", "reel", "stage"} {
		if got := report.Check(draft+"It stopped sometimes.", draft, "/h", user); len(got) != 0 {
			t.Errorf("%s: warned of Reel's own words: %v", user, got)
		}
		if got := report.Check(draft+"Asked "+user+", who saw it.", draft, "/h", user); len(got) != 1 {
			t.Errorf("%s: the person's own line: %v", user, got)
		}
	}
}
