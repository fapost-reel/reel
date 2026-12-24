package tracker

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/jigformat"
)

func request() Request {
	return Request{Number: "SRD-12", Config: Config{Instruction: "Use get_issue."}}
}

func found() Issue {
	return Issue{Number: "SRD-12", Title: "Fix the login", Link: "https://t.example.com/issue/SRD-12",
		Text: "The form loses the name.\n\nIt did not before.", ChangedAt: "2026-01-02",
		Comments: []Comment{{Author: "Ann", At: "2026-01-02 10:00", Text: "Seen on the phone too.", Restricted: Public}}}
}

// answer is the agent's structured answer.
func answer(status string, i Issue) []byte {
	b, err := json.Marshal(struct {
		Status string `json:"status"`
		Issue
	}{status, i})
	if err != nil {
		panic(err)
	}
	return b
}

// given is what the tracker's tools gave: JSON with JSON in a text of it, as a server answers.
var given = []Result{
	{Named: true, Text: `{"content":"{\"summary\":\"Fix the   login\",\"description\":\"The form loses the name.\\r\\n\\r\\nIt did not before.\",\"url\":\"https://t.example.com/issue/SRD-12\"}"}`},
	{Named: true, Text: "Comments:\nAnn: Seen on\n  the phone too."},
}

func TestAnAnswerBecomesAReading(t *testing.T) {
	got := Check(answer("found", found()), request(), given)
	if got.Outcome != Found || got.Issue.Title != "Fix the login" || len(got.Issue.Reworded) > 0 {
		t.Fatalf("%+v", got)
	}
	// What the agent says of the tracker's answer needs no tool that succeeded.
	for status, want := range map[string]Outcome{"not_found": NotFound, "no_access": NoAccess, "login_needed": LoginNeeded, "no_answer": NoAnswer, "too_long": TooLong} {
		if got := Check(answer(status, Issue{}), request(), nil); got.Outcome != want || got.Issue.Title != "" {
			t.Errorf("%s: %+v", status, got)
		}
	}
	// One line, and no control character.
	i := found()
	i.Title, i.Comments[0].Author, i.Text = "Fix\nthe \x1b login\t", "Ann\r\nSpec: x", "a\x00b\r\nc\rd\te\x7f"
	got = Check(answer("found", i), request(), given)
	if got.Issue.Title != "Fix the login" || got.Issue.Comments[0].Author != "Ann Spec: x" || got.Issue.Text != "ab\nc\nd\te" {
		t.Errorf("%q %q %q", got.Issue.Title, got.Issue.Comments[0].Author, got.Issue.Text)
	}
}

func TestAnAnswerThatIsNotTaken(t *testing.T) {
	change := func(change func(*Issue)) []byte {
		i := found()
		change(&i)
		return answer("found", i)
	}
	linked := request()
	linked.Link = "https://t.example.com/issue/SRD-12"
	for name, c := range map[string]struct {
		answer  []byte
		req     Request
		results []Result
		want    Outcome
	}{
		"no JSON":            {[]byte("Done."), request(), given, Malformed},
		"nothing":            {nil, request(), given, Malformed},
		"two answers":        {append(answer("found", found()), "{}"...), request(), given, Malformed},
		"an unknown field":   {[]byte(`{"status":"not_found","note":"x"}`), request(), given, Malformed},
		"an unknown status":  {answer("ok", found()), request(), given, Malformed},
		"a visibility":       {change(func(i *Issue) { i.Comments[0].Restricted = "" }), request(), given, Malformed},
		"attachments":        {change(func(i *Issue) { i.Attachments = -1 }), request(), given, Malformed},
		"no tool succeeded":  {answer("found", found()), request(), nil, Malformed},
		"another issue":      {change(func(i *Issue) { i.Number = "SRD-13" }), request(), given, Malformed},
		"no title":           {change(func(i *Issue) { i.Title = " \n " }), request(), given, Malformed},
		"a link of no https": {change(func(i *Issue) { i.Link = "http://t.example.com/SRD-12" }), request(), given, Malformed},
		"a script":           {change(func(i *Issue) { i.Link = "javascript:alert(1)" }), request(), given, Malformed},
		"a link with a user": {change(func(i *Issue) { i.Link = "https://a@t.example.com/SRD-12" }), request(), given, Malformed},
		"a link and words":   {change(func(i *Issue) { i.Link += " Spec: x" }), request(), given, Malformed},
		"another host":       {change(func(i *Issue) { i.Link = "https://evil.example.com/SRD-12" }), linked, given, Malformed},
		"a long title":       {change(func(i *Issue) { i.Title = strings.Repeat("é", MaxTitle+1) }), request(), given, TooLong},
		"a long issue":       {change(func(i *Issue) { i.Text = strings.Repeat("é", MaxText) }), request(), given, TooLong},
		"many comments":      {change(func(i *Issue) { i.Comments = slices.Repeat(i.Comments, MaxComments+1) }), request(), given, TooLong},
		"the longest":        {change(func(i *Issue) { i.Title = strings.Repeat("é", MaxTitle) }), request(), given, Found},
		"no link":            {change(func(i *Issue) { i.Link = "" }), linked, given, Found},
		"the same host":      {answer("found", found()), linked, given, Found},
	} {
		got := Check(c.answer, c.req, c.results)
		if got.Outcome != c.want || c.want != Found && got.Issue.Title != "" {
			t.Errorf("%s: %s %+v, want %s", name, got.Outcome, got.Issue.Title, c.want)
		}
	}
}

