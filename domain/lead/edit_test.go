package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/fapost-reel/reel/domain/knowledge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
)

// key is what FindSecrets takes for a token.
var key = "ghp_" + strings.Repeat("a1B2", 9)

// A private key as a document may show its form, and the lines of a real one.
var (
	keyHead, keyFoot = "-----BEGIN " + "PRIVATE KEY-----\n", "-----END " + "PRIVATE KEY-----\n"
	keyForm          = keyHead + "...\n" + keyFoot
	keyLines         = strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQ", 2) + "\n"
)

// newEditing is the world of the decisions with two documents in force: one with an id, and the rules,
// which have none. The first tells of a key already, and of the form of another.
func newEditing(t *testing.T) *deciding {
	t.Helper()
	w := newDeciding(t)
	w.pub.docs[base][docs+"on.md"] = document("on", "feature", "active") + "\nA token looks like " + key + ".\n" + keyForm
	return w
}

// edit is a person's new text of a document, as it was read.
func (w *deciding) edit(name, text string) knowledge.Decision {
	w.t.Helper()
	read, err := w.leader().ReadKnowledge(w.ctx, w.project)
	w.must(err)
	out := knowledge.Decision{Verdict: knowledge.Edited, Path: docs + name + ".md", Shown: knowledge.Shown(read.Base, docs+name+".md"), Text: text}
	if name != "RULES" {
		out.ID = name
	}
	return out
}

func (w *deciding) sendEdit(d ...knowledge.Decision) (nodes.FileChange, error) {
	return w.leader().SendDecisions(w.ctx, w.project, d)
}

// "This Mac" calls an edit under way a document, and not decisions.
func TestAnEditUnderWayIsCalledADocument(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newEditing(t)
		w.reach(reach.Merge)
		l := w.leader()
		s := w.overheard(l)
		l.Publisher = watchedPublisher{l.Publisher, s}
		stop := run(w.world, l)
		defer stop()
		_, err := w.sendEdit(w.edit("on", "# New\n"))
		w.must(err)
		settle()
		for _, step := range []string{"push", "merge"} {
			if got := s.of(step); len(got) != 1 || got[0].What != "a document of knowledge" {
				t.Errorf("%s: %+v", step, got)
			}
		}
	})
}

// One press sends one document, as far as the level and no further, and both the commit and the pull
// request name it and say none of its words.
func TestAnEditGoesAlone(t *testing.T) {
	for name, called := range map[string]string{"on": "on", "RULES": "RULES.md"} {
		synctest.Test(t, func(t *testing.T) {
			w := newEditing(t)
			w.reach(reach.PullRequest)
			stop := w.daemon()
			defer stop()
			sent, err := w.sendEdit(w.edit(name, "# New\n\nCloses #7 for @team.\n"))
			w.must(err)
			settle()
			if got := w.change(sent.ID); got.State != nodes.ChangeOpened || len(w.merges()) != 0 {
				t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
			}
			c := w.pub.built[0]
			if len(c.Files) != 1 || c.Files[0].Path != docs+name+".md" || !strings.HasSuffix(string(c.Files[0].After), "# New\n\nCloses #7 for @team.\n") {
				t.Errorf("%+v", c.Files)
			}
			pull := w.pub.opened[0]
			if c.Message != "Edit knowledge: "+called+"\n" || pull.Title != "Edit knowledge: "+called ||
				!strings.Contains(pull.Body, "- edit: `"+called+"` in `"+docs+name+".md`\n") || strings.Contains(pull.Body, "Closes") {
				t.Errorf("%q, %q\n%s", c.Message, pull.Title, pull.Body)
			}
		})
	}
	w := newEditing(t)
	for name, with := range map[string]knowledge.Decision{"a verdict": w.shown("accept a")[0], "another edit": w.edit("RULES", "# R2\n")} {
		if _, err := w.sendEdit(w.edit("on", "new\n"), with); !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), "alone") {
			t.Errorf("with %s: %v", name, err)
		}
	}
	if len(w.sets()) != 0 || len(w.pub.built) != 0 {
		t.Errorf("recorded %d, built %d", len(w.sets()), len(w.pub.built))
	}
}

// A file whose name could call somebody or close an issue is counted and not named in a title.
func TestAnEditOfADocumentWithoutAnIDIsCounted(t *testing.T) {
	w := newEditing(t)
	path := docs + "fixes #7.md"
	w.pub.docs[base][path] = "---\ntype: feature\nstatus: active\n---\nbody\n"
	read, err := w.leader().ReadKnowledge(w.ctx, w.project)
	w.must(err)
	_, err = w.sendEdit(knowledge.Decision{Verdict: knowledge.Edited, Path: path, Shown: knowledge.Shown(read.Base, path), Text: "new\n"})
	w.must(err)
	if got := w.pub.built[0].Message; got != "Edit knowledge: 1 document\n" {
		t.Errorf("%q", got)
	}
}

