package knowledge_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// edited are the documents a decision changes.
func edited(e knowledge.Edits) []string {
	var out []string
	for path := range e {
		out = append(out, strings.TrimPrefix(path, dir))
	}
	slices.Sort(out)
	return out
}

func refused(t *testing.T, name string, e knowledge.Edits, err error, message string) {
	t.Helper()
	if !errors.Is(err, knowledge.ErrInvalid) || err.Error() != message || len(e) != 0 {
		t.Errorf("%s: %q edited %q, want %q", name, err, edited(e), message)
	}
}

func proposal(id, kind string, more ...string) string {
	return "id: " + id + "\ntype: " + kind + "\nstatus: proposed\n" + strings.Join(slices.Concat(more, []string{""}), "\n")
}

func TestAcceptPutsProposalsInForce(t *testing.T) {
	b := base(project(files{
		"a.md": proposal("a", "feature"), "d.md": proposal("d", "adr"), "on.md": feature("on"),
		"bare.md": "id: bare\ntype: feature\n",
		"s.md":    proposal("s", "convention", "source: docs/x.md"),
	}, files{"docs/x.md": "line one\n"}))
	got, err := knowledge.Accept(b, "a", "d", "s", "a")
	if err != nil || !slices.Equal(edited(got), []string{"a.md", "d.md", "s.md"}) {
		t.Fatalf("%q, %v", edited(got), err)
	}
	for path, want := range map[string]string{
		"a.md": "---\nid: a\ntype: feature\nstatus: active\n---\nbody of a.md\n",
		"d.md": "---\nid: d\ntype: adr\nstatus: accepted\n---\nbody of d.md\n",
		"s.md": "---\nid: s\ntype: convention\nstatus: active\nsource: docs/x.md\nsource_hash: " + blob("line one\n") + "\n---\nbody of s.md\n",
	} {
		if string(got[dir+path]) != want {
			t.Errorf("%s: %q", path, got[dir+path])
		}
	}
	for name, c := range map[string]struct {
		ids     []string
		message string
	}{
		"in force":       {[]string{"a", "on"}, "knowledge: not a proposed document: on (status: active)"},
		"no status":      {[]string{"a", "bare"}, "knowledge: not a proposed document: bare (status: none)"},
		"an unknown one": {[]string{"a", "nope"}, "knowledge: no document with id: nope"},
		"no id":          {nil, "usage: jig knowledge accept <id>..."},
	} {
		got, err := knowledge.Accept(b, c.ids...)
		refused(t, name, got, err, c.message)
	}
}

func TestAStubNeedsATrackedSourceToBeAccepted(t *testing.T) {
	b := base(project(files{
		"n.md": proposal("n", "feature"), "gone.md": proposal("gone", "convention", "source: docs/gone.md"),
		"case.md": proposal("case", "convention", "source: docs/X.md"), "dots.md": proposal("dots", "convention", "source: docs/../docs/x.md"),
		"link.md": proposal("link", "convention", "source: docs/link.md"),
	}, files{"docs/x.md": "x\n"}), "docs/link.md")
	for id, src := range map[string]string{"gone": "docs/gone.md", "case": "docs/X.md", "dots": "docs/../docs/x.md", "link": "docs/link.md"} {
		got, err := knowledge.Accept(b, "n", id)
		refused(t, id, got, err, "knowledge accept: "+id+" links "+src+", which is missing, invalid or not tracked by git with this exact case; fix the link or reject it")
	}
}