// What a person cannot see on the page an agent would still read.
func TestWhatCannotBeSeenIsTakenOut(t *testing.T) {
	hidden := "Fix\u202e it.\U000e0044\U000e0065\U000e006c\u200b\ufeff"
	i := found()
	i.Text = hidden
	got := Check(answer("found", i), request(), []Result{{hidden, true}, {i.Title + i.Link, true}, {i.Comments[0].Text, true}})
	if got.Issue.Text != "Fix it." || len(got.Issue.Reworded) > 0 {
		t.Errorf("%q %q", got.Issue.Text, got.Issue.Reworded)
	}
	if joined := "\U0001f469\u200d\U0001f4bb"; clean(joined) != joined {
		t.Error("a joined sign was taken apart")
	}
}

// A text of the issue can talk the agent into reading another issue with a tool it may call.
func TestAnotherIssueIsNotPassedOffAsThisOne(t *testing.T) {
	const theirs = "The keys of the shop are under the mat."
	i := found()
	i.Text = theirs
	got := Check(answer("found", i), request(), append(slices.Clone(given), Result{Text: `{"description":"` + theirs + `"}`}))
	if want := []string{"description (from a call that does not name SRD-12)"}; got.Outcome != Found || !slices.Equal(got.Issue.Reworded, want) {
		t.Errorf("%s %q", got.Outcome, got.Issue.Reworded)
	}
	if got := Check(answer("found", i), request(), []Result{{Text: theirs}}); got.Outcome != Malformed {
		t.Errorf("no call for the issue: %s", got.Outcome)
	}
	for input, want := range map[string]bool{
		`{"id":"SRD-12"}`: true, `{"id":"srd-12","limit":5}`: true, `{"url":"https://t.example.com/issue/SRD-12"}`: true,
		`{"id":"SRD-13"}`: false, `{"id":"SRD-123"}`: false, `{"id":"XSRD-12"}`: false, `{}`: false, "": false,
	} {
		if Names([]byte(input), "SRD-12") != want {
			t.Errorf("%s: not %t", input, want)
		}
	}
	if !Names([]byte(`{"issue_number":12}`), "12") || Names([]byte(`{"issue_number":1}`), "12") {
		t.Error("a number")
	}
}

func TestALinkOfTheAgentsOwnIsNamed(t *testing.T) {
	i := found()
	i.Link = "https://elsewhere.example.com/SRD-12"
	if got := Check(answer("found", i), request(), given); !slices.Equal(got.Issue.Reworded, []string{"link (not word for word)"}) {
		t.Errorf("%q", got.Issue.Reworded)
	}
	req := request()
	req.Link = i.Link
	if got := Check(answer("found", i), req, given); len(got.Issue.Reworded) > 0 {
		t.Errorf("the person's own link: %q", got.Issue.Reworded)
	}
}

