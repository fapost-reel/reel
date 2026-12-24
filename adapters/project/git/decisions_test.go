package git

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// decidable is a project with something for each decision. A CRLF document, a comment on a line
// that changes and a byte that is not UTF-8 show what a write keeps.
func decidable() map[string]string {
	files := map[string]string{
		".ai/knowledge/GLOSSARY.md": "# G\n", ".ai/knowledge/ARCHITECTURE.md": "# A\n", ".ai/knowledge/RULES.md": "# R\n",
		"docs/style.md": "# style\n", "docs/api.md": "# api\n",
	}
	doc := func(path, front string) { files[".ai/knowledge/"+path] = "---\n" + front + "---\nbody\n" }
	head := func(id, kind, status string) string {
		return "id: " + id + "\ntype: " + kind + "\nstatus: " + status + "\nsummary: S.\ndomains: [core]\n"
	}
	doc("features/a.md", head("feature-a", "feature", "proposed"))
	doc("adr/20260101-d.md", head("adr-20260101-d", "adr", "proposed")+"date: 2026-01-01\n")
	doc("adr/20260102-old.md", head("adr-20260102-old", "adr", "accepted")+"date: 2026-01-02\n")
	doc("adr/20260103-new.md", head("adr-20260103-new", "adr", "accepted")+"date: 2026-01-03\n")
	doc("features/no.md", head("feature-no", "feature", "proposed"))
	doc("sources/style.md", head("convention-style", "convention", "proposed")+"source: docs/style.md\n")
	doc("sources/api.md", head("convention-api", "convention", "active")+"source: docs/api.md\nsource_hash: 0000000000000000000000000000000000000000\n")
	files[".ai/knowledge/features/crlf.md"] = "---\r\nid: feature-crlf\r\ntype: feature\r\nstatus: proposed # why\r\nsummary: a\xffb\r\ndomains: [core]\r\n---\r\nbody\r\n"
	return files
}

// TestJigReadsWhatReelWrites makes each decision in one repository by Reel and in its twin by Jig,
// then has Jig judge what Reel wrote.
func TestJigReadsWhatReelWrites(t *testing.T) {
	t.Parallel()
	jig := runJig(t)
	ours, _ := jigProject(t, decidable())
	theirs, _ := jigProject(t, decidable())
	sameFiles := func(step string) {
		t.Helper()
		for path, content := range under(t, filepath.Join(theirs.root, ".ai", "knowledge"), ".ai/knowledge/") {
			got, err := os.ReadFile(filepath.Join(ours.root, path))
			// Jig's writer turns a CRLF line it replaces into a plain one; Reel keeps the ending.
			if strings.HasSuffix(path, "crlf.md") {
				got = []byte(strings.ReplaceAll(string(got), "\r\n", "\n"))
				content = strings.ReplaceAll(content, "\r\n", "\n")
				content = strings.ReplaceAll(content, "status: active\n", "status: active # why\n")
			}
			if err != nil || string(got) != content {
				t.Errorf("%s: %s: %q, Jig writes %q", step, path, got, content)
			}
		}
	}
	decide := func(step string, by func(knowledge.Base) (knowledge.Edits, error), args ...string) {
		t.Helper()
		commit := ours.git("rev-parse", "HEAD")
		edits, err := by(baseAt(t, ours, commit))
		if err != nil || len(edits) == 0 {
			t.Fatalf("%s: %v", step, err)
		}
		for path, content := range edits {
			ours.write(path, string(content))
		}
		ours.commit()
		if _, stderr, failed := jig(theirs.root, "", append([]string{"knowledge"}, args...)...); failed {
			t.Fatalf("%s: %s", step, stderr)
		}
		theirs.commit()
		sameFiles(step)
	}
	decide("accept", func(b knowledge.Base) (knowledge.Edits, error) {
		return knowledge.Accept(b, "feature-a", "adr-20260101-d", "convention-style", "feature-crlf")
	}, "accept", "feature-a", "adr-20260101-d", "convention-style", "feature-crlf")
	decide("reject", func(b knowledge.Base) (knowledge.Edits, error) {
		e, _, err := knowledge.Reject(b, "feature-no", "convention-api")
		return e, err
	}, "reject", "feature-no", "convention-api")
	decide("supersede", func(b knowledge.Base) (knowledge.Edits, error) {
		return knowledge.Supersede(b, "adr-20260102-old", "adr-20260103-new")
	}, "supersede", "adr-20260102-old", "--by", "adr-20260103-new")
	ours.write("docs/style.md", "# style\nmore\n")
	theirs.write("docs/style.md", "# style\nmore\n")
	ours.commit()
	theirs.commit()
	decide("reviewed", func(b knowledge.Base) (knowledge.Edits, error) {
		return knowledge.Reviewed(b, "2026-01-02", "feature-a", "convention-style")
	}, "reviewed", "feature-a", "convention-style", "--date", "2026-01-02")

	b := baseAt(t, ours, ours.git("rev-parse", "HEAD"))
	if out, stderr, failed := jig(ours.root, "", "knowledge", "check"); failed {
		t.Errorf("jig knowledge check: %s%s", out, stderr)
	}
	if out, _, _ := jig(ours.root, "", "knowledge", "proposed"); out != "knowledge proposed: nothing proposed\n" || len(knowledge.Proposed(b)) != 0 {
		t.Errorf("%q, %+v", out, knowledge.Proposed(b))
	}
	s := knowledge.Selectors{Stage: "implement", Domains: []string{"core"}, IDs: []string{"convention-style", "adr-20260101-d"}}
	want, stderr, failed := jig(ours.root, "", jigArgs(s)...)
	if got, _ := ourLines(b, s); failed || got != want {
		t.Errorf("Reel:\n%s\nJig:\n%s%s", got, want, stderr)
	}
}