func TestRejectRetiresAProposalOrDropsAStaleLink(t *testing.T) {
	b := base(project(files{
		"a.md": proposal("a", "feature"), "on.md": feature("on"), "adr.md": "id: adr\ntype: adr\nstatus: accepted\n",
		"pack.md": proposal("pack", "domain"),
		"new.md":  proposal("new", "convention", "source: docs/x.md"),
		"ok.md":   feature("ok", "source: docs/x.md", "source_hash: "+blob("x\n")),
		"chg.md":  feature("chg", "source: docs/x.md", "source_hash: 0000"),
		"unr.md":  feature("unr", "source: docs/x.md"),
		"gone.md": feature("gone", "source: docs/gone.md", "source_hash: 0000"),
	}, files{"docs/x.md": "x\n"}))
	got, warnings, err := knowledge.Reject(b, "a", "a", "new", "chg", "unr", "gone")
	if err != nil || !slices.Equal(edited(got), []string{"a.md", "chg.md", "gone.md", "new.md", "unr.md"}) || warnings != nil {
		t.Fatalf("%q, %q, %v", edited(got), warnings, err)
	}
	if !strings.Contains(string(got[dir+"chg.md"]), "\nstatus: rejected\n") {
		t.Errorf("%q", got[dir+"chg.md"])
	}
	_, warnings, err = knowledge.Reject(b, "pack")
	pack := "a rejected domain pack keeps its domain's only slot; to revise a draft instead, edit it while it is still proposed"
	if err != nil || !slices.Equal(warnings, []string{pack}) {
		t.Errorf("%q, %v", warnings, err)
	}
	for name, c := range map[string]struct {
		ids     []string
		message string
	}{
		"in force":        {[]string{"a", "on"}, "knowledge: not a proposed document: on (status: active)"},
		"an accepted adr": {[]string{"adr"}, "knowledge: not a proposed document: adr (status: accepted)"},
		"a sound link":    {[]string{"a", "chg", "ok"}, "knowledge: not a proposed document, nor a linked source that needs a decision: ok (status: active, source: ok)"},
		"an unknown one":  {[]string{"a", "nope"}, "knowledge: no document with id: nope"},
		"no id":           {nil, "usage: jig knowledge reject <id>..."},
	} {
		got, _, err := knowledge.Reject(b, c.ids...)
		refused(t, name, got, err, c.message)
	}
}

func TestSupersedeRetiresOneForAnother(t *testing.T) {
	b := base(project(files{
		"old.md": feature("old"), "new.md": feature("new"), "third.md": feature("third"),
		"done.md": "id: done\ntype: feature\nstatus: superseded\n", "takes.md": feature("takes", "supersedes: done"),
		"cycle.md": feature("cycle", "supersedes: new"), "draft.md": proposal("draft", "feature"),
		"adr.md": "id: adr\ntype: adr\nstatus: accepted\n", "list.md": feature("list", "supersedes:", "  - x"),
	}))
	got, err := knowledge.Supersede(b, "old", "new")
	if err != nil || !slices.Equal(edited(got), []string{"new.md", "old.md"}) {
		t.Fatalf("%q, %v", edited(got), err)
	}
	if string(got[dir+"old.md"]) != "---\nid: old\ntype: feature\nstatus: superseded\n---\nbody of old.md\n" ||
		string(got[dir+"new.md"]) != "---\nid: new\ntype: feature\nstatus: active\nsupersedes: old\n---\nbody of new.md\n" {
		t.Errorf("%q\n%q", got[dir+"old.md"], got[dir+"new.md"])
	}
	for name, c := range map[string]struct{ old, new, message string }{
		"itself":             {"old", "old", "knowledge supersede: a document cannot supersede itself: old"},
		"nothing":            {"", "new", "usage: jig knowledge supersede <old-id> --by <new-id>"},
		"an unknown old one": {"nope", "new", "knowledge: no document with id: nope"},
		"an unknown new one": {"old", "nope", "knowledge: no document with id: nope"},
		"another type":       {"old", "adr", "knowledge supersede: old is type feature but adr is type adr; a document is replaced by one of its own type"},
		"a draft":            {"draft", "new", "knowledge supersede: draft is proposed; only an active or accepted document is superseded"},
		"by a draft":         {"old", "draft", "knowledge supersede: draft is proposed; the replacing document must be active or accepted (accept it first)"},
		"a superseded one":   {"done", "new", "knowledge supersede: done is already superseded"},
		"a second one":       {"third", "takes", "knowledge supersede: takes already supersedes done; one document replaces one"},
		"a cycle":            {"cycle", "new", "knowledge supersede: cycle already supersedes new; that would be a cycle"},
		// The second document cannot be written, so the first is not either.
		"a list in the way": {"old", "list", "knowledge supersede: could not write: list"},
	} {
		got, err := knowledge.Supersede(b, c.old, c.new)
		refused(t, name, got, err, c.message)
	}
}

