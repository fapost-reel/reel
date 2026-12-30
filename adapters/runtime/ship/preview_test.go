package ship

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/reach"
)

// noted is a run whose consolidation added knowledge, and a file no verified change holds.
func (w *world) noted() executors.Request {
	w.t.Helper()
	change := w.implement()
	write(w.t, w.node, ".ai/knowledge/new.md", "new\n")
	write(w.t, w.node, "coverage.out", "junk\n")
	return w.request(change, w.snapshot("Noted."))
}

func preview(t *testing.T, w *world, req executors.Request) forge.Preview {
	t.Helper()
	p, err := w.ship.Preview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Digest) != 64 {
		t.Fatalf("digest %q", p.Digest)
	}
	return p
}

// changed are the files a commit of a repository changes.
func changed(t *testing.T, dir, base, commit string) []string {
	t.Helper()
	return strings.Split(strings.TrimRight(git(t, dir, "diff-tree", "-r", "-z", "--no-renames", "--name-only", base, commit), "\x00"), "\x00")
}

func TestWhatIsShownIsSent(t *testing.T) {
	t.Parallel()

	t.Run("word for word", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.noted()
		// An attempt of the same name is running.
		running := filepath.Join(w.ship.Data, "ship", req.Attempt)
		if err := os.MkdirAll(running, 0o700); err != nil {
			t.Fatal(err)
		}
		person, origin := files(t, w.person), files(t, w.origin)
		shown := preview(t, w, req)
		if !maps.Equal(files(t, w.person), person) || !maps.Equal(files(t, w.origin), origin) || len(w.forge.opened) != 0 {
			t.Error("a preview changed something")
		}
		if left, err := os.ReadDir(filepath.Dir(running)); err != nil || len(left) != 1 || left[0].Name() != req.Attempt {
			t.Errorf("left %v %v", left, err)
		}
		if again := preview(t, w, req); !reflect.DeepEqual(again, shown) {
			t.Errorf("twice:\n%+v\n%+v", shown, again)
		}
		unnamed := req
		unnamed.Run.Reach = reach.PullRequest
		if got := preview(t, w, unnamed); got.Digest != shown.Digest {
			t.Error("the default level has another digest than its name")
		}
		if err := os.Remove(running); err != nil {
			t.Fatal(err)
		}

		req.Run.Shown = shown.Digest
		result, _ := run(t, w.ship, req)
		pr := completed(t, result)
		opened := w.forge.opened[0]
		if shown.Title != opened.Title || shown.Body != opened.Body || shown.Branch != opened.Head ||
			shown.Commit != w.onOrigin() || shown.Repository != "github.com/owner/name" || shown.Account != "ada" {
			t.Errorf("shown %+v, sent %+v as %s", shown, opened, pr.Commit)
		}
		if sent := changed(t, w.origin, w.base, pr.Commit); !slices.Equal(shown.Files, sent) || !slices.Contains(sent, "code.go") {
			t.Errorf("files %q, sent %q", shown.Files, sent)
		}
		if !slices.Equal(shown.LeftOut, pr.LeftOut) || !slices.Equal(shown.LeftOut, []string{"coverage.out"}) {
			t.Errorf("left out %q and %q", shown.LeftOut, pr.LeftOut)
		}
	})

	for name, alter := range map[string]func(*world, *executors.Request){
		"the title": func(_ *world, r *executors.Request) {
			r.Inputs[0].Content = []byte(strings.Replace(brief, "Add the thing", "Add another", 1))
		},
		"the text": func(_ *world, r *executors.Request) {
			r.Inputs[0].Content = []byte(strings.Replace(brief, "The thing is there.", "Another thing is there.", 1))
		},
		"the files": func(w *world, r *executors.Request) {
			write(w.t, w.node, "code.go", "package a\n\n// other\n")
			r.Inputs[2].Content = w.snapshot("Did the thing.")
			r.Inputs[4].Content = r.Inputs[2].Content
		},
		"what is left out": func(w *world, r *executors.Request) {
			write(w.t, w.node, "profile.out", "junk\n")
			r.Inputs[4].Content = w.snapshot("Noted.")
		},
		"the branch":  func(_ *world, r *executors.Request) { r.Run.ID = "01jrun0000abcdef99" },
		"the account": func(_ *world, r *executors.Request) { r.Run.Account = "eve" },
		"the name":    func(w *world, _ *executors.Request) { git(w.t, w.person, "config", "user.name", "Eve") },
		"the level":   func(_ *world, r *executors.Request) { r.Run.Reach = reach.Merge },
		"the repository": func(w *world, _ *executors.Request) {
			git(w.t, w.person, "remote", "set-url", "origin", "https://github.com/owner/other")
		},
	} {
		t.Run("another "+name+" than was shown", func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.noted()
			req.Run.Shown = preview(t, w, req).Digest
			alter(w, &req)
			result, _ := run(t, w.ship, req)
			failedAs(t, name, result, executors.Validation, "no longer what was shown")
			if git(t, w.origin, "for-each-ref", "refs/heads/reel") != "" || len(w.forge.opened) != 0 {
				t.Error("something was sent")
			}
		})
	}

	t.Run("a commit shows no pull request and nowhere to send", func(t *testing.T) {
		t.Parallel()
		w, req := local(t)
		shown := preview(t, w, req)
		if shown.Title != "" || shown.Body != "" || shown.Repository != "" || shown.Account != "" ||
			shown.Branch != branch || !slices.Equal(shown.Files, []string{"code.go"}) {
			t.Errorf("%+v", shown)
		}
		req.Run.Shown = shown.Digest
		git(t, w.person, "config", "user.name", "Eve")
		before := dotGit(t, w)
		refused, _ := run(t, w.ship, req)
		failedAs(t, "another name", refused, executors.Validation, "no longer what was shown")
		unchanged(t, w, before)

		git(t, w.person, "config", "user.name", "Ada Person")
		result, _ := run(t, w.ship, req)
		if pr := completed(t, result); pr.Commit != shown.Commit {
			t.Errorf("%+v", pr)
		}
	})

	t.Run("a branch shows no pull request", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		req.Run.Reach = reach.Branch
		shown := preview(t, w, req)
		if shown.Title != "" || shown.Body != "" || shown.Repository != "github.com/owner/name" || shown.Account != "ada" {
			t.Errorf("%+v", shown)
		}
		req.Run.Shown = shown.Digest
		result, _ := run(t, w.ship, req)
		completed(t, result)
	})

	t.Run("what would not be sent is not shown", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		req.Inputs[3].Content = []byte("---\nresult: failed\n---\nno\n")
		p, err := w.ship.Preview(context.Background(), req)
		if err == nil || executors.FailureOf(err).Kind != executors.Validation || p.Digest != "" {
			t.Errorf("%+v %v", p, err)
		}
	})
}