func TestJigListsTheProposalsAndSourcesAsReel(t *testing.T) {
	t.Parallel()
	jig := runJig(t)
	r, b := jigProject(t, decidable())
	var proposed strings.Builder
	for _, p := range knowledge.Proposed(b) {
		path := p.Path
		if p.Source != "" {
			path += "  -> " + p.Source
		}
		proposed.WriteString("proposed:  " + p.ID + "  (" + p.Type + ")  " + path + "  " + p.Summary + "\n")
	}
	out, _, _ := jig(r.root, "", "knowledge", "proposed")
	if listed, _, _ := strings.Cut(out, "knowledge proposed:"); listed != strings.ToValidUTF8(proposed.String(), "\ufffd") || listed == "" {
		t.Errorf("Reel:\n%s\nJig:\n%s", proposed.String(), out)
	}
	var states []string
	for _, s := range knowledge.SourceStates(b) {
		states = append(states, s.State+" "+s.Doc+" "+s.Source)
	}
	out, _, _ = jig(r.root, "", "knowledge", "sources")
	var theirs []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 3 && f[2] == "->" {
			theirs = append(theirs, f[0]+" "+f[1]+" "+f[3])
		}
	}
	if !slices.Equal(states, theirs) || len(states) != 2 {
		t.Errorf("%q, Jig %q", states, theirs)
	}
}

func TestEveryDocumentOfThisRepositoryReadsBothWays(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	head, err := Head(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	b := baseAt(t, repo{t, root}, head)
	for _, f := range knowledge.Check(b, true) {
		if f.Level == knowledge.Failure {
			t.Errorf("%s: %s", f.Path, f.Message)
		}
	}
	byYAML, err := knowledge.Resolve(b, knowledge.Selectors{All: true})
	if err != nil || len(byYAML.Catalog) == 0 {
		t.Fatal(err)
	}
	byLine := b
	byLine.YAML = nil
	for _, s := range []knowledge.Selectors{{All: true}, {Files: []string{"domain/nodes/engine.go", "adapters/project/git/git.go", "cmd/reel/main.go"}}} {
		want, err := knowledge.Resolve(b, s)
		got, lineErr := knowledge.Resolve(byLine, s)
		if err != nil || lineErr != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%+v by lines, %+v by YAML", got, want)
		}
	}
}