func TestReviewedStampsTheDayAndTheSource(t *testing.T) {
	b := base(project(files{
		"a.md": feature("a"),
		"s.md": feature("s", "source: docs/x.md", "source_hash: 0000"),
		"g.md": feature("g", "source: docs/gone.md"),
	}, files{"docs/x.md": "one\n"}))
	got, err := knowledge.Reviewed(b, "2026-01-02", "a", "s", "a")
	if err != nil || !slices.Equal(edited(got), []string{"a.md", "s.md"}) {
		t.Fatalf("%q, %v", edited(got), err)
	}
	want := "---\nid: s\ntype: feature\nstatus: active\nsource: docs/x.md\nsource_hash: " + blob("one\n") + "\nreviewed_at: 2026-01-02\n---\nbody of s.md\n"
	if string(got[dir+"s.md"]) != want {
		t.Errorf("%q", got[dir+"s.md"])
	}
	today, err := knowledge.Reviewed(b, "", "a")
	if err != nil || !strings.Contains(string(today[dir+"a.md"]), "\nreviewed_at: 2") {
		t.Errorf("%q, %v", today[dir+"a.md"], err)
	}
	for name, c := range map[string]struct {
		date    string
		ids     []string
		message string
	}{
		"a bad date":     {"Jan", []string{"a"}, "knowledge reviewed: invalid date 'Jan' (expected YYYY-MM-DD)"},
		"a gone source":  {"2026-01-02", []string{"a", "g"}, "knowledge reviewed: g links docs/gone.md, which is missing; fix the link or reject it"},
		"an unknown one": {"2026-01-02", []string{"nope"}, "knowledge: no document with id: nope"},
		"no id":          {"", nil, "usage: jig knowledge reviewed <id>... [--date YYYY-MM-DD]"},
	} {
		got, err := knowledge.Reviewed(b, c.date, c.ids...)
		refused(t, name, got, err, c.message)
	}
	_, err = knowledge.Accept(base(project(files{"adr-x-a.md": proposal("feature-a", "feature")})), "a")
	if err == nil || err.Error() != "knowledge: no document with id: a (ids carry their type; did you mean: feature-a?)" {
		t.Errorf("%v", err)
	}
}

func TestAWriteKeepsWhatItDoesNotChange(t *testing.T) {
	// Bytes that are not UTF-8, CRLF and a comment on the line.
	content := "---\r\nid: a\r\ntype: feature\r\nstatus: proposed # why\r\nsummary: a\xffb\r\n---\r\nbody\r\n"
	got, err := knowledge.Accept(base(project(nil, files{dir + "a.md": content})), "a")
	want := strings.Replace(content, "proposed", "active", 1)
	if err != nil || string(got[dir+"a.md"]) != want {
		t.Errorf("%q, %v", got[dir+"a.md"], err)
	}
}

func TestProposalsAndSourcesAreListed(t *testing.T) {
	if got := knowledge.Proposed(base(project(nil))); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	b := base(project(files{
		"features/a.md": "id: feature-a\ntype: feature\nstatus: proposed\nsummary: Does a thing.\n",
		"features/b.md": feature("feature-b"), "features/c.md": "id: c\nstatus: rejected\n",
		"sources/s.md":  "id: convention-s\ntype: convention\nstatus: proposed\nsource: docs/x.md\n",
		"sources/ok.md": feature("ok", "source: docs/x.md", "source_hash: "+blob("x\n")),
		"sources/no.md": feature("no", "source: docs/x.md"),
		"sources/ch.md": feature("ch", "source: docs/x.md", "source_hash: 00"),
		"sources/go.md": feature("go", "source: docs/gone.md"),
		"sources/un.md": "id: un\nsource: docs/x.md\n",
	}, files{"docs/x.md": "x\n"}))
	want := []knowledge.Proposal{
		{ID: "feature-a", Type: "feature", Path: dir + "features/a.md", Summary: "Does a thing."},
		{ID: "convention-s", Type: "convention", Path: dir + "sources/s.md", Source: "docs/x.md"},
	}
	if got := knowledge.Proposed(b); !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	var states []string
	for _, s := range knowledge.SourceStates(b) {
		states = append(states, fmt.Sprintf("%s %s %s %d", s.State, strings.TrimPrefix(s.Doc, dir), s.Source, s.Size))
	}
	wantStates := []string{
		"changed sources/ch.md docs/x.md 2", "missing sources/go.md docs/gone.md 0", "unrecorded sources/no.md docs/x.md 2",
		"ok sources/ok.md docs/x.md 2", "proposed sources/s.md docs/x.md 2", "unknown sources/un.md docs/x.md 2",
	}
	if !slices.Equal(states, wantStates) {
		t.Errorf("%q", states)
	}
}

// shown is a decision on a document as it stands in b.
func shown(b knowledge.Base, verdict knowledge.Verdict, id, path string) knowledge.Decision {
	return knowledge.Decision{Verdict: verdict, ID: id, Path: dir + path, Shown: knowledge.Shown(b, dir+path)}
}