// Somebody else's text is never written over: neither when the edit is sent nor right before its merge,
// and a document without an id is named by its file.
func TestAnEditOverAnotherTextIsNotMade(t *testing.T) {
	for name, called := range map[string]string{"on": "on", "RULES": "RULES.md"} {
		theirs := map[string]string{docs + name + ".md": document("on", "feature", "active") + "theirs\n"}
		w := newEditing(t)
		mine := w.edit(name, "new\n")
		w.main(theirs)
		var said *lead.MovedError
		if _, err := w.sendEdit(mine); !errors.As(err, &said) || !slices.Equal(said.IDs, []string{called}) || len(w.sets()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
		synctest.Test(t, func(t *testing.T) {
			w := newEditing(t)
			sent, err := w.sendEdit(w.edit(name, "new\n"))
			w.must(err)
			w.main(theirs)
			stop := w.daemon()
			defer stop()
			settle()
			if got := w.change(sent.ID); got.State != nodes.ChangeOpened || !strings.HasSuffix(got.Reason, "so it was not merged: "+called) || len(w.merges()) != 0 {
				t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
			}
		})
	}
}

// An earlier edit holds the document by its file where it has no id, and what is under way is called an
// edit.
func TestAnEditHoldsItsDocument(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newEditing(t)
		w.reach(reach.PullRequest)
		first, err := w.sendEdit(w.edit("RULES", "# R2\n"))
		w.must(err)
		read, err := w.leader().ReadKnowledge(w.ctx, w.project)
		w.must(err)
		if want := "the last edit of a document is still under way"; read.Why != want {
			t.Errorf("%q", read.Why)
		}
		if _, err := w.sendEdit(w.edit("on", "new\n")); err == nil || !strings.Contains(err.Error(), "the last edit of a document is still under way") {
			t.Errorf("%v", err)
		}
		stop := w.daemon()
		defer stop()
		settle()
		again := w.edit("RULES", "# R3\n")
		if _, err := w.sendEdit(again); heldIDs(err) != "RULES.md" {
			t.Errorf("%v", err)
		}
		again.Again = first.ID
		if _, err := w.sendEdit(again); err != nil {
			t.Errorf("anew: %v", err)
		}
	})
}

// A key in a line the edit adds stops it before a commit is made; one the document had already forbids
// nothing.
func TestAnEditSendsNoKey(t *testing.T) {
	old := "\nA token looks like " + key + ".\n"
	for name, c := range map[string]struct{ text, kind string }{
		"the old one alone":                 {"Another word.\n" + old + keyForm, ""},
		"a new one":                         {"body\n" + old + "ours: ghp_" + strings.Repeat("c3D4", 9) + "\n", "GitHub token"},
		"the old one in a new line":         {"body\n\nA token is " + key + ".\n", "GitHub token"},
		"a private key in its form's place": {"body\n" + old + keyHead + keyLines + keyFoot, "private key"},
	} {
		w := newEditing(t)
		_, err := w.sendEdit(w.edit("on", c.text))
		if c.kind == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), c.kind) || strings.Contains(err.Error(), "ghp_") || strings.Contains(err.Error(), "MIIE") || len(w.sets()) != 0 || len(w.pub.built) != 0 {
			t.Errorf("%s: %v, recorded %d, built %d", name, err, len(w.sets()), len(w.pub.built))
		}
	}
}

// A link that leads nowhere stops an edit, at the press and right before the merge.
func TestAnEditThatBreaksALinkIsNotMade(t *testing.T) {
	w := newEditing(t)
	_, err := w.sendEdit(w.edit("on", "See [it](gone.md).\n"))
	if !errors.Is(err, knowledge.ErrInvalid) || !strings.Contains(err.Error(), "the edit would break the knowledge: ") || !strings.Contains(err.Error(), "gone.md") || len(w.sets()) != 0 {
		t.Errorf("%v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		w := newEditing(t)
		sent, err := w.sendEdit(w.edit("on", "See [it](b.md).\n"))
		w.must(err)
		w.main(map[string]string{docs + "b.md": ""})
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, "the edit would break the knowledge") || len(w.merges()) != 0 {
			t.Errorf("%s: %q, merged %q", got.State, got.Reason, w.merges())
		}
	})
}

// The record does not keep the text beside the file it made, and what is built from it after a restart
// is the same commit, which goes on to the merge.
func TestAnEditGoesOnAfterARestart(t *testing.T) {
	for _, at := range []string{"push", "open", "merge"} {
		synctest.Test(t, func(t *testing.T) {
			w := newEditing(t)
			sent, err := w.sendEdit(w.edit("RULES", "# R2\n"))
			w.must(err)
			if kept := w.change(sent.ID); kept.Decisions[0].Text != "" || string(kept.Files[0].After) != "# R2\n" {
				t.Errorf("%+v", kept)
			}
			dying := &mortal{Store: w.store}
			l := w.leader()
			l.Engine = w.engine(dying)
			l.Engine.Source = knowing{w.source, w.pub}
			w.pub.after = func(step string) {
				if step == at {
					dying.kill()
				}
			}
			w.outbox.merging = func() {
				if at == "merge" {
					dying.kill()
				}
			}
			stop := run(w.world, l)
			settle()
			stop()
			if got := w.change(sent.ID); !got.State.UnderWay() {
				t.Fatalf("%s: %s already", at, got.State)
			}
			w.pub.after, w.outbox.merging = nil, nil
			stop = w.daemon()
			defer stop()
			settle()
			if got := w.change(sent.ID); got.State != nodes.ChangeMerged || got.Commit != sent.Commit || len(w.pub.pulls) > 1 {
				t.Errorf("%s: %s: %q, %s", at, got.State, got.Reason, got.Commit)
			}
		})
	}
}
