package knowledge_test

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

const (
	docs     = ".ai/knowledge/"
	commit   = "abababababababababababababababababababab"
	approved = "1111111111111111111111111111111111111111"
)

// leader stands for the leader.
type leader struct {
	read    lead.Knowledge
	readErr error
	// old is the approved text of a document's linked file, by the document's path.
	old    map[string]string
	oldErr error
	asked  []string
	sent   [][]knowledge.Decision
	err    error
}

func (l *leader) ReadKnowledge(context.Context, string) (lead.Knowledge, error) {
	return l.read, l.readErr
}

func (l *leader) SendDecisions(_ context.Context, _ string, decisions []knowledge.Decision) (nodes.FileChange, error) {
	l.sent = append(l.sent, decisions)
	return nodes.FileChange{}, l.err
}

func (l *leader) ApprovedSource(_ context.Context, _, at, path string) ([]byte, bool, error) {
	l.asked = append(l.asked, at+" "+path)
	old, ok := l.old[path]
	return []byte(old), ok, l.oldErr
}

// base is the commit of the files given: those of .ai/knowledge are documents, the rest are linked
// by them or bound.
func base(files map[string]string) knowledge.Base {
	b := knowledge.Base{Docs: map[string][]byte{}, Sources: map[string][]byte{}, Tree: map[string]knowledge.File{}}
	for path, content := range files {
		sum := sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content))
		b.Tree[path] = knowledge.File{Object: hex.EncodeToString(sum[:]), Regular: true}
		if strings.HasPrefix(path, docs) {
			b.Docs[path] = []byte(content)
		} else {
			b.Sources[path] = []byte(content)
		}
	}
	return b
}

func document(id, kind, status, body string, more ...string) string {
	front := append([]string{"id: " + id, "type: " + kind, "status: " + status, "summary: S."}, more...)
	return "---\n" + strings.Join(front, "\n") + "\n---\n" + body
}

func served(t *testing.T, l *leader) (e *reeltest.Env, at string) {
	t.Helper()
	e = reeltest.New(t)
	d := e.Deps()
	if l != nil {
		d.Decisions = l
	} else {
		d.NoDecisions = "Runs need macOS."
	}
	e.Serve(d)
	return e, "/projects/" + e.Project.ID + "/knowledge"
}

type bind struct {
	Glob  string
	Count int
	Files []string
}

type held struct {
	Set, Verdict, State, Reason, URL, Branch string
	UnderWay                                 bool
	Number                                   int
}

type doc struct {
	Path, ID, Type, Title, Domain    string
	Domains                          []string
	Link                             bool
	Source, State, Text, Linked, Old string
	HadOld                           bool
	Binds                            []bind
	Total                            int
	Replaces, Shown, Why             string
	Verdicts                         []string
	Held                             *held
}

type kept struct {
	Path, ID, Type, Title, Source, State, Text, Linked string
	Shown, Head, Fixed                                 string
	Held                                               *held
	Domains                                            []string
	Binds                                              []bind
	Total                                              int
}

type answer struct {
	Error    string
	Stale    bool
	Why      string
	NoForge  bool
	UnderWay bool
	Level    string
	Holding  []string
	Docs     []doc
	Kept     []kept
	raw      string
}

func (a answer) doc(t *testing.T, id string) doc {
	t.Helper()
	for _, d := range a.Docs {
		if d.ID == id {
			return d
		}
	}
	t.Fatalf("no document %q in %s", id, a.raw)
	return doc{}
}