// A set is judged whole: one refusal and nothing of it is written.
func TestASetIsJudgedWhole(t *testing.T) {
	b := base(project(files{
		"a.md": proposal("a", "feature"), "r.md": proposal("r", "feature"), "on.md": feature("on"),
		"ok.md":    feature("ok", "source: docs/x.md", "source_hash: "+blob("x\n")),
		"stale.md": feature("stale", "source: docs/y.md", "source_hash: 0000000000000000000000000000000000000000"),
		"new.md":   feature("new", "source: docs/z.md"),
	}, files{"docs/x.md": "x\n", "docs/y.md": "y\n", "docs/z.md": "z\n"}))
	got, err := knowledge.Decide(b, today, shown(b, knowledge.Accepted, "a", "a.md"), shown(b, knowledge.Rejected, "r", "r.md"),
		shown(b, knowledge.Looked, "stale", "stale.md"), shown(b, knowledge.Looked, "new", "new.md"))
	if err != nil || !slices.Equal(edited(got), []string{"a.md", "new.md", "r.md", "stale.md"}) {
		t.Fatalf("%q, %v", edited(got), err)
	}
	for path, want := range map[string]string{"a.md": "status: active", "r.md": "status: rejected", "stale.md": "source_hash: " + blob("y\n"), "new.md": "reviewed_at: " + today} {
		if !strings.Contains(string(got[dir+path]), want) {
			t.Errorf("%s: %q", path, got[dir+path])
		}
	}
	one := shown(b, knowledge.Accepted, "a", "a.md")
	for name, c := range map[string]struct {
		decisions []knowledge.Decision
		message   string
	}{
		"nothing": {nil, "usage: jig knowledge decide: give at least one decision"},
		"twice":   {[]knowledge.Decision{one, shown(b, knowledge.Rejected, "a", "a.md")}, "knowledge decide: a is given twice; decide each document once"},
		"another file": {[]knowledge.Decision{shown(b, knowledge.Accepted, "a", "r.md")},
			"knowledge decide: a is " + dir + "a.md now and no longer " + dir + "r.md"},
		"one refused":    {[]knowledge.Decision{one, shown(b, knowledge.Accepted, "on", "on.md")}, "knowledge: not a proposed document: on (status: active)"},
		"no link":        {[]knowledge.Decision{one, shown(b, knowledge.Looked, "on", "on.md")}, "knowledge decide: on is no linked document in force whose file waits for a look"},
		"a current link": {[]knowledge.Decision{shown(b, knowledge.Looked, "ok", "ok.md")}, "knowledge decide: ok is no linked document in force whose file waits for a look"},
		"a proposal":     {[]knowledge.Decision{shown(b, knowledge.Looked, "r", "r.md")}, "knowledge decide: r is no linked document in force whose file waits for a look"},
		"no verdict":     {[]knowledge.Decision{{ID: "a", Path: dir + "a.md"}}, "knowledge decide: a has no verdict"},
		"an unknown one": {[]knowledge.Decision{one, {Verdict: knowledge.Accepted, ID: "nope"}}, "knowledge: no document with id: nope"},
	} {
		got, err := knowledge.Decide(b, today, c.decisions...)
		refused(t, name, got, err, c.message)
	}
}

// A link that the stages follow and the line reader does not see is not approved: nobody would have
// recorded its text, and a page would not show it.
func TestALinkReadInTwoWaysIsNotApproved(t *testing.T) {
	b := base(project(files{"a.md": proposal("a", "feature", "source : docs/x.md"),
		"s.md": feature("s", "source: docs/y.md", "source_hash: 0000000000000000000000000000000000000000")}, files{"docs/x.md": "x\n", "docs/y.md": "y\n"}))
	b.YAML = func(block []byte) knowledge.YAML {
		out := knowledge.YAML{Scalars: map[string]string{}}
		for line := range strings.SplitSeq(string(block), "\n") {
			key, value, _ := strings.Cut(line, ":")
			out.Scalars[strings.TrimSpace(key)] = strings.ReplaceAll(strings.TrimSpace(value), "docs/y.md", "docs/x.md")
		}
		return out
	}
	const words = " names the file it links in a way that is read differently by Jig and by a stage; write it as \"source: docs/x.md\" first"
	for _, d := range []knowledge.Decision{shown(b, knowledge.Accepted, "a", "a.md"), shown(b, knowledge.Looked, "s", "s.md")} {
		got, err := knowledge.Decide(b, today, d)
		refused(t, d.ID, got, err, "knowledge decide: "+d.ID+words)
	}
	if _, err := knowledge.Decide(b, today, shown(b, knowledge.Rejected, "a", "a.md")); err != nil {
		t.Error(err)
	}
}

