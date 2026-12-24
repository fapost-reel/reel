package tracker

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
)

var readAt = time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)

// whole is what a tracker answers when every part of found() stands in it word for word.
func whole(i Issue) []Result {
	b := []string{i.Title, i.Text, i.ChangedAt}
	for _, c := range i.Comments {
		b = append(b, c.Text)
	}
	out := make([]Result, len(b))
	for n, text := range b {
		out[n] = Result{Named: true, Text: text}
	}
	return out
}

// read is the card of an issue as Check takes it from the results.
func read(t *testing.T, i Issue, results []Result) Card {
	t.Helper()
	got := Check(answer("found", i), request(), results)
	if got.Outcome != Found {
		t.Fatalf("%+v", got)
	}
	return CardOf(got.Issue, readAt)
}

func taken(t *testing.T, change ...func(*Issue)) Card {
	t.Helper()
	i := found()
	for _, with := range change {
		with(&i)
	}
	return read(t, i, whole(i))
}

func TestSameIsSaidOnlyOfWhatWasChecked(t *testing.T) {
	// The agent's copy of what the tracker answered.
	of := func(change func(*Issue), said ...string) Card {
		i := found()
		change(&i)
		var results []Result
		for _, text := range said {
			results = append(results, Result{Named: true, Text: text})
		}
		return read(t, i, results)
	}
	nothing := func(*Issue) {}
	const (
		first    = `{"summary":"Fix the login","description":"The form loses the name.\n\nIt did not before.","created":"2026-01-02","updated":"2026-01-02"}`
		moved    = `{"summary":"Fix the login","description":"The form loses the name.\n\nIt did not before.","created":"2026-01-02","updated":"2026-01-20"}`
		comments = `[{"text":"Seen on the phone too."}]`
	)
	then := of(nothing, first, comments)
	// The order of the calls is no difference, nor are blanks in the copy.
	for name, now := range map[string]Card{
		"the same": of(nothing, first, comments), "in another order": of(nothing, comments, first),
		"other blanks": of(func(i *Issue) { i.Text = "The form loses   the name.\nIt did not before." }, first, comments),
	} {
		if got := Compare(then, now); got.State != "same" || len(got.Changes) != 0 || len(got.Unsure) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	later := `[{"text":"Seen on the phone too."},{"text":"Do not do it."}]`
	for name, c := range map[string]struct {
		now         Card
		state, said string
	}{
		// Whatever time the agent gives: it may be that of the creation.
		"a time that moved":        {of(nothing, moved, comments), "unsure", "whole answer"},
		"a comment left out":       {of(nothing, first, later), "unsure", "whole answer"},
		"a cut in a plain text":    {of(nothing, "# Fix the login\nThe form loses the name.\n\nIt did not before. But only for admins.", comments), "unsure", "whole answer"},
		"a title reworded":         {of(nothing, strings.Replace(first, "Fix the login", "Fix the sign-in", 1), comments), "unsure", "Title"},
		"a title cut short":        {of(nothing, strings.Replace(first, "Fix the login", "Fix the login for good", 1), comments), "unsure", "Title"},
		"a description cut":        {of(nothing, strings.Replace(first, "not before.", "not before. More.", 1), comments), "unsure", "Description"},
		"a comment reworded":       {of(nothing, first, "Else."), "unsure", "Comment by Ann, 2026-01-02 10:00"},
		"more attachments":         {of(func(i *Issue) { i.Attachments = 2 }, first, comments), "unsure", "attachments"},
		"a comment not copied":     {of(func(i *Issue) { i.Comments = nil }, moved, comments), "unsure", "left it out"},
		"a description not copied": {of(func(i *Issue) { i.Text = "" }, moved, comments), "unsure", "left it out"},
		"a description half":       {of(func(i *Issue) { i.Text = "It did not before." }, moved, comments), "unsure", "left it out"},
		"a new one of old answers": {of(func(i *Issue) { i.Comments[0].Text = "Seen on" }, first, comments, "Seen on"), "unsure", ""},
		"an edited description":    {of(func(i *Issue) { i.Text = "Else." }, strings.Replace(moved, `The form loses the name.\n\nIt did not before.`, "Else.", 1), comments), "changed", ""},
	} {
		got := Compare(then, c.now)
		if got.State != c.state || c.said != "" && !slices.ContainsFunc(got.Unsure, func(s string) bool { return strings.Contains(s, c.said) }) {
			t.Errorf("%s: %+v", name, got)
		}
		if c.state == "unsure" && len(got.Changes) > 0 {
			t.Errorf("%s: told as a change: %+v", name, got)
		}
	}
	// The tracker answered the same, so what differs is the copy.
	// A call that does not name the issue, such as one by an inner id, counts as any other.
	inner := func(said string) Card {
		i := found()
		i.Comments = nil
		return read(t, i, []Result{{Named: true, Text: first}, {Text: said}})
	}
	if got := Compare(inner("[]"), inner(`[{"text":"Do not do it."}]`)); got.State != "unsure" {
		t.Errorf("%+v", got)
	}
	// Two comments of the same words may be two answers of the same text.
	if got := Compare(of(nothing, first, "Ann: +1"), of(nothing, first, "Ann: +1", "Ann: +1")); got.State == "same" {
		t.Errorf("%+v", got)
	}
	empty := of(func(i *Issue) { i.Comments = nil }, first, comments)
	if got := Compare(empty, then); got.State != "unsure" || len(got.Changes) != 0 || !strings.Contains(got.Unsure[0], "answered the same") {
		t.Errorf("%+v", got)
	}
	// Two cards that do not know what the tracker answered are not the same.
	blind := then
	blind.Answers = ""
	if got := Compare(blind, blind); got.State != "unsure" {
		t.Errorf("%+v", got)
	}
	// Nor is a change told alone when a call failed: the comment may stand there still.
	missing := empty
	missing.Answers = ""
	if got := Compare(then, missing); len(got.Changes) == 1 && !slices.ContainsFunc(got.Unsure, func(s string) bool { return strings.Contains(s, "all the tracker answered") }) {
		t.Errorf("%+v", got)
	}
	missing.leaves = nil
	if got := Compare(then, missing); len(got.Changes) != 1 || !slices.ContainsFunc(got.Unsure, func(s string) bool { return strings.Contains(s, "all the tracker answered") }) {
		t.Errorf("%+v", got)
	}
}

// What the tracker still says is not told as gone, also of a plain text; and what is truly another is
// told, though the old words stand somewhere else.
func TestACopyThatIsShortIsNoChange(t *testing.T) {
	note := func(author, text string) Comment {
		return Comment{Author: author, At: author + "'s time", Text: text, Restricted: Public}
	}
	of := func(said, text string, comments ...Comment) Card {
		i := found()
		i.Text, i.Comments = text, comments
		return read(t, i, []Result{{Named: true, Text: said}})
	}
	plain := func(status, text string) string {
		return "# Fix the login\nStatus: " + status + "\n" + text
	}
	const body = "The form loses the name. It did not before."
	then := of(plain("open", body+"\nAnn: Seen."), body, note("Ann", "Seen."))
	inJSON := func(text string) string { return `{"summary":"Fix the login",` + text + `}` }
	votes := of(inJSON(`"description":"Body.","comments":["+1","+1"]`), "Body.", note("Ann", "+1"), note("Bob", "+1"))
	for name, c := range map[string]struct {
		then, now Card
		changes   int
	}{
		"a comment not copied":           {then, of(plain("done", body+"\nAnn: Seen."), body), 0},
		"half of the description":        {then, of(plain("done", body+"\nAnn: Seen."), "It did not before.", note("Ann", "Seen.")), 0},
		"a comment that went":            {then, of(plain("done", body), body), 1},
		"a description that went on":     {then, of(plain("done", body+" On the phone.\nAnn: Seen."), body+" On the phone.", note("Ann", "Seen.")), 1},
		"a vote changed, another stays":  {votes, of(inJSON(`"description":"Body.","comments":["No, wait.","+1"]`), "Body.", note("Ann", "No, wait."), note("Bob", "+1")), 1},
		"a vote withdrawn":               {votes, of(inJSON(`"description":"Body.","comments":["+1"]`), "Body.", note("Bob", "+1")), 1},
		"a vote not copied":              {votes, of(inJSON(`"n":2,"description":"Body.","comments":["+1","+1"]`), "Body.", note("Bob", "+1")), 0},
		"a vote withdrawn among numbers": {votes, of(inJSON(`"n":2,"open":true,"description":"Body.","comments":["+1"]`), "Body.", note("Bob", "+1")), 1},
		"an old text kept in a history":  {votes, of(inJSON(`"description":"Other.","was":"Body.","comments":["+1","+1"]`), "Other.", note("Ann", "+1"), note("Bob", "+1")), 1},
		"a comment removed and quoted":   {then, of(plain("done", body+"\nBob: Ann wrote: Seen."), body, note("Bob", "Ann wrote: Seen.")), 2},
	} {
		got := Compare(c.then, c.now)
		if len(got.Changes) != c.changes || c.changes == 0 && (got.State != "unsure" || !slices.ContainsFunc(got.Unsure, func(s string) bool { return strings.Contains(s, "left it out") })) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Of a hidden comment the digest alone tells.
	hidden := note("Ann", "For the team.")
	hidden.Restricted = Restricted
	was := of(inJSON(`"description":"Body.","comments":["For the team."]`), "Body.", hidden)
	if got := Compare(was, of(inJSON(`"n":2,"description":"Body.","comments":["For the team."]`), "Body.")); got.State != "unsure" {
		t.Errorf("%+v", got)
	}
	if got := Compare(was, of(inJSON(`"description":"Body.","comments":[]`), "Body.")); len(got.Changes) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestWhatChangedInTheComments(t *testing.T) {
	note := func(author, at, text string) Comment {
		return Comment{Author: author, At: at, Text: text, Restricted: Public}
	}
	of := func(at string, comments ...Comment) Card {
		return taken(t, func(i *Issue) { i.Comments, i.ChangedAt = comments, at })
	}
	got := Compare(
		of("1", note("Ann", "10:00", "First."), note("Bob", "11:00", "+1"), note("Bob", "11:00", "+1"), note("Ann", "12:00", "Gone."), note("Cid", "", "Old.")),
		of("2", note("Ann", "10:00", "First, edited."), note("Bob", "11:00", "+1"), note("Bob", "11:00", "+1"), note("Cid", "13:00", "Old."), note("Dee", "14:00", "New.")),
	)
	want := []Change{
		{What: "Comment by Ann, 10:00", Kind: "edited", Then: "First.", Now: "First, edited."},
		{What: "Comment by Ann, 12:00", Kind: "removed", Then: "Gone."},
		{What: "Comment by Dee, 14:00", Kind: "new", Now: "New."},
	}
	if got.State != "changed" || !slices.Equal(got.Changes, want) || len(got.Unsure) != 0 {
		t.Errorf("%+v", got)
	}
	// Two equal comments of one author pair two to two, and one that went is told.
	if got := Compare(of("1", note("Bob", "", "+1"), note("Bob", "", "+1")), of("2", note("Bob", "", "+1"))); len(got.Changes) != 1 || got.Changes[0].Kind != "removed" || got.Changes[0].What != "Comment by Bob" {
		t.Errorf("%+v", got)
	}
	// A time written another way is the same comment; the same words of another author are not.
	if got := Compare(of("1", note("Ann", "10:00", "Same.")), of("1", note("Ann", "2 January", "Same."))); got.State != "same" {
		t.Errorf("%+v", got)
	}
	if got := Compare(of("1", note("Ann", "10:00", "Same.")), of("1", note("Ann B.", "10:00", "Same."))); got.State != "same" {
		t.Errorf("%+v", got)
	}
	got = Compare(of("1", note("", "", "Same.")), of("2", note("Bob", "", "Same.")))
	if len(got.Changes) != 2 || got.Changes[0].What != "Comment by somebody" {
		t.Errorf("%+v", got)
	}
	// One that is cut short and has no time is not told as removed.
	i := found()
	i.Comments = []Comment{note("Ann", "", "Seen on the")}
	cut := read(t, i, append(whole(i), Result{Named: true, Text: `{"c":"Seen on the phone too."}`}))
	if got := Compare(of("2026-01-02", note("Ann", "", "Seen on the phone too.")), cut); got.State != "unsure" || len(got.Changes) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAHiddenCommentKeepsNoText(t *testing.T) {
	hidden := func(text string) func(*Issue) {
		return func(i *Issue) {
			i.Comments = []Comment{{Author: "Ann", At: "10:00", Text: text, Restricted: Restricted}}
		}
	}
	then := taken(t, hidden("A secret of the team."))
	if b := string(then.Encode()); strings.Contains(b, "secret of the team") || !then.Comments[0].Hidden || then.Comments[0].Digest == "" {
		t.Errorf("%s", b)
	}
	if got := Compare(then, taken(t, hidden("A   secret of the team."))); len(got.Changes) != 0 {
		t.Errorf("%+v", got)
	}
	got := Compare(then, taken(t, hidden("Another secret."), func(i *Issue) { i.ChangedAt = "2026-01-05" }))
	if len(got.Changes) != 1 || got.Changes[0] != (Change{What: "Comment by Ann, 10:00", Kind: "edited", Hidden: true}) {
		t.Errorf("%+v", got)
	}
	// Also when it was open to all when the task was created.
	open := taken(t, func(i *Issue) {
		i.Comments = []Comment{{Author: "Ann", At: "10:00", Text: "Open then.", Restricted: Public}}
	})
	if got := Compare(open, then); len(got.Changes) != 1 || got.Changes[0].Then != "" || got.Changes[0].Now != "" || !got.Changes[0].Hidden {
		t.Errorf("%+v", got)
	}
}

func TestOnlyACardIsACard(t *testing.T) {
	good := taken(t).Encode()
	if c, err := ParseCard(good); err != nil || c.Number != "SRD-12" || !c.ReadAt.Equal(readAt) {
		t.Fatalf("%+v %v", c, err)
	}
	for name, text := range map[string]string{
		"nothing":       "",
		"no JSON":       "# A task\n\nsecret words",
		"a list":        "[]",
		"null":          "null",
		"another thing": `{"questions":[]}`,
		"no number":     strings.Replace(string(good), "SRD-12", "", 1),
		"no title":      strings.Replace(string(good), "Fix the login", "", 1),
		"no time":       strings.Replace(string(good), readAt.Format(time.RFC3339), "0001-01-01T00:00:00Z", 1),
		"another form":  strings.Replace(string(good), `"schema_version":1`, `"schema_version":2`, 1),
		"a field more":  strings.Replace(string(good), `{`, `{"extra":1,`, 1),
		"two":           string(good) + "{}",
	} {
		_, err := ParseCard([]byte(text))
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if artifacts.IsDigest(string(good)) {
		t.Error("a card is no digest")
	}
}

func TestACardKeepsItsDoubts(t *testing.T) {
	i := found()
	c := read(t, i, []Result{{Named: true, Text: "Nothing of it."}})
	back, err := ParseCard(c.Encode())
	if err != nil || back.Title.Doubt == "" || back.Description.Doubt == "" || back.Comments[0].Doubt == "" {
		t.Errorf("%+v %v", back, err)
	}
	if got := Compare(back, back); got.State != "unsure" || len(got.Changes) != 0 || len(got.Unsure) == 0 {
		t.Errorf("%+v", got)
	}
}
