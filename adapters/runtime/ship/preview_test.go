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
			r.Inputs[3].Content = []byte("---\nresult: passed\n---\nOther tests pass.\n")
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