// What a person was shown is the document and the file it links, and either one changes its name.
func TestShownNamesTheDocumentAndItsFile(t *testing.T) {
	all := project(files{"s.md": proposal("s", "convention", "source: docs/x.md")}, files{"docs/x.md": "x\n", "docs/other.md": "o\n"})
	was := knowledge.Shown(base(all), dir+"s.md")
	if was == "" || was != knowledge.Shown(base(with(all, files{"docs/other.md": "p\n"})), dir+"s.md") {
		t.Fatalf("%q", was)
	}
	for name, changes := range map[string]files{
		"its text": {dir + "s.md": all[dir+"s.md"] + "more\n"},
		"its file": {"docs/x.md": "y\n"},
	} {
		if knowledge.Shown(base(with(all, changes)), dir+"s.md") == was {
			t.Errorf("%s changed unseen", name)
		}
	}
	if got := knowledge.Shown(base(all), dir+"gone.md"); got != "" {
		t.Errorf("a document that is not there: %q", got)
	}
}

// Only what the set breaks in documents in force refuses it, and what comes into force is whole.
func TestOnlyWhatTheSetBreaksRefusesIt(t *testing.T) {
	doc := func(id, status string, more ...string) string {
		return page(strings.Join(append([]string{"id: " + id, "type: feature", "status: " + status, "summary: S.", "domains: [x]"}, more...), "\n") + "\n")
	}
	broken := func(all files, decide ...knowledge.Decision) []string {
		b := base(all)
		edits, err := knowledge.Decide(b, today, decide...)
		if err != nil {
			t.Fatal(err)
		}
		return knowledge.Broken(b, b.With(edits), true)
	}
	of := func(verdict knowledge.Verdict, id string) knowledge.Decision {
		return knowledge.Decision{Verdict: verdict, ID: id, Path: dir + id + ".md"}
	}
	all := project(nil, files{
		dir + "base.md": doc("base", "proposed"), dir + "on.md": doc("on", "proposed", "requires: [base]"),
		// A fault that was there before the set holds nothing back.
		dir + "old.md": page("id: old\ntype: feature\nstatus: active\n"),
		// A document in force that requires a proposal is broken already.
		dir + "waits.md":  doc("waits", "active", "requires: [base]"),
		dir + "needed.md": doc("needed", "active"), dir + "needs.md": doc("needs", "active", "requires: [needed]"),
		dir + "faulty.md": doc("faulty", "proposed") + "[x](gone.md)\n",
	})
	for name, c := range map[string]struct {
		decide []knowledge.Decision
		says   string
	}{
		"two linked proposals": {[]knowledge.Decision{of(knowledge.Accepted, "base"), of(knowledge.Accepted, "on")}, ""},
		// "waits" was broken before: another status of what it lacks breaks nothing more.
		"one a proposal requires":         {[]knowledge.Decision{of(knowledge.Rejected, "base")}, ""},
		"requires what is not accepted":   {[]knowledge.Decision{of(knowledge.Accepted, "on")}, "on.md: requires inactive document: base"},
		"an incomplete one into force":    {[]knowledge.Decision{of(knowledge.Accepted, "faulty")}, "faulty.md: broken link: gone.md"},
		"an incomplete one rejected":      {[]knowledge.Decision{of(knowledge.Rejected, "faulty")}, ""},
		"a rejected one others never use": {[]knowledge.Decision{of(knowledge.Rejected, "on")}, ""},
	} {
		got := strings.Join(broken(all, c.decide...), "\n")
		if c.says == "" && got != "" || c.says != "" && !strings.Contains(got, c.says) {
			t.Errorf("%s: %q, want %q", name, got, c.says)
		}
	}
	// What a document in force requires is not taken away, and the refusal names it.
	b := base(all)
	after := b.With(knowledge.Edits{dir + "needed.md": []byte(doc("needed", "rejected"))})
	if got := strings.Join(knowledge.Broken(b, after, true), "\n"); !strings.Contains(got, "needs.md: requires inactive document: needed") {
		t.Errorf("%q", got)
	}
}
