package knowledge_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

const today = "2026-12-24"

func page(front string) string { return "---\n" + front + "---\nbody\n" }

func rec(id, status string, more ...string) string {
	return page(adr(id, status, append([]string{"date: 2026-12-01"}, more...)...))
}

func ft(id string, more ...string) string {
	return page(feature(id, append([]string{"summary: S.", "domains: [x]"}, more...)...))
}

// with is the files with others written over them; "" removes one.
func with(all, changes files) files {
	out := maps.Clone(all)
	for path, content := range changes {
		if content == "" {
			delete(out, path)
			continue
		}
		out[path] = content
	}
	return out
}

func settle(before, after files, named ...knowledge.Replacement) knowledge.Settled {
	return knowledge.Settle(base(before), base(after), named, today, true)
}

// says reports a refusal that holds the words, and none may send an agent to a command of Jig.
func says(t *testing.T, name string, s knowledge.Settled, words ...string) {
	t.Helper()
	all := strings.Join(s.Refused, "\n")
	for _, want := range words {
		if !strings.Contains(all, want) {
			t.Errorf("%s: refused %q, want %q", name, s.Refused, want)
		}
	}
	if len(words) == 0 && len(s.Refused) > 0 {
		t.Errorf("%s: refused %q", name, s.Refused)
	}
	if len(s.Refused) > 0 && len(s.Edits) > 0 {
		t.Errorf("%s: a refusal with edits %v", name, edited(s.Edits))
	}
	if strings.Contains(all, "jig ") {
		t.Errorf("%s: a command of Jig in %q", name, all)
	}
}

func TestOnlyWhatTheAgentChangedIsStamped(t *testing.T) {
	before := project(nil, files{dir + "a.md": ft("a"), dir + "b.md": ft("b"), dir + "old.md": ft("old")})
	after := with(before, files{dir + "a.md": ft("a") + "more\n", dir + "new.md": ft("new"), dir + "old.md": "", dir + "moved.md": ft("old")})
	got := settle(before, after)
	says(t, "stamped", got)
	if !slices.Equal(edited(got.Edits), []string{"a.md", "moved.md", "new.md"}) || len(got.Reviewed) != 3 {
		t.Fatalf("%v %v", edited(got.Edits), got.Reviewed)
	}
	if want := strings.Replace(ft("a")+"more\n", "---\nbody", "reviewed_at: "+today+"\n---\nbody", 1); string(got.Edits[dir+"a.md"]) != want {
		t.Errorf("%q", got.Edits[dir+"a.md"])
	}
	if got := settle(before, before); len(got.Edits) != 0 || len(got.Refused) != 0 {
		t.Errorf("nothing was changed: %+v", got)
	}
}

func TestOnlyANewFailureRefuses(t *testing.T) {
	broken := page(feature("a", "summary: S.", "domains: [x]")) + "[x](gone.md)\n"
	before := project(nil, files{dir + "a.md": broken})
	// The old fault stays, also on another line and beside a new document.
	got := settle(before, with(before, files{dir + "a.md": strings.Replace(broken, "body", "more\nbody", 1), dir + "b.md": ft("b")}))
	says(t, "old fault", got)
	says(t, "a second of the same", settle(before, with(before, files{dir + "a.md": broken + "[y](gone.md)\n"})), "a.md: broken link: gone.md")
	says(t, "a new one", settle(before, with(before, files{dir + "b.md": page("id: b\ntype: feature\nstatus: odd\n")})), "b.md: missing or invalid status")
	says(t, "a global is gone", settle(before, with(before, files{dir + "RULES.md": ""})), "missing or unreadable mandatory global")
}

func TestRequiredFrontMatterIsTheProjects(t *testing.T) {
	before := project(nil)
	after := with(before, files{dir + "n.md": "# n\n"})
	says(t, "required", settle(before, after), "n.md: missing frontmatter")
	got := knowledge.Settle(base(before), base(after), nil, today, false)
	says(t, "not required", got)
	if len(got.Edits) != 0 {
		t.Errorf("a document without front matter is stamped: %v", edited(got.Edits))
	}
}

