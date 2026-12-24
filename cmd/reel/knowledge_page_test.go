package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type shownDocuments struct {
	Error, Why string
	Stale      bool
	Docs       []struct {
		ID, Path, Shown, Text, Linked, Old string
		HadOld                             bool
		Verdicts                           []string
	}
}

func (v *visitor) documents(at string) (out shownDocuments) {
	v.t.Helper()
	res, err := v.client.Get(v.origin + at + "/knowledge/documents")
	if err != nil {
		v.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != http.StatusOK || out.Error != "" || out.Why != "" || out.Stale {
		v.t.Fatalf("%d %v %+v", res.StatusCode, err, out)
	}
	return out
}

// marks is what the page sends of the documents it was answered with: each one as it came.
func (s shownDocuments) marks(t *testing.T, verdicts map[string]string) map[string]any {
	t.Helper()
	var out []map[string]any
	for _, d := range s.Docs {
		if v, ok := verdicts[d.ID]; ok {
			if !slices.Contains(d.Verdicts, v) {
				t.Fatalf("%s offers %q, not %s", d.ID, d.Verdicts, v)
			}
			out = append(out, map[string]any{"id": d.ID, "path": d.Path, "verdict": v, "shown": d.Shown, "again": false})
		}
	}
	if len(out) != len(verdicts) {
		t.Fatalf("%d of %v in %+v", len(out), verdicts, s.Docs)
	}
	return map[string]any{"decisions": out}
}

// The marks of the page reach the merge through the daemon, git and the database, and a text that
// moved between the reading and the sending comes back as changed with nothing sent.
func TestTheKnowledgePageTakesDecisionsToAMerge(t *testing.T) {
	t.Parallel()
	repo := newRepository(t)
	doc := func(status string, more ...string) string {
		return "---\n" + strings.Join(append([]string{"status: " + status, "summary: S.", "domains: [core]"}, more...), "\n") + "\n---\nbody\n"
	}
	proposal := func(id string) string { return doc("proposed", "id: "+id, "type: feature") }
	file := func(name string) string { return filepath.Join(repo.path, filepath.FromSlash(name)) }
	push := func(message string) {
		gitOut(t, repo.path, nil, "add", "-A")
		gitOut(t, repo.path, signed, "commit", "-qm", message)
		gitOut(t, repo.path, nil, "push", "-q", repo.bare, "main")
	}
	const linked = ".ai/knowledge/conventions/api.md"
	put(t, file("docs/api.md"), "pages of 100\n")
	push("the file")
	approved := strings.TrimSpace(gitOut(t, repo.path, nil, "rev-parse", "HEAD:docs/api.md"))
	put(t, file(linked), doc("active", "id: convention-api", "type: convention", "source: docs/api.md", "source_hash: "+approved))
	put(t, file("docs/api.md"), "pages of 50\n")
	put(t, file(".ai/knowledge/features/a.md"), proposal("feature-a"))
	put(t, file(".ai/knowledge/features/b.md"), proposal("feature-b"))
	push("proposals")

	v, forge := daemonWithForge(t, repo)
	at := strings.TrimSuffix(v.post("/", "/projects", map[string]string{"path": repo.path}).url, "/settings")
	page := at + "/knowledge"
	set := func() (out struct{ State, Reason string }) {
		t.Helper()
		if err := json.Unmarshal(v.get(page).Props["set"], &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	read := v.documents(at)
	if len(read.Docs) != 3 || read.Docs[2].Linked != "pages of 50\n" || read.Docs[2].Old != "pages of 100\n" || !read.Docs[2].HadOld || read.Docs[0].Text != proposal("feature-a") {
		t.Fatalf("%+v", read.Docs)
	}
	v.post(page, page+"/decisions", read.marks(t, map[string]string{"feature-a": "accept", "convention-api": "reviewed"}))
	for deadline := time.Now().Add(90 * time.Second); set().State != "merged"; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never merged: %+v", set())
		}
	}
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:.ai/knowledge/features/a.md"); sent != doc("active", "id: feature-a", "type: feature") {
		t.Errorf("sent %q", sent)
	}
	now := strings.TrimSpace(gitOut(t, repo.bare, nil, "rev-parse", "main:docs/api.md"))
	if sent := gitOut(t, repo.bare, nil, "cat-file", "blob", "main:"+linked); !strings.Contains(sent, "source_hash: "+now) {
		t.Errorf("sent %q", sent)
	}

	read = v.documents(at)
	marks := read.marks(t, map[string]string{"feature-b": "accept"})
	gitOut(t, repo.path, nil, "pull", "-q", repo.bare, "main")
	put(t, file(".ai/knowledge/features/b.md"), proposal("feature-b")+"more\n")
	push("more")
	_, refused := v.submit(page, page+"/decisions", marks)
	if refused["changed"] != "feature-b" || len(refused) != 1 {
		t.Errorf("%v", refused)
	}
	if merged, _ := forge.merges(); len(merged) != 1 || len(forge.pulls()) != 1 || set().State != "merged" {
		t.Errorf("merged %v, pulls %+v, %+v", merged, forge.pulls(), set())
	}
}
