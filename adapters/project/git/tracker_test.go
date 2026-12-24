package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/tracker"
)

const trackerFile = "---\ncommand: [tracker-mcp]\ntools: [get_issue]\n---\nRead it.\n"

// The command it names is started, so only what is committed counts: the agent of a manual run works
// in the checkout.
func TestTheTrackersFileComesFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, map[string]string{".reel/tracker.md": trackerFile})
	r.write(".reel/tracker.md", strings.Replace(trackerFile, "tracker-mcp", "other", 1))
	got, found, err := Source{}.Tracker(ctx, r.root, commit)
	if err != nil || !found || len(got.Command) != 1 || got.Command[0] != "tracker-mcp" || got.Instruction != "Read it." {
		t.Errorf("%+v %v %v", got, found, err)
	}
	bare, first := newRepo(t, map[string]string{"a": "a\n"})
	if _, found, err := (Source{}).Tracker(ctx, bare.root, first); err != nil || found {
		t.Errorf("without the file: %v, %v", found, err)
	}
	bad, commit := newRepo(t, map[string]string{".reel/tracker.md": "Read it.\n"})
	if _, _, err := (Source{}).Tracker(ctx, bad.root, commit); !errors.Is(err, tracker.ErrInvalid) {
		t.Errorf("a file that is none: %v", err)
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "tracker.md"), []byte(trackerFile), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{".reel/tracker.md": filepath.Join(outside, "tracker.md"), ".reel": outside} {
		r, _ := newRepo(t, map[string]string{"a": "a\n"})
		path := filepath.Join(r.root, link)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.Symlink(to, path)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := (Source{}).Tracker(ctx, r.root, r.commit()); !errors.Is(err, tracker.ErrInvalid) || !strings.Contains(err.Error(), link) {
			t.Errorf("%s: %v", link, err)
		}
	}
}

// The file stands in Reel's folder beside the process, which must still be read.
func TestTheTrackersFileLeavesTheProcessReadable(t *testing.T) {
	t.Parallel()
	r, commit := newRepo(t, map[string]string{".reel/tracker.md": trackerFile})
	if _, err := (Source{}).Process(context.Background(), r.root, commit); err != nil {
		t.Error(err)
	}
}