func TestAProjectWithoutKnowledgeIsLeftAlone(t *testing.T) {
	got := settle(files{"a.go": "x"}, files{"a.go": "x", dir + "n.md": "# n\n"})
	if len(got.Refused)+len(got.Edits)+len(got.Sources) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestAStatusIsNotTheAgents(t *testing.T) {
	before := project(nil, files{dir + "p.md": page(proposal("p", "feature", "summary: S.", "domains: [x]")), dir + "adr/0001-a.md": rec("one", "accepted")})
	says(t, "accepted by the agent", settle(before, with(before, files{dir + "p.md": ft("p")})), "p.md", `"proposed"`, `"active"`)
	says(t, "retired by hand", settle(before, with(before, files{dir + "adr/0001-a.md": rec("one", "superseded")})), "## Supersedes", "one")
	says(t, "deprecated", settle(before, with(before, files{dir + "adr/0001-a.md": rec("one", "deprecated")})), `"accepted"`)
}

func TestAReplacementIsWrittenByTheProgram(t *testing.T) {
	old, next := dir+"adr/0001-a.md", dir+"adr/0002-b.md"
	before := project(nil, files{old: rec("one", "accepted")})
	for name, c := range map[string]struct {
		after files
		named []knowledge.Replacement
	}{
		"named in the report":   {files{next: rec("two", "accepted")}, []knowledge.Replacement{{Old: "one", New: "two"}}},
		"written in the field":  {files{next: rec("two", "accepted", "supersedes: one")}, nil},
		"both, and by hand":     {files{next: rec("two", "accepted", "supersedes: one"), old: rec("one", "superseded")}, []knowledge.Replacement{{Old: "one", New: "two"}}},
		"named twice as agreed": {files{next: rec("two", "accepted", "supersedes: one")}, []knowledge.Replacement{{Old: "one", New: "two"}, {Old: "one", New: "two"}}},
	} {
		got := settle(before, with(before, c.after), c.named...)
		says(t, name, got)
		all := with(with(before, c.after), stringsOf(got.Edits))
		if !strings.Contains(all[old], "status: superseded\n") || !strings.Contains(all[next], "supersedes: one\n") ||
			!strings.Contains(all[next], "reviewed_at: "+today) || strings.Contains(all[old], "reviewed_at") ||
			!slices.Equal(got.Superseded, []knowledge.Replacement{{Old: "one", New: "two"}}) {
			t.Errorf("%s: %q %q %v", name, all[old], all[next], got.Superseded)
		}
	}

	proposed := page(adr("two", "proposed", "date: 2026-12-01"))
	got := settle(before, with(before, files{next: proposed}), knowledge.Replacement{Old: "one", New: "two"})
	says(t, "a proposal", got)
	if !slices.Equal(got.Proposed, []knowledge.Replacement{{Old: "one", New: "two"}}) || got.Superseded != nil || got.Edits[old] != nil {
		t.Errorf("%v %v %v", got.Proposed, got.Superseded, edited(got.Edits))
	}
	early := settle(before, with(before, files{next: proposed, old: rec("one", "superseded")}), knowledge.Replacement{Old: "one", New: "two"})
	says(t, "retired for a proposal", early, `"accepted"`, "put it back")
	if strings.Contains(strings.Join(early.Refused, "\n"), "## Supersedes") {
		t.Errorf("told to write a line it wrote: %q", early.Refused)
	}
	says(t, "unknown", settle(before, before, knowledge.Replacement{Old: "one", New: "nine"}), "no document with id: nine")
	says(t, "itself", settle(before, before, knowledge.Replacement{Old: "one", New: "one"}), "cannot supersede itself")
	two := with(before, files{dir + "adr/0003-c.md": rec("three", "accepted"), next: rec("two", "accepted", "supersedes: one")})
	says(t, "two for one", settle(with(before, files{dir + "adr/0003-c.md": rec("three", "accepted")}), two,
		knowledge.Replacement{Old: "three", New: "two"}), "already supersedes")
}

func stringsOf(e knowledge.Edits) files {
	out := files{}
	for path, content := range e {
		out[path] = string(content)
	}
	return out
}

func TestTheProgramApprovesNobodysSource(t *testing.T) {
	stub := func(more ...string) string {
		return ft("s", append([]string{"source: docs/x.md"}, more...)...)
	}
	before := project(nil, files{dir + "s.md": stub("source_hash: " + blob("x\n")), "docs/x.md": "x\n", "docs/z.md": "z\n"})
	says(t, "a hash", settle(before, with(before, files{dir + "s.md": stub("source_hash: " + blob("y\n"))})), "source_hash")
	says(t, "a date", settle(before, with(before, files{dir + "s.md": stub("source_hash: "+blob("x\n"), "reviewed_at: "+today)})), "reviewed_at")
	says(t, "another source", settle(before, with(before, files{dir + "s.md": ft("s", "source: docs/z.md", "source_hash: "+blob("x\n"))})), "source")
	says(t, "a new one in force", settle(before, with(before, files{dir + "t.md": ft("t", "source: docs/z.md")})), "t.md", "proposed")

	offered := with(before, files{dir + "t.md": page(proposal("t", "feature", "summary: S.", "domains: [x]", "source: docs/z.md"))})
	got := settle(before, offered)
	says(t, "a new proposal", got)
	if len(got.Edits) != 0 {
		t.Errorf("a stub is stamped: %v", edited(got.Edits))
	}
	body := settle(before, with(before, files{dir + "s.md": stub("source_hash: "+blob("x\n")) + "more\n"}))
	says(t, "a body", body)
	if len(body.Edits) != 0 {
		t.Errorf("a stub is stamped: %v", edited(body.Edits))
	}
}

func TestADocumentThatGuardsIsNotRemoved(t *testing.T) {
	before := project(nil, files{
		dir + "adr/0001-a.md": rec("one", "accepted"), dir + "f.md": ft("f"),
		dir + "s.md": ft("s", "source: docs/x.md"), "docs/x.md": "x\n",
		dir + "p.md": page(proposal("p", "feature", "summary: S.", "domains: [x]")),
	})
	for name, path := range map[string]string{"an accepted decision": dir + "adr/0001-a.md", "a stub": dir + "s.md", "a proposal": dir + "p.md"} {
		says(t, name, settle(before, with(before, files{path: ""})), "removed")
	}
	says(t, "another id", settle(before, with(before, files{dir + "adr/0001-a.md": rec("uno", "accepted")})), "one", "removed")
	says(t, "a feature", settle(before, with(before, files{dir + "f.md": ""})))
}

func TestASourceTheChangeMovedIsNotAFault(t *testing.T) {
	stub := func(source string) string {
		return ft("s", "source: "+source, "source_hash: "+blob("x\n"))
	}
	before := project(nil, files{dir + "s.md": stub("docs/x.md"), "docs/x.md": "x\n"})
	moved := with(before, files{"docs/x.md": "", "docs/y.md": "x\n"})

	got := settle(before, with(moved, files{dir + "s.md": stub("docs/y.md")}))
	says(t, "pointed at the new place", got)
	if len(got.Sources) != 0 {
		t.Errorf("the same text: %v", got.Sources)
	}
	for name, after := range map[string]files{
		"not pointed anew": moved,
		"removed":          with(before, files{"docs/x.md": ""}),
		"changed":          with(before, files{"docs/x.md": "other\n"}),
	} {
		got := settle(before, after)
		says(t, name, got)
		if len(got.Sources) != 1 || !strings.Contains(got.Sources[0], "docs/x.md") || !strings.Contains(got.Sources[0], "s") {
			t.Errorf("%s: %v", name, got.Sources)
		}
	}
	record := with(before, files{dir + "s.md": "", dir + "adr/0001-s.md": page(adr("s", "accepted", "source: docs/x.md", "source_hash: "+blob("x\n")))})
	got = settle(record, with(record, files{"docs/x.md": "other\n"}))
	if len(got.Sources) != 1 || !strings.Contains(got.Sources[0], "(modified)") || !strings.Contains(got.Sources[0], "a decision record") {
		t.Errorf("%v", got.Sources)
	}
}

// Every link a stub had before the stage or has after it is accounted for: a linked file that
// changed, or a link that did, is refused or named for the person, unless an approval still holds.
func TestNoLinkedFileChangesUnsaid(t *testing.T) {
	stub := func(id, source, hash string, more ...string) string {
		return ft(id, append([]string{"source: " + source, "source_hash: " + hash}, more...)...)
	}
	old, hash := dir+"s.md", blob("x\n")
	sound := stub("s", "docs/x.md", hash)
	nameless := page("type: feature\nstatus: active\nsummary: S.\ndomains: [x]\nsource: docs/x.md\n")
	before := project(nil, files{old: sound, "docs/x.md": "x\n", "docs/z.md": "z\n"})
	edit := files{"docs/x.md": "new\n"}
	gone := files{"docs/x.md": ""}
	for name, c := range map[string]struct {
		base, after files
		named       []knowledge.Replacement
		refused     string
		sources     []string
	}{
		"pointed at another file": {after: with(gone, files{old: stub("s", "docs/z.md", hash)}),
			sources: []string{"docs/x.md", "docs/z.md", "(deleted)"}},
		"the source dropped with the file": {after: with(gone, files{old: ft("s")}), refused: "source was"},
		"the source dropped alone":         {after: files{old: ft("s")}, refused: "source was"},
		"retired by a replacement": {after: with(edit, files{dir + "n.md": ft("n")}), named: []knowledge.Replacement{{Old: "s", New: "n"}},
			sources: []string{"docs/x.md", "(modified)", "linked by s"}},
		"a renamed stub":                  {after: files{"docs/x.md": "new\n", old: "", dir + "t.md": sound}, sources: []string{"docs/x.md"}},
		"front matter removed":            {after: with(edit, files{old: "body\n"}), refused: "removed"},
		"another path form":               {after: with(gone, files{old: stub("s", "./docs/x.md", hash)}), refused: "invalid source", sources: []string{"docs/x.md"}},
		"a path form of the base":         {base: files{old: stub("s", "./docs/x.md", hash)}, after: edit, sources: []string{"docs/x.md"}},
		"no id":                           {base: files{old: nameless}, after: edit, sources: []string{"docs/x.md"}},
		"no id, the source dropped":       {base: files{old: nameless}, after: with(gone, files{old: page("type: feature\nstatus: active\n")}), refused: "source was"},
		"no id, the front matter removed": {base: files{old: nameless}, after: with(edit, files{old: "body\n"}), refused: "source was"},
		"no id, moved":                    {base: files{old: nameless}, after: files{"docs/x.md": "new\n", old: "", dir + "t.md": nameless}, refused: "removed", sources: []string{"docs/x.md"}},
		"two stubs":                       {base: files{dir + "u.md": stub("u", "docs/x.md", hash)}, after: edit, sources: []string{"linked by s", "linked by u"}},
		"an id of two":                    {base: files{dir + "u.md": stub("s", "docs/z.md", blob("z\n"))}, after: files{"docs/z.md": "new\n"}, sources: []string{"docs/z.md"}},
	} {
		from := with(before, c.base)
		got := settle(from, with(from, c.after), c.named...)
		if c.refused != "" && !strings.Contains(strings.Join(got.Refused, "\n"), c.refused) {
			t.Errorf("%s: refused %q", name, got.Refused)
		}
		if c.refused == "" {
			says(t, name, got)
		}
		for _, want := range c.sources {
			if !strings.Contains(strings.Join(got.Sources, "\n"), want) {
				t.Errorf("%s: sources %q, want %q", name, got.Sources, want)
			}
		}
	}
	// An approval that holds says it all.
	moved := settle(before, with(before, files{"docs/x.md": "", "docs/y.md": "x\n", old: stub("s", "docs/y.md", hash)}))
	if len(moved.Refused)+len(moved.Sources) != 0 {
		t.Errorf("the same text elsewhere: %+v", moved)
	}
}

func TestADecisionIsReplacedByANewOne(t *testing.T) {
	before := project(nil, files{dir + "adr/0001-a.md": rec("one", "accepted"), dir + "adr/0002-b.md": rec("two", "accepted")})
	const stood = "two stood before this task; a decision is replaced by a new document"
	says(t, "named", settle(before, before, knowledge.Replacement{Old: "one", New: "two"}), stood)
	says(t, "written", settle(before, with(before, files{dir + "adr/0002-b.md": rec("two", "accepted", "supersedes: one")})), stood)
}

func TestARefusalHoldsNoCommand(t *testing.T) {
	before := project(nil)
	got := settle(before, with(before, files{dir + "a.md": ft("a", "load: always", "requires: [f]")}))
	says(t, "requires", got, "requires unknown id: f")
	if len(got.Refused) != 1 {
		t.Errorf("said twice: %q", got.Refused)
	}
}

func TestAKnownFaultMovesWithItsDocument(t *testing.T) {
	broken := page(feature("a", "summary: S.", "domains: [x]")) + "[x](gone.md)\n"
	before := project(nil, files{dir + "a.md": broken})
	says(t, "renamed", settle(before, with(before, files{dir + "a.md": "", dir + "b.md": broken})))
}

// A stub every stage is given, whose source the change took away, is for a person as any other: the
// agent has no way to mend it that it is allowed.
func TestAnAlwaysLoadedStubWhoseSourceWentIsAPersons(t *testing.T) {
	before := project(nil, files{dir + "s.md": ft("s", "load: always", "source: docs/x.md", "source_hash: "+blob("x\n")), "docs/x.md": "x\n"})
	got := settle(before, with(before, files{"docs/x.md": ""}))
	says(t, "deleted", got)
	if len(got.Sources) != 1 || !strings.Contains(got.Sources[0], "the next run cannot read this document until its link is mended or it is rejected") {
		t.Errorf("%q", got.Sources)
	}
}

// lax reads the scalars of a block as YAML does for the spellings these tests write.
func lax(block []byte) knowledge.YAML {
	out := knowledge.YAML{Scalars: map[string]string{}}
	lines := strings.Split(string(block), "\n")
	for i, line := range lines {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			continue
		}
		if value = strings.TrimSpace(value); (value == "" || value == ">-") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ") {
			value = strings.TrimSpace(lines[i+1])
		}
		out.Scalars[strings.Trim(key, ` "`)] = strings.Trim(value, `"'`)
	}
	return out
}

