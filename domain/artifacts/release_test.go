package artifacts

import (
	"errors"
	"strings"
	"testing"
)

func releaseInput() ReleaseContent {
	return ReleaseContent{
		Last:    ReleaseLast{Number: "0.1.0", Tag: "v0.1.0", Commit: strings.Repeat("1", 40)},
		Changes: []ReleaseInputChange{{Commit: strings.Repeat("a", 40), Title: "Export the queue"}, {Commit: strings.Repeat("b", 40), Title: "CI"}},
		Rules:   ReleaseRules{Number: "VERSION", Notes: "CHANGES.txt"},
	}
}

const releaseSection = "Release 0.2.0\n\n* You can export the queue.\n"

func releaseReport() ReleaseReport {
	return ReleaseReport{Number: "0.2.0", Section: releaseSection, Changes: []ReleaseReportChange{
		{Commit: strings.Repeat("a", 40), Line: "* You can export the queue."},
		{Commit: strings.Repeat("b", 40), LeftOut: "no user notices it"},
	}}
}

// releaseFiles are what the number's file and the notes hold now and held at the run's base.
func releaseFiles() (now, before map[string]string) {
	now = map[string]string{"VERSION": "0.2.0\n", "CHANGES.txt": releaseSection + "\nRelease 0.1.0\n"}
	before = map[string]string{"VERSION": "0.1.0\n", "CHANGES.txt": "Release 0.1.0\n"}
	return now, before
}

func TestAReleaseReportIsHeldToTheRunAndTheFiles(t *testing.T) {
	type files = map[string]string
	check := func(change func(*ReleaseContent, *ReleaseReport, files, files), answer string) error {
		in, out := releaseInput(), releaseReport()
		now, before := releaseFiles()
		if change != nil {
			change(&in, &out, now, before)
		}
		// A file whose text is "unreadable" fails to be read.
		read := func(from files) func(string) (string, bool, error) {
			return func(path string) (string, bool, error) {
				s, ok := from[path]
				if s == "unreadable" {
					return "", false, errors.New("it is a link")
				}
				return s, ok, nil
			}
		}
		return CheckRelease(in, out, answer, ReleaseFiles{Now: read(now), Before: read(before)})
	}
	if err := check(nil, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(*ReleaseContent, *ReleaseReport, files, files)
		answer string
		says   string
	}{
		"a commit not named":   {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Changes = r.Changes[:1] }, says: strings.Repeat("b", 12)},
		"a commit named twice": {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Changes = append(r.Changes, r.Changes[0]) }, says: "twice"},
		"a commit of nothing": {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) {
			r.Changes = append(r.Changes, ReleaseReportChange{Commit: strings.Repeat("c", 40), LeftOut: "x"})
		}, says: "not one of"},
		"neither line nor reason":          {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Changes[1].LeftOut = "" }, says: "why it is left out"},
		"both":                             {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Changes[1].Line = "* CI." }, says: "why it is left out"},
		"a line not in the section":        {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Changes[0].Line = "* Something else." }, says: "not in the section"},
		"the section not in the notes":     {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { now["CHANGES.txt"] = "Release 0.1.0\n" }, says: "CHANGES.txt"},
		"no notes file":                    {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { delete(now, "CHANGES.txt") }, says: "CHANGES.txt"},
		"an empty section":                 {change: func(_ *ReleaseContent, r *ReleaseReport, _, _ files) { r.Section = " \n" }, says: "section"},
		"the number not in its file":       {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { now["VERSION"] = "0.1.0\n" }, says: "VERSION"},
		"the number inside another":        {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { now["VERSION"] = "10.2.0 0.2.01 0.2.0.1\n" }, says: "VERSION"},
		"the number there before":          {change: func(_ *ReleaseContent, _ *ReleaseReport, _, before files) { before["VERSION"] = "needs 0.2.0\n" }, says: "already"},
		"another number than the person's": {answer: "0.3.0", says: "0.3.0"},
		"no answer":                        {answer: "-", says: "no person"},
		"the notes cannot be read":         {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { now["CHANGES.txt"] = "unreadable" }, says: "cannot be read"},
		"the number cannot be read":        {change: func(_ *ReleaseContent, _ *ReleaseReport, now, _ files) { now["VERSION"] = "unreadable" }, says: "cannot be read"},
		// An unreadable file of the base is not one that was not there.
		"the old number cannot be read":   {change: func(_ *ReleaseContent, _ *ReleaseReport, _, before files) { before["VERSION"] = "unreadable" }, says: "cannot be read"},
		"the rules' document not written": {change: func(in *ReleaseContent, _ *ReleaseReport, _, _ files) { in.Document = "rules\n" }, says: ReleaseRulesFile},
		"the rules' document rewritten": {change: func(in *ReleaseContent, _ *ReleaseReport, now, _ files) {
			in.Document, now[ReleaseRulesFile] = "rules\n", "other rules\n"
		}, says: ReleaseRulesFile},
	} {
		answer := c.answer
		switch answer {
		case "":
			answer = "0.2.0"
		case "-":
			answer = ""
		}
		if err := check(c.change, answer); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.says)
		}
	}
	// A project may keep no notes, or its number in the tag alone, but not both and a pull request.
	if err := check(func(in *ReleaseContent, r *ReleaseReport, _, _ files) {
		in.Rules.Notes, r.Section, r.Changes[0].Line = "", "", "* You can export the queue."
		r.Section = releaseSection
	}, "0.2.0"); err != nil {
		t.Errorf("no notes: %v", err)
	}
	if err := check(func(in *ReleaseContent, _ *ReleaseReport, now, _ files) { in.Rules.Number = ""; delete(now, "VERSION") }, "0.2.0"); err != nil {
		t.Errorf("the number in the tag only: %v", err)
	}
}

func TestTheReportOfAReleaseIsReadFromItsBlock(t *testing.T) {
	block := "## Release\n\n```json\n{\"number\":\"0.2.0\",\"section\":\"s\",\"changes\":[{\"change\":\"abc\",\"left_out\":\"x\"}]}\n```\n"
	got, err := ParseReleaseReport("The notes.\n\n" + block)
	if err != nil || got.Number != "0.2.0" || got.Section != "s" || len(got.Changes) != 1 || got.Changes[0].LeftOut != "x" {
		t.Fatalf("%+v, %v", got, err)
	}
	for name, summary := range map[string]string{
		"no block":      "The notes.",
		"no heading":    "```json\n{}\n```\n",
		"not JSON":      "## Release\n\n```json\nnumber: 1\n```\n",
		"not closed":    "## Release\n\n```json\n{}\n",
		"two of them":   block + "\n" + block,
		"no number":     "## Release\n\n```json\n{\"section\":\"s\"}\n```\n",
		"unknown field": "## Release\n\n```json\n{\"number\":\"1.0.0\",\"extra\":1}\n```\n",
	} {
		if _, err := ParseReleaseReport(summary); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}
