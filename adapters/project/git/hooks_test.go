package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/process"
)

const hooksFile = "schema: 1\nafter:\n  merged:\n    - run: .reel/hooks/announce.sh\n      timeout: 30m\n      ask: true\n"

func TestTheScriptsComeFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, map[string]string{".reel/hooks.yaml": hooksFile, ".reel/hooks/announce.sh": "say\n", ".reel/hooks/lib/a": "a\n"})
	r.write(".reel/hooks/announce.sh", "edited\n")
	got, found, err := Source{}.Hooks(ctx, r.root, commit)
	if err != nil || !found || got.Digest == "" || len(got.Files) != 2 || string(got.Files[0].Content) != "say\n" || got.Files[0].Mode != "100644" {
		t.Fatalf("%+v %v %v", got, found, err)
	}
	if h := got.Hooks; len(h) != 1 || h[0].Run != ".reel/hooks/announce.sh" || h[0].Timeout != 30*time.Minute || !h[0].Ask {
		t.Errorf("the list is %+v", h)
	}
	both, at := newRepo(t, map[string]string{".reel/hooks.yaml": hooksFile + "  opened:\n    - run: .reel/hooks/announce.sh\n", ".reel/hooks/announce.sh": "say\n"})
	got, found, err = Source{}.Hooks(ctx, both.root, at)
	if h := got.Hooks; err != nil || !found || len(h) != 2 || h[0].Moment != hooks.Merged || h[1].Moment != hooks.Opened {
		t.Errorf("under both moments: %+v %v %v", h, found, err)
	}
	bare, first := newRepo(t, map[string]string{".reel/hooks/announce.sh": "say\n"})
	if _, found, err := (Source{}).Hooks(ctx, bare.root, first); err != nil || found {
		t.Errorf("without the list: %v, %v", found, err)
	}
	for name, content := range map[string]string{
		"an unknown key":   "schema: 1\nafter:\n  merged:\n    - run: .reel/hooks/announce.sh\n      when: always\n",
		"an unknown part":  "schema: 1\nbefore: {}\n",
		"a null":           "schema: 1\nafter:\n",
		"nothing":          "",
		"not a list":       "schema: 1\nafter:\n  merged: announce.sh\n",
		"a second file":    "schema: 1\n---\nschema: 1\n",
		"another moment":   "schema: 1\nafter:\n  closed: []\n",
		"a missing script": hooksFile,
	} {
		bad, commit := newRepo(t, map[string]string{".reel/hooks.yaml": content})
		if _, _, err := (Source{}).Hooks(ctx, bad.root, commit); !errors.Is(err, hooks.ErrInvalid) || !strings.Contains(err.Error(), ".reel/hooks") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Links would run what nobody was shown, and they stop no run of the project either.
func TestALinkAmongTheScriptsIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "announce.sh"), []byte("say\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{
		".reel/hooks.yaml": filepath.Join(outside, "announce.sh"), ".reel/hooks/announce.sh": filepath.Join(outside, "announce.sh"),
		".reel/hooks": outside,
	} {
		files := map[string]string{"a": "a\n"}
		if link != ".reel/hooks.yaml" {
			files[".reel/hooks.yaml"] = hooksFile
		}
		r, _ := newRepo(t, files)
		path := filepath.Join(r.root, link)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.Symlink(to, path)); err != nil {
			t.Fatal(err)
		}
		commit := r.commit()
		if _, _, err := (Source{}).Hooks(ctx, r.root, commit); !errors.Is(err, hooks.ErrInvalid) {
			t.Errorf("%s: %v", link, err)
		}
		if _, err := (Source{}).Process(ctx, r.root, commit); err != nil {
			t.Errorf("%s stops the runs: %v", link, err)
		}
	}
}

// The scripts and their list are no part of the process: neither they nor a fault in them stops a
// run, while a name that only looks like theirs is still told.
func TestTheScriptsLeaveTheProcessReadable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, files := range []map[string]string{
		{".reel/hooks.yaml": hooksFile, ".reel/hooks/announce.sh": "say\n"},
		{".reel/hooks.yaml": "{{ not yaml", ".reel/hooks/lib/x.yaml": "\x00"},
	} {
		r, commit := newRepo(t, files)
		if _, err := (Source{}).Process(ctx, r.root, commit); err != nil {
			t.Error(err)
		}
	}
	for _, near := range []string{".reel/hooks.yml", ".reel/Hooks.yaml", ".reel/Hooks/announce.sh", ".reel/hook/announce.sh"} {
		r, commit := newRepo(t, map[string]string{near: "say\n"})
		if _, err := (Source{}).Process(ctx, r.root, commit); !errors.Is(err, process.ErrInvalid) {
			t.Errorf("%s is ignored without a word: %v", near, err)
		}
	}
}