func laxly(before, after files) knowledge.Settled {
	read := func(f files) knowledge.Base {
		b := base(f)
		b.YAML = lax
		return b
	}
	return knowledge.Settle(read(before), read(after), nil, today, true)
}

// A link is one in every spelling that stages are given the file by, though the check and the
// decisions read lines and miss it.
func TestNoSpellingHidesALink(t *testing.T) {
	before := project(nil, files{"docs/x.md": "x\n", "docs/z.md": "z\n"})
	for name, spelled := range map[string]string{
		"a space before the colon": "source : %s",
		"a quoted key":             `"source": %s`,
		"on the next line":         "source:\n  %s",
		"single quotes":            "source: '%s'",
		"folded":                   "source: >-\n  %s",
	} {
		stub := func(id, file string) string {
			return ft(id, fmt.Sprintf(spelled, file), "source_hash: "+blob("x\n"))
		}
		from := with(before, files{dir + "s.md": stub("s", "docs/x.md")})
		got := laxly(from, with(from, files{"docs/x.md": "new\n"}))
		says(t, name, got)
		if len(got.Sources) != 1 || !strings.Contains(got.Sources[0], "docs/x.md (modified), linked by s") {
			t.Errorf("%s: %q", name, got.Sources)
		}
		want := []string{"is a proposal"}
		// The check reads these two as a name no file has.
		if name == "single quotes" || name == "folded" {
			want = append(want, "source is missing")
		}
		says(t, name+", a new document", laxly(before, with(before, files{dir + "t.md": stub("t", "docs/z.md")})), want...)
		says(t, name+", the link dropped", laxly(from, with(from, files{dir + "s.md": ft("s")})), "source was")
	}
	draft := files{dir + "p.md": page("id: p\ntype: feature\nstatus : proposed\nsummary: S.\ndomains: [x]\n")}
	from := with(before, draft)
	says(t, "a status", laxly(from, with(from, files{dir + "p.md": page("id: p\ntype: feature\nstatus : active\nsummary: S.\ndomains: [x]\n")})), `"proposed"`)
}