func TestADecisionIsRefusedInJigsWords(t *testing.T) {
	t.Parallel()
	jig := runJig(t)
	r, b := jigProject(t, decidable())
	for _, c := range []struct {
		by   func() error
		args []string
	}{
		{func() error { _, err := knowledge.Accept(b, "nope"); return err }, []string{"accept", "nope"}},
		{func() error { _, err := knowledge.Accept(b, "a"); return err }, []string{"accept", "a"}},
		{func() error { _, err := knowledge.Accept(b, "convention-api"); return err }, []string{"accept", "convention-api"}},
		{func() error { _, _, err := knowledge.Reject(b, "adr-20260102-old"); return err }, []string{"reject", "adr-20260102-old"}},
		{func() error {
			_, err := knowledge.Supersede(b, "adr-20260102-old", "adr-20260102-old")
			return err
		}, []string{"supersede", "adr-20260102-old", "--by", "adr-20260102-old"}},
		{func() error { _, err := knowledge.Supersede(b, "feature-a", "adr-20260103-new"); return err },
			[]string{"supersede", "feature-a", "--by", "adr-20260103-new"}},
		{func() error { _, err := knowledge.Reviewed(b, "soon", "feature-a"); return err },
			[]string{"reviewed", "feature-a", "--date", "soon"}},
	} {
		err := c.by()
		_, stderr, failed := jig(r.root, "", append([]string{"knowledge"}, c.args...)...)
		if err == nil || !failed || stderr != "jig: error: "+err.Error()+"\n" {
			t.Errorf("%q: %v, Jig: %q", c.args, err, stderr)
		}
	}
}

// A set decided whole writes what Jig's commands write, one after another, and Jig finds nothing
// wrong with it.
func TestJigTakesASetReelWrites(t *testing.T) {
	t.Parallel()
	jig := runJig(t)
	ours, b := jigProject(t, decidable())
	theirs, _ := jigProject(t, decidable())
	var set []knowledge.Decision
	for _, mark := range []string{
		"accept features/a.md feature-a", "accept adr/20260101-d.md adr-20260101-d", "accept sources/style.md convention-style",
		"reject features/no.md feature-no", "reviewed sources/api.md convention-api",
	} {
		f := strings.Fields(mark)
		set = append(set, knowledge.Decision{Verdict: knowledge.Verdict(f[0]), Path: ".ai/knowledge/" + f[1], ID: f[2]})
	}
	edits, err := knowledge.Decide(b, "2026-01-02", set...)
	if err != nil {
		t.Fatal(err)
	}
	if broken := knowledge.Broken(b, b.With(edits), true); len(broken) != 0 {
		t.Fatal(broken)
	}
	for path, content := range edits {
		ours.write(path, string(content))
	}
	ours.commit()
	for _, args := range [][]string{
		{"accept", "feature-a", "adr-20260101-d", "convention-style"}, {"reject", "feature-no"},
		{"reviewed", "convention-api", "--date", "2026-01-02"},
	} {
		if _, stderr, failed := jig(theirs.root, "", append([]string{"knowledge"}, args...)...); failed {
			t.Fatalf("%q: %s", args, stderr)
		}
	}
	for path, content := range under(t, filepath.Join(theirs.root, ".ai", "knowledge"), ".ai/knowledge/") {
		// Jig's writer turns a CRLF line it replaces into a plain one, and this set touches none.
		if got, err := os.ReadFile(filepath.Join(ours.root, path)); err != nil || string(got) != content {
			t.Errorf("%s: %q, Jig writes %q", path, got, content)
		}
	}
	if len(edits) != 5 {
		t.Errorf("%d documents", len(edits))
	}
	if out, stderr, failed := jig(ours.root, "", "knowledge", "check"); failed {
		t.Errorf("jig knowledge check: %s%s", out, stderr)
	}
}