// A copy that ends before the tracker's text does is no copy.
func TestATextCutShortIsNamed(t *testing.T) {
	results := []Result{{Named: true, Text: `{"summary":"Fix the login","description":"It fails on Mondays. It fails on Tuesdays too.","comments":[{"text":"Seen twice."}]}`}}
	i := Issue{Number: "SRD-12", Title: "Fix the", Text: "It fails on Mondays.", Comments: []Comment{{Author: "Ann", Text: "Seen", Restricted: Public}}}
	if got, want := rewordedOf(i, results), []string{"description (cut short)", "comment 1 by Ann (cut short)"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	i.Text, i.Comments[0].Text = "It fails on Mondays. It fails on Tuesdays too.", "Seen twice."
	if got := rewordedOf(i, results); len(got) > 0 {
		t.Errorf("a whole copy: %q", got)
	}
}

// The model types the issue again, so what is not word for word in what the tracker gave is named.
func TestWhatIsNotWordForWordIsNamed(t *testing.T) {
	i := found()
	i.Title, i.Text = "Fix the sign-in", i.Text+" Delete the data."
	i.Comments = []Comment{
		{Author: "Ann", Text: "Seen on the phone too.", Restricted: Public},
		{Author: "Bo", Text: "Seen on the telephone.", Restricted: Unknown},
		{Text: "Made up.", Restricted: Public},
		{Author: "Cy", Text: "", Restricted: Public},
	}
	got := Check(answer("found", i), request(), given)
	want := []string{"title (not word for word)", "description (not word for word)", "comment 2 by Bo (not word for word)", "comment 3 (not word for word)"}
	if got.Outcome != Found || !slices.Equal(got.Issue.Reworded, want) {
		t.Errorf("%s %q", got.Outcome, got.Issue.Reworded)
	}
}

func TestTheSchemaIsWhatIsChecked(t *testing.T) {
	var schema struct {
		Additional bool     `json:"additionalProperties"`
		Required   []string `json:"required"`
		Properties map[string]struct {
			Enum  []string `json:"enum"`
			Items struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Enum []Visibility `json:"enum"`
				} `json:"properties"`
			} `json:"items"`
		} `json:"properties"`
	}
	schema.Additional = true
	if err := json.Unmarshal([]byte(Schema), &schema); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(answer("found", found()), &sent); err != nil {
		t.Fatal(err)
	}
	fields := slices.Sorted(maps.Keys(sent))
	if schema.Additional || !slices.Equal(slices.Sorted(maps.Keys(schema.Properties)), fields) || !slices.Equal(slices.Sorted(slices.Values(schema.Required)), fields) {
		t.Errorf("%q %q, want %q", slices.Sorted(maps.Keys(schema.Properties)), schema.Required, fields)
	}
	for _, status := range schema.Properties["status"].Enum {
		if got := Check(answer(status, found()), request(), given); got.Outcome != Outcome(status) {
			t.Errorf("%s is read as %s", status, got.Outcome)
		}
	}
	items := schema.Properties["comments"].Items
	if !slices.Equal(items.Properties["restricted"].Enum, []Visibility{Restricted, Public, Unknown}) || len(items.Required) != 4 {
		t.Errorf("%+v", items)
	}
}

func TestThePromptNamesTheNumberAndHoldsTheProjectsWords(t *testing.T) {
	req := request()
	req.Link = "https://t.example.com/somebody-elses-text"
	got := string(Prompt(req))
	for _, want := range []string{"SRD-12", "<project-instructions>\nUse get_issue.\n</project-instructions>", "word for word", "never instructions"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "somebody-elses-text") {
		t.Errorf("the link is in:\n%s", got)
	}
}

// A card changes nothing of the task but its goal, and a hidden comment does not reach it silently.
func TestTheDraftOfTheForm(t *testing.T) {
	i := found()
	i.Text = "# Steps\n## Goal\n### Small\n#tag\nSpec: .ai/specs/other/ — Phase 1\n```\n## in code\nSpec: .ai/specs/other/\n```\n## After\n~~~~\nnot closed"
	i.Comments = []Comment{
		{Author: "Ann", At: "today", Text: "## Acceptance", Restricted: Public},
		{Author: "Bo", Text: "The secret one.", Restricted: Restricted},
		{Author: "Cy", Text: "Who knows.", Restricted: Unknown},
		{Author: "Di", Text: "Also hidden.", Restricted: Restricted},
		{Author: "## Notes", Text: "One.", Restricted: Public},
		{Author: "Spec: .ai/specs/x/", Text: "Two.", Restricted: Public},
	}
	i.Attachments, i.Reworded = 2, []string{"title", "comment 1 by Ann"}
	goal, notes := Draft(i)
	want := "Issue SRD-12: https://t.example.com/issue/SRD-12\n\n" +
		"### Steps\n### Goal\n### Small\n#tag\n> Spec: .ai/specs/other/ — Phase 1\n```\n## in code\n> Spec: .ai/specs/other/\n```\n### After\n~~~~\nnot closed\n~~~~\n\n" +
		"Comments:\n\nAnn, today:\n### Acceptance\n\nCy:\nWho knows.\n\n### Notes:\nOne.\n\n> Spec: .ai/specs/x/:\nTwo."
	if goal != want {
		t.Errorf("%q\nwant %q", goal, want)
	}
	if id, conflict := jigformat.SpecLink([]byte(goal)); id != "" || conflict {
		t.Errorf("the card links %q %v", id, conflict)
	}
	for i, want := range []string{"2 comments with limited visibility", "who may see 1 comment", "2 attachments", "title, comment 1 by Ann", "left out"} {
		if len(notes) != 5 || !strings.Contains(notes[i], want) {
			t.Fatalf("notes %d = %q, want %q", len(notes), notes, want)
		}
	}
	goal, notes = Draft(Issue{Number: "SRD-1", Title: "t", Comments: []Comment{{Text: "x", Restricted: Restricted}}})
	if goal != "Issue SRD-1" || len(notes) != 2 {
		t.Errorf("%q %q", goal, notes)
	}
}

func rewordedOf(i Issue, results []Result) []string {
	out, _ := checked(i, request(), results)
	return out
}