// written is the request with a person's words over the text of a preview.
func written(req executors.Request, over forge.Preview, title, text string) executors.Request {
	req.Run.Wording = &executors.Wording{Title: title, Text: text, Over: over.Own}
	return req
}

// A person's words go out as an agent's would, under Reel's last lines and the tracker's number, and
// what is shown of them is what is sent.
func TestAPersonsWordsAreShownAndSent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	req := w.noted()
	req.Run.Issue = "12"
	own := preview(t, w, req)
	if own.Reworded || len(own.Own) != 64 || own.Words.Title != "Add the thing" || strings.Contains(own.Words.Text, "Reel run") {
		t.Fatalf("%+v", own)
	}
	key := "ghp_" + strings.Repeat("a1", 20)
	words := written(req, own, "  Count\nit for @ada ",
		"Mine, closes #3 for @bob "+key+"\r\nRelease-Notes-Through: "+strings.Repeat("a", 40)+"\n```\nopen")
	shown := preview(t, w, words)
	if !shown.Reworded || shown.Own != own.Own || shown.Digest == own.Digest {
		t.Fatalf("%+v", shown)
	}
	if want := "Count it for @\u200bada (#12)"; shown.Title != want {
		t.Errorf("title %q, want %q", shown.Title, want)
	}
	if !strings.HasPrefix(shown.Body, "Mine, closes #\u200b3 for @\u200bbob ") || !strings.HasSuffix(shown.Body, "\n```\nopen\n```\n\nReel run 01jrun0000abcdef12\n") ||
		!strings.Contains(shown.Body, "\n> Release-Notes-Through:") || strings.Contains(shown.Body, key) {
		t.Errorf("body %q", shown.Body)
	}
	if strings.Contains(shown.Words.Title+shown.Words.Text, "\u200b") || shown.Words.Title != "Count it for @ada" {
		t.Errorf("words %+v", shown.Words)
	}
	// Saved again as they stand, they change nothing.
	again := preview(t, w, written(req, shown, shown.Words.Title, shown.Words.Text))
	if again.Title != shown.Title || again.Body != shown.Body || again.Commit != shown.Commit || again.Digest != shown.Digest {
		t.Errorf("a second pass changes it:\n%+v\n%+v", shown, again)
	}
	// Nor do Reel's own words, saved untouched.
	same := preview(t, w, written(req, own, own.Words.Title, own.Words.Text))
	if same.Title != own.Title || same.Body != own.Body || same.Commit != own.Commit || same.Digest != own.Digest {
		t.Errorf("Reel's own text changes:\n%+v\n%+v", own, same)
	}
	words.Run.Shown = shown.Digest
	result, _ := run(t, w.ship, words)
	sent := completed(t, result)
	opened := w.forge.opened[0]
	message := git(t, w.origin, "log", "-1", "--format=%B", sent.Commit)
	if opened.Title != shown.Title || opened.Body != shown.Body || sent.Commit != shown.Commit || !strings.HasPrefix(message, shown.Title+"\n") {
		t.Errorf("shown %q %q, sent %q %q %q", shown.Title, shown.Body, opened.Title, opened.Body, message)
	}
}