// A document with no id of its own is held as any other.
func TestADocumentWithoutAnIdIsHeld(t *testing.T) {
	doc := func(front ...string) string {
		return page(strings.Join(front, "\n") + "\nsummary: S.\ndomains: [x]\ndate: 2026-12-01\n")
	}
	draft, decision := doc("type: feature", "status: proposed"), doc("type: adr", "status: accepted")
	second := func(status string) string { return doc("id: f", "type: feature", "status: "+status) }
	before := project(nil, files{dir + "f.md": ft("f"), dir + "p.md": draft, dir + "adr/0001-a.md": decision, dir + "g.md": second("proposed")})
	for name, c := range map[string]struct{ path, content, want string }{
		"a draft in force":         {"p.md", doc("type: feature", "status: active"), `"proposed"`},
		"a draft in force with id": {"p.md", doc("id: p", "type: feature", "status: active"), `"proposed"`},
		"a second holder of an id": {"g.md", second("active"), `"proposed"`},
		"a decision retired":       {"adr/0001-a.md", doc("type: adr", "status: superseded"), `"accepted"`},
		"a decision removed":       {"adr/0001-a.md", "", "removed"},
		"a draft removed":          {"p.md", "", "removed"},
	} {
		got := settle(before, with(before, files{dir + c.path: c.content}))
		says(t, name, got, c.want)
		if strings.Contains(strings.Join(got.Refused, "\n"), "## Supersedes") {
			t.Errorf("%s: a line no report can hold: %q", name, got.Refused)
		}
	}
}

func TestADateNobodyCanWriteOverHoldsNothingBack(t *testing.T) {
	odd := ft("a", "reviewed_at: [x]")
	before := project(nil, files{dir + "a.md": odd})
	got := settle(before, with(before, files{dir + "a.md": odd + "more\n"}))
	says(t, "of the base", got)
	if len(got.Edits) != 0 {
		t.Errorf("stamped: %v", edited(got.Edits))
	}
	sound := project(nil, files{dir + "a.md": ft("a")})
	says(t, "of the stage", settle(sound, with(sound, files{dir + "a.md": odd})), "reviewed_at cannot be written")
}

// A fault the base had is counted: once more of the same is new.
func TestAFaultThatWasThereOnceIsNewTheSecondTime(t *testing.T) {
	link := "[x](gone.md)\n"
	before := project(nil, files{dir + "a.md": ft("a") + link})
	says(t, "the same one", settle(before, with(before, files{dir + "a.md": ft("a") + link + "more\n"})))
	says(t, "a second one", settle(before, with(before, files{dir + "a.md": ft("a") + link + link})), dir+"a.md: broken link: gone.md")
}