func read(e *reeltest.Env, at string) (out answer) {
	e.Helper()
	res, err := e.Client().Get(e.URL() + at + "/documents")
	e.Must(err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	e.Must(err)
	if res.StatusCode != 200 {
		e.Fatalf("%d %.300s", res.StatusCode, raw)
	}
	e.Must(json.Unmarshal(raw, &out))
	out.raw = string(raw)
	return out
}

// The answer holds each document as the domain has it: its text and its linked file whole, the
// files its paths match, the fingerprint of what is shown, and only the verdicts a sending takes.
func TestWhatIsShownOfADocument(t *testing.T) {
	many := map[string]string{}
	for i := range 201 {
		many["big/"+strconv.Itoa(1000+i)+".go"] = "x"
	}
	files := map[string]string{
		docs + "GLOSSARY.md": "# G\n", docs + "ARCHITECTURE.md": "# A\n", docs + "RULES.md": "# R\n",
		docs + "domains/pay/RULES.md": document("rule-pay", "rule", "proposed", "# Rules of pay\n<script>x</script>\n",
			"domains: [pay]", "paths:", `  - "pay/**"`, `  - "pay/a.go"`, `  - "none/**"`, `  - "big/**"`),
		docs + "adr/1.md":              document("adr-1", "adr", "proposed", "# Basket\n", "supersedes: adr-0"),
		docs + "features/linked.md":    document("linked", "feature", "proposed", "# Linked\n", "source: docs/x.md"),
		docs + "features/dotted.md":    document("dotted", "feature", "proposed", "# Dotted\n", "source: ./docs/x.md"),
		docs + "features/nosrc.md":     document("nosrc", "feature", "proposed", "# No source\n", "source: docs/gone.md"),
		docs + "features/bytes.md":     document("bytes", "feature", "proposed", "# Bytes\n\xff\n"),
		docs + "features/twin1.md":     document("twin", "feature", "proposed", "# First twin\n"),
		docs + "features/twin2.md":     document("twin", "feature", "proposed", "# Second twin\n"),
		docs + "features/anon.md":      "---\ntype: feature\nstatus: proposed\n---\n# Anon\n",
		docs + "conventions/moved.md":  document("moved", "convention", "active", "# Moved\n", "source: docs/y.md", "source_hash: "+approved),
		docs + "conventions/never.md":  document("never", "convention", "active", "# Never\n", "source: docs/x.md"),
		docs + "conventions/lost.md":   document("lost", "convention", "active", "# Lost\n", "source: docs/lost.md", "source_hash: "+approved),
		docs + "conventions/blob.md":   document("blob", "convention", "active", "# Blob\n", "source: docs/b.bin", "source_hash: "+approved),
		docs + "conventions/active.md": document("still", "convention", "active", "# Still\n"),
		"docs/x.md":                    "x\n", "docs/y.md": "y now\n", "docs/b.bin": "\xfe\n", "pay/a.go": "a", "pay/b.go": "b",
	}
	for path, content := range many {
		files[path] = content
	}
	b := base(files)
	l := &leader{read: lead.Knowledge{Base: b, Commit: commit, Level: reach.Merge}, old: map[string]string{docs + "conventions/moved.md": "y as it was\n"}}
	e, at := served(t, l)
	got := read(e, at)

	if got.Error != "" || got.Stale || got.Why != "" || got.UnderWay || got.Level != "merge" || got.Holding == nil || len(got.Holding) != 0 {
		t.Errorf("%+v", got)
	}
	var ids []string
	for _, d := range got.Docs {
		ids = append(ids, d.ID)
		// The fingerprint and the text are the domain's and the commit's, byte for byte.
		if d.Shown != knowledge.Shown(b, d.Path) || (d.ID != "bytes" && d.Text != string(b.Docs[d.Path])) {
			t.Errorf("%s: shown %q, text %q", d.ID, d.Shown, d.Text)
		}
		if d.Domains == nil || d.Binds == nil || d.Verdicts == nil || d.Held != nil {
			t.Errorf("%s: a list is null or held: %+v", d.ID, d)
		}
	}
	if want := []string{"adr-1", "rule-pay", "bytes", "dotted", "linked", "nosrc", "", "twin", "twin", "blob", "lost", "moved", "never"}; !slices.Equal(sorted(ids), sorted(want)) {
		t.Fatalf("%q", ids)
	}

	rule := got.doc(t, "rule-pay")
	if rule.Title != "Rules of pay" || rule.Domain != "pay" || rule.Type != "rule" || rule.Link || !slices.Equal(rule.Verdicts, []string{"accept", "reject"}) || rule.Why != "" {
		t.Errorf("%+v", rule)
	}
	if rule.Total != 203 || len(rule.Binds) != 4 || rule.Binds[0].Count != 2 || rule.Binds[2].Count != 0 || rule.Binds[2].Files == nil ||
		rule.Binds[3].Count != 201 || len(rule.Binds[3].Files) != 200 {
		t.Errorf("total %d, %+v", rule.Total, rule.Binds)
	}
	if d := got.doc(t, "adr-1"); d.Domain != "" || d.Replaces != "adr-0" {
		t.Errorf("%+v", d)
	}
	if d := got.doc(t, "linked"); d.Source != "docs/x.md" || d.Linked != "x\n" || d.State != "" || !slices.Equal(d.Verdicts, []string{"accept", "reject"}) {
		t.Errorf("%+v", d)
	}
	// What the sending would refuse is not offered, and the reason is said.
	for id, want := range map[string]struct {
		verdicts []string
		why      string
	}{
		"dotted": {[]string{"reject"}, "This document links ./docs/x.md, which is missing, invalid or not tracked by git with this exact case; fix the link or reject it."},
		"nosrc":  {[]string{"reject"}, "This document links docs/gone.md, which is missing, invalid or not tracked by git with this exact case; fix the link or reject it."},
		"bytes":  {[]string{"reject"}, "It is not UTF-8 text, so the page cannot show it word for word and it cannot be accepted."},
		"blob":   {[]string{"reject"}, "The file it links is not UTF-8 text, so the page cannot show it word for word and it cannot be accepted."},
		"lost":   {[]string{"reject"}, "This document links docs/lost.md, which is missing; fix the link or reject it."},
		"":       {nil, "This document has no id, so it cannot be decided."},
		"moved":  {[]string{"reviewed", "reject"}, ""},
		"never":  {[]string{"reviewed", "reject"}, ""},
	} {
		if d := got.doc(t, id); !slices.Equal(d.Verdicts, want.verdicts) && len(d.Verdicts)+len(want.verdicts) > 0 || d.Why != want.why {
			t.Errorf("%q: %q %q", id, d.Verdicts, d.Why)
		}
	}
	var twins []string
	for _, d := range got.Docs {
		if d.ID == "twin" {
			twins = append(twins, strings.Join(d.Verdicts, " ")+"|"+d.Why)
		}
	}
	if want := []string{"accept reject|", "|Its id, twin, belongs to another document, so it cannot be decided."}; !slices.Equal(twins, want) {
		t.Errorf("%q", twins)
	}
	if d := got.doc(t, "nosrc"); d.State != "missing" || d.Linked != "" {
		t.Errorf("%+v", d)
	}
	for id, state := range map[string]string{"moved": "changed", "never": "unrecorded", "lost": "missing", "blob": "changed"} {
		if d := got.doc(t, id); !d.Link || d.State != state {
			t.Errorf("%s: %t %q", id, d.Link, d.State)
		}
	}
	if d := got.doc(t, "moved"); d.Linked != "y now\n" || d.Old != "y as it was\n" || !d.HadOld {
		t.Errorf("%+v", d)
	}
	// Only a changed file has an approved text to ask for.
	slices.Sort(l.asked)
	if want := []string{commit + " " + docs + "conventions/blob.md", commit + " " + docs + "conventions/moved.md"}; !slices.Equal(l.asked, want) {
		t.Errorf("%q", l.asked)
	}
	l.oldErr = errors.New("git")
	if d := read(e, at).doc(t, "moved"); d.HadOld || d.Old != "" {
		t.Errorf("%+v", d)
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

func set(id string, at time.Time, state nodes.ChangeState, decisions ...knowledge.Decision) nodes.FileChange {
	return nodes.FileChange{ID: id, Kind: nodes.KnowledgeDecisions, Branch: "task/" + id, Base: commit, BaseBranch: "main",
		Level: reach.Merge, State: state, At: at, UpdatedAt: at.Add(time.Minute), Decisions: decisions, Commit: commit}
}

var then = time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)

// A document is held by the newest set that holds what is shown of it now, whatever the order the
// sets come in.
func TestTheSetThatHoldsADocument(t *testing.T) {
	b := base(map[string]string{docs + "features/a.md": document("a", "feature", "proposed", "# A\n"),
		docs + "features/b.md": document("b", "feature", "proposed", "# B\n")})
	of := func(name string, v knowledge.Verdict) knowledge.Decision {
		path := docs + "features/" + name + ".md"
		return knowledge.Decision{Verdict: v, ID: name, Path: path, Shown: knowledge.Shown(b, path)}
	}
	newest := set("s3", then.Add(2*time.Hour), nodes.ChangeSending, of("a", knowledge.Accepted))
	older := set("s1", then, nodes.ChangeKept, of("a", knowledge.Rejected), of("b", knowledge.Rejected))
	middle := set("s2", then.Add(time.Hour), nodes.ChangeOpened, of("b", knowledge.Accepted))
	middle.Reason, middle.PullURL, middle.PullNumber = "Left for you.", "https://github.com/o/r/pull/3", 3
	// Under way first, then the ended ones as the store has them.
	l := &leader{read: lead.Knowledge{Base: b, Commit: commit, Level: reach.Merge, Why: "the last set of decisions is still under way",
		Waiting: []nodes.FileChange{newest, older, middle}}}
	e, at := served(t, l)
	got := read(e, at)
	if !got.UnderWay || got.Why != "The last set of decisions is still under way." || !slices.Equal(got.Holding, []string{"s3", "s1", "s2"}) {
		t.Errorf("%+v", got)
	}
	if want := (&held{Set: "s3", Verdict: "accept", State: "sending", UnderWay: true, Branch: "task/s3"}); !reflect.DeepEqual(got.doc(t, "a").Held, want) {
		t.Errorf("%+v", got.doc(t, "a").Held)
	}
	if want := (&held{Set: "s2", Verdict: "accept", State: "opened", Reason: "Left for you.", URL: "https://github.com/o/r/pull/3", Number: 3, Branch: "task/s2"}); !reflect.DeepEqual(got.doc(t, "b").Held, want) {
		t.Errorf("%+v", got.doc(t, "b").Held)
	}
}

// A forge that did not answer, a reading that failed and a Reel that reads nothing are said; a
// project that is not there is not.
func TestAReadingThatFails(t *testing.T) {
	l := &leader{read: lead.Knowledge{Base: base(nil), Commit: commit, Stale: true, Why: "ship: the forge was not reached"}}
	e, at := served(t, l)
	if got := read(e, at); !got.Stale || got.Why != "The forge was not reached." || got.Docs == nil || got.Error != "" {
		t.Errorf("%+v %s", got, got.raw)
	}
	l.read.NoForge = true
	if got := read(e, at); !got.NoForge || !got.Stale {
		t.Errorf("%+v %s", got, got.raw)
	}
	l.readErr = errors.New("the default branch cannot be had: git")
	if got := read(e, at); got.Error != "The default branch cannot be had: git." || got.Docs == nil || len(got.Docs) != 0 || got.Holding == nil {
		t.Errorf("%+v %s", got, got.raw)
	}
	for _, path := range []string{"/projects/no/knowledge", "/projects/no/knowledge/documents"} {
		res, err := e.Client().Get(e.URL() + path)
		e.Must(err)
		_ = res.Body.Close()
		if res.StatusCode != 404 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
	if page := e.Post(at, "/projects/no/knowledge/decisions", `{"decisions":[]}`); page.Status != 404 {
		t.Errorf("%d", page.Status)
	}
	e, at = served(t, nil)
	if got := read(e, at); got.Error != "Runs need macOS." || got.Docs == nil {
		t.Errorf("%+v", got)
	}
	if got := refused(e, e.Post(at, at+"/decisions", `{"decisions":[{"id":"a"}]}`)); got["decisions"] != "Runs need macOS." {
		t.Errorf("%q", got)
	}
}

func refused(e *reeltest.Env, page reeltest.Page) (errs map[string]string) {
	e.Helper()
	page.Prop(e, "errors", &errs)
	return errs
}

// The decisions go out as they came, and each refusal comes back under its own key with its words.
func TestASendingOfDecisions(t *testing.T) {
	l := &leader{}
	e, at := served(t, l)
	body := `{"decisions":[{"id":"a","path":".ai/knowledge/a.md","verdict":"accept","shown":"s1","again":""},{"id":"b","path":".ai/knowledge/b.md","verdict":"reviewed","shown":"s2","again":"set-1"}]}`
	want := []knowledge.Decision{{Verdict: knowledge.Accepted, ID: "a", Path: ".ai/knowledge/a.md", Shown: "s1"},
		{Verdict: knowledge.Looked, ID: "b", Path: ".ai/knowledge/b.md", Shown: "s2", Again: "set-1"}}
	send := func() map[string]string { return refused(e, e.Post(at, at+"/decisions", body)) }
	if got := send(); len(got) != 0 || len(l.sent) != 1 || !slices.Equal(l.sent[0], want) {
		t.Errorf("%q %+v", got, l.sent)
	}
	for _, c := range []struct {
		err       error
		key, says string
	}{
		{&lead.MovedError{IDs: []string{"a", "b"}}, "changed", "a\nb"},
		{&nodes.HeldError{IDs: []string{"b"}}, "held", "b"},
		// Another set merged meanwhile names no document.
		{fmt.Errorf("%w: another set of decisions was merged while this one was prepared: decide again", nodes.ErrFileChanged), "decisions",
			"Another set of decisions was merged while this one was prepared: decide again."},
		{knowledge.Refusal("knowledge decide: the decisions would break the knowledge: x"), "decisions", "The decisions would break the knowledge: x."},
		{fmt.Errorf("%w: git.flow is staging", nodes.ErrRefused), "decisions", "Git.flow is staging."},
		{errors.New("ship: the forge was not reached"), "decisions", "The forge was not reached."},
	} {
		l.err = c.err
		if got := send(); len(got) != 1 || got[c.key] != c.says {
			t.Errorf("%v: %q", c.err, got)
		}
	}
	l.err, l.sent = nil, nil
	if got := refused(e, e.Post(at, at+"/decisions", `{"decisions":[]}`)); got["decisions"] != "Nothing was sent: no decision was given." || l.sent != nil {
		t.Errorf("%q %+v", got, l.sent)
	}
}

// A key in a refusal is taken out before the words are cut: half of one would not be known for it.
func TestAKeyInALongRefusal(t *testing.T) {
	key := "ghp_" + strings.Repeat("a1B2", 9)
	e, at := served(t, &leader{err: errors.New(strings.Repeat("x", 880) + " " + key)})
	got := refused(e, e.Post(at, at+"/decisions", `{"decisions":[{"id":"a","path":"p","verdict":"accept","shown":"s"}]}`))["decisions"]
	if got == "" || strings.Contains(got, "ghp_") {
		t.Errorf("%q", got)
	}
}

// A refusal reaches the page however many decisions it refuses and however long its words are: the
// session that carries it is a cookie.
func TestALongRefusalOfManyDecisions(t *testing.T) {
	l := &leader{}
	e, at := served(t, l)
	e.CookiesFit()
	var ids, rows []string
	for i := range 50 {
		id := fmt.Sprintf("feature-%d-with-a-name-of-some-length", i)
		ids = append(ids, id)
		rows = append(rows, fmt.Sprintf(`{"id":%q,"path":".ai/knowledge/features/%s.md","verdict":"accept","shown":"%064x"}`, id, id, i))
	}
	for key, err := range map[string]error{"changed": &lead.MovedError{IDs: ids}, "held": &nodes.HeldError{IDs: ids},
		"decisions": knowledge.Refusal("the decisions would break the knowledge: " + strings.Repeat("a requires b; ", 500))} {
		l.err = err
		got := refused(e, e.Post(at, at+"/decisions", `{"decisions":[`+strings.Join(rows, ",")+`]}`))
		if got[key] == "" {
			t.Errorf("%s: %q", key, got)
		}
		// Each line is a whole id.
		for _, id := range strings.Split(got[key], "\n") {
			if key != "decisions" && !slices.Contains(ids, id) {
				t.Errorf("%s names %q", key, id)
			}
		}
	}
}

type shownSet struct {
	ID, State, Reason, URL, Branch, Command string
	UnderWay                                bool
	Number                                  int
	At, ChangedAt                           time.Time
	Decisions                               []struct{ ID, Path, Verdict, Shown string }
}

// Bytes that are no text anywhere in a document or in the tree cost that document its word for word
// and not the whole reading; a name that could not come back takes no verdict.
func TestBytesThatAreNoTextAnywhere(t *testing.T) {
	b := base(map[string]string{
		docs + "features/a.md": document("a\xff", "feature", "proposed", "# A\n", "source: docs/\xff.md", "domains: [d\xff]",
			"supersedes: s\xff", "paths:", `  - "pay/**"`),
		docs + "features/b\xff.md": document("b", "feature", "proposed", "# B\n"),
		docs + "features/c.md":     document("c", "feature", "proposed", "# C\n"),
		"pay/\xff.go":              "x",
	})
	e, at := served(t, &leader{read: lead.Knowledge{Base: b, Commit: commit}})
	got := read(e, at)
	if len(got.Docs) != 3 || len(got.doc(t, "c").Verdicts) != 2 {
		t.Fatalf("%s", got.raw)
	}
	if d := got.doc(t, "b"); len(d.Verdicts) != 0 || d.Why != "Its id or path is not UTF-8 text, so it cannot be decided here." {
		t.Errorf("%q %q", d.Verdicts, d.Why)
	}
}

// What is in force is read whole: the global documents first, and neither what waits nor what was
// taken out of force.
func TestWhatIsInForce(t *testing.T) {
	b := base(map[string]string{
		docs + "GLOSSARY.md": "# Words\n", docs + "ARCHITECTURE.md": "# Parts\n", docs + "RULES.md": "# Rules\n\n- One.\n",
		docs + "adr/old.md":         document("adr-old", "adr", "superseded", "# Old\n"),
		docs + "adr/new.md":         document("adr-new", "adr", "accepted", "# New\n\nBecause.\n", "domains: [pay]", "paths: [pay/**]"),
		docs + "features/draft.md":  document("feature-draft", "feature", "proposed", "# Draft\n"),
		docs + "conventions/api.md": document("convention-api", "convention", "active", "# API\n", "source: docs/api.md", "source_hash: "+approved),
		"docs/api.md":               "pages\xff of 50\n", "pay/a.go": "a", "pay/b.go": "b",
	})
	e, at := served(t, &leader{read: lead.Knowledge{Base: b, Commit: commit}})
	got := read(e, at)
	var titles []string
	for _, k := range got.Kept {
		titles = append(titles, k.Title)
	}
	if !slices.Equal(titles, []string{"Words", "Parts", "Rules", "New", "API"}) {
		t.Fatalf("%q", titles)
	}
	if k := got.Kept[3]; k.Text != string(b.Docs[docs+"adr/new.md"]) || k.Type != "adr" || k.Total != 2 || len(k.Binds) != 1 || k.Binds[0].Glob != "pay/**" ||
		!slices.Equal(k.Domains, []string{"pay"}) || k.Source != "" || k.State != "" {
		t.Errorf("%+v", k)
	}
	if k := got.Kept[4]; k.Source != "docs/api.md" || k.State != "changed" || k.Linked != "pages\uFFFD of 50\n" {
		t.Errorf("%+v", k)
	}
}

// A document in force comes with what an edit of it needs: what was shown, the front matter as it stands
// in the text, and why it takes no edit. The front matter is a text and not a length, which a page would
// count otherwise once it holds more than ASCII.
func TestWhatAnEditNeeds(t *testing.T) {
	front := "---\nid: feature-a\ntype: feature\nstatus: active\nsummary: \"Оплата: як є\"\n---\n"
	b := base(map[string]string{
		docs + "RULES.md":      "# Rules\n",
		docs + "features/a.md": front + "# A\n",
		docs + "features/b.md": document("b", "feature", "active", "# B\n", "source: docs/x.md"),
		docs + "features/c.md": document("c", "feature", "active", "# C\n\xff\n"),
		"docs/x.md":            "x\n",
	})
	path := docs + "features/a.md"
	left := set("s1", then, nodes.ChangeOpened, knowledge.Decision{Verdict: knowledge.Edited, ID: "feature-a", Path: path, Shown: knowledge.Shown(b, path)})
	left.PullURL, left.PullNumber = "https://github.com/o/r/pull/7", 7
	e, at := served(t, &leader{read: lead.Knowledge{Base: b, Commit: commit, Waiting: []nodes.FileChange{left}}})
	got := map[string]kept{}
	for _, k := range read(e, at).Kept {
		got[k.Path] = k
		if k.Shown != knowledge.Shown(b, k.Path) || !strings.HasPrefix(k.Text, k.Head) {
			t.Errorf("%s: shown %q, head %q", k.Path, k.Shown, k.Head)
		}
	}
	if k := got[docs+"RULES.md"]; k.Head != "" || k.Fixed != "" || k.Held != nil {
		t.Errorf("%+v", k)
	}
	if k := got[path]; k.Head != front || k.Fixed != "" ||
		!reflect.DeepEqual(k.Held, &held{Set: "s1", Verdict: "edit", State: "opened", URL: "https://github.com/o/r/pull/7", Number: 7, Branch: "task/s1"}) {
		t.Errorf("%+v %+v", k, k.Held)
	}
	for p, want := range map[string]string{
		"features/b.md": "Its text is in the file it links, docs/x.md: edit that one in your project.",
		"features/c.md": "It is not UTF-8 text, so the page cannot show it word for word: edit the file in your project.",
	} {
		if k := got[docs+p]; k.Fixed != want {
			t.Errorf("%s: %q", p, k.Fixed)
		}
	}
}

// The text of an edit goes out as it was written, also of the largest documents there are, and a refusal
// of it reaches the page: the text is not carried back in the session, which is a cookie.
func TestASendingOfAnEdit(t *testing.T) {
	l := &leader{}
	e, at := served(t, l)
	e.CookiesFit()
	text := strings.Repeat("Рядок правил, довгий як є.\n", 20_000)
	body, err := json.Marshal(map[string]any{"decisions": []map[string]any{{"id": "", "path": docs + "RULES.md", "verdict": "edit", "shown": "s1", "again": "set-1", "text": text}}})
	e.Must(err)
	want := []knowledge.Decision{{Verdict: knowledge.Edited, Path: docs + "RULES.md", Shown: "s1", Again: "set-1", Text: text}}
	if got := refused(e, e.Post(at, at+"/decisions", string(body))); len(got) != 0 || len(l.sent) != 1 || !slices.Equal(l.sent[0], want) {
		t.Errorf("%q, sent %d", got, len(l.sent))
	}
	l.err = &nodes.HeldError{IDs: []string{"RULES.md"}}
	if got := refused(e, e.Post(at, at+"/decisions", string(body))); got["held"] != "RULES.md" {
		t.Errorf("%q", got)
	}
}

// The page's own props have the last set, or null.
func TestTheLastSetOfThePage(t *testing.T) {
	e, at := served(t, &leader{})
	page := e.Get(at)
	if page.Component != "Knowledge" || string(page.Props["set"]) != "null" {
		t.Fatalf("%d %q %s", page.Status, page.Component, page.Props["set"])
	}
	keep := func(c nodes.FileChange) {
		c.Project = e.Project.ID
		e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error { return tx.InsertFileChange(c) }))
	}
	keep(set("s1", then, nodes.ChangeMerged, knowledge.Decision{Verdict: knowledge.Accepted, ID: "a", Path: "p", Shown: "s"}))
	kept := set("s2", then.Add(time.Hour), nodes.ChangeKept, knowledge.Decision{Verdict: knowledge.Rejected, ID: "b", Path: "q", Shown: "t"})
	keep(kept)
	var got shownSet
	e.Get(at).Prop(e, "set", &got)
	if got.ID != "s2" || got.State != "kept" || got.UnderWay || got.Branch != "task/s2" || got.Command != "git merge task/s2" ||
		!got.At.Equal(kept.At) || !got.ChangedAt.Equal(kept.UpdatedAt) || len(got.Decisions) != 1 ||
		got.Decisions[0].ID != "b" || got.Decisions[0].Path != "q" || got.Decisions[0].Verdict != "reject" || got.Decisions[0].Shown != "t" {
		t.Errorf("%+v", got)
	}
}

// The page's tests are mounted with this file, which is the handler's real answer: a name the page
// reads and the handler does not send shows there.
func TestThePageHasTheHandlersAnswer(t *testing.T) {
	b := base(map[string]string{
		docs + "GLOSSARY.md": "# G\n", docs + "ARCHITECTURE.md": "# A\n", docs + "RULES.md": "# R\n",
		docs + "domains/payments/RULES.md": document("rule-payments", "rule", "proposed", "# Rules of payments\n\n<script>document.title = 'run'</script>\n\n  <img src=\"x\">\n",
			"domains: [payments]", "paths:", `  - "payments/**"`),
		docs + "adr/basket.md":      document("adr-basket", "adr", "proposed", "# A basket belongs to the visitor\n", "paths: [basket/**]", "supersedes: adr-old"),
		docs + "conventions/api.md": document("convention-api", "convention", "active", "# API style\n", "paths: [api/**]", "source: docs/api.md", "source_hash: "+approved),
		"payments/refund.go":        "r", "payments/gateway.go": "g", "api/orders.go": "o", "docs/api.md": "# API\n\n- pages of 50\n",
	})
	path := docs + "adr/basket.md"
	left := set("s1", then, nodes.ChangeOpened, knowledge.Decision{Verdict: knowledge.Accepted, ID: "adr-basket", Path: path, Shown: knowledge.Shown(b, path)})
	left.Reason, left.PullURL, left.PullNumber = "At this level you merge it yourself.", "https://github.com/o/r/pull/7", 7
	l := &leader{read: lead.Knowledge{Base: b, Commit: commit, Level: reach.Merge, Waiting: []nodes.FileChange{left}},
		old: map[string]string{docs + "conventions/api.md": "# API\n\n- pages of 100\n"}}
	e, at := served(t, l)
	left.Project = e.Project.ID
	e.Must(e.Store.Write(e.Ctx, func(tx nodes.Tx) error { return tx.InsertFileChange(left) }))
	got := map[string]json.RawMessage{"documents": json.RawMessage(read(e, at).raw), "set": e.Get(at).Props["set"]}
	var now, want any
	encoded, err := json.MarshalIndent(got, "", "    ")
	e.Must(err)
	e.Must(json.Unmarshal(encoded, &now))
	file, err := os.ReadFile("../../resources/js/knowledge.fixture.json")
	e.Must(err)
	e.Must(json.Unmarshal(file, &want))
	if !reflect.DeepEqual(now, want) {
		t.Errorf("resources/js/knowledge.fixture.json is not the handler's answer:\n%s", encoded)
	}
}