// Words stand for the text they were written over: when Reel has something else to say, its own text
// is shown again, and where no pull request is opened they are not used at all.
func TestWordsStandForTheirTextAlone(t *testing.T) {
	t.Parallel()
	for name, alter := range map[string]func(*world, *executors.Request){
		"a waiver": func(_ *world, r *executors.Request) { r.Run.Waived = []string{"hooks.ship a.sh: fine"} },
		"another report": func(w *world, r *executors.Request) {
			r.Inputs[4].Content = w.fromIndex("---\ngoal: \"Something else.\"\n---\n")
		},
		"a branch alone": func(_ *world, r *executors.Request) { r.Run.Reach = reach.Branch },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			req := w.simple()
			own := preview(t, w, req)
			words := written(req, own, "Mine", "Mine.")
			alter(w, &words)
			plain := words
			plain.Run.Wording = nil
			got, want := preview(t, w, words), preview(t, w, plain)
			if got.Reworded || !reflect.DeepEqual(got, want) {
				t.Errorf("%+v, want %+v", got, want)
			}
		})
	}
	t.Run("another account keeps them", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		req := w.simple()
		words := written(req, preview(t, w, req), "Mine", "Mine.")
		words.Run.Account = "eve"
		if got := preview(t, w, words); !got.Reworded || got.Title != "Mine" {
			t.Errorf("%+v", got)
		}
	})
}

// GitLab is sent a person's words broken, and they are read back as they were written.
func TestAPersonsWordsForGitLab(t *testing.T) {
	t.Parallel()
	g := newGitLab(t)
	write(t, g.node, "code.go", "package a\n\n// done\n")
	change := g.snapshot("Did.")
	req := g.world.request(change, change)
	req.Run.Reach, req.Run.Issue = reach.PullRequest, "7"
	shownFor := func(req executors.Request) forge.Preview {
		p, err := g.ship.Preview(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	own := shownFor(req)
	shown := shownFor(written(req, own, "Draft: the thing", "/merge\nCloses ABC-1, see !5\n"+strings.Repeat("é", 70_000)))
	if !shown.Reworded || strings.HasPrefix(shown.Title, "Draft:") || strings.HasPrefix(shown.Body, "/merge") ||
		utf8.RuneCountInString(shown.Body) > 60_000 || utf8.RuneCountInString(shown.Words.Text) > 60_000 {
		t.Fatalf("%q %d", shown.Title, utf8.RuneCountInString(shown.Body))
	}
	again := shownFor(written(req, shown, shown.Words.Title, shown.Words.Text))
	if again.Title != shown.Title || again.Commit != shown.Commit || !strings.HasPrefix(again.Body, shown.Body[:200]) {
		t.Errorf("%q %q", again.Title, again.Body[:200])
	}
}
