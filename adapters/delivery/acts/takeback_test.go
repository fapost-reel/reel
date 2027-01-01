package acts_test

import (
	"cmp"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/acts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// checkout stands for the side of the forge that reads the folder: only whether it has an origin. Every
// other call of the publisher panics: nothing of them is to be asked.
type checkout struct {
	lead.Publisher
	origin bool
}

func (c *checkout) HasOrigin(context.Context, string) (bool, error) { return c.origin, nil }

// server stands for the forge. It panics at every call that taking a connection back has no use for.
type server struct {
	lead.Connector
	// presses are those that reached it, as which account, and inside how many are there now.
	presses, inside atomic.Int64
	account         string
	at              func() error
	// asked counts every call that would go to the forge, whatever it asks.
	asked atomic.Int64
	// remote is what the forge holds of the branch, none where it is not said, and why why it cannot be
	// asked.
	remote forge.Held
	why    error
}

func (s *server) BranchSent(context.Context, string, string, string, string) forge.Sent {
	s.asked.Add(1)
	return forge.Sent{Remote: cmp.Or(s.remote, forge.HeldNone), Pull: forge.PullNone}
}

func (s *server) Reachable(context.Context, string, string) error { return s.why }

func (s *server) Attached(context.Context, string, string) (bool, error) {
	s.asked.Add(1)
	return false, nil
}

func (s *server) TakeBack(_ context.Context, _, account, _ string, _ forge.Taken) error {
	s.asked.Add(1)
	s.presses.Add(1)
	if s.inside.Add(1) > 1 {
		return errors.New("two presses are at the forge at once")
	}
	defer s.inside.Add(-1)
	s.account = account
	if s.at != nil {
		return s.at()
	}
	return nil
}

type fresh struct {
	lead.Bases
	server *server
}

func (f fresh) Fresh(context.Context, string, string) (string, error) {
	f.server.asked.Add(1)
	return strings.Repeat("a", 40), nil
}

type taking struct {
	*fixture
	git          *folder
	root, commit string
	checkout     *checkout
	server       *server
}

// takingBack is a connected folder whose presses go to a real leader over the folder's real git.
func takingBack(t *testing.T) taking {
	t.Helper()
	f, git, root, seen := connecting(t)
	w := taking{fixture: f, git: git, root: root, checkout: &checkout{}, server: &server{}}
	leader := &lead.Leader{Engine: f.engine, Folder: git, Publisher: w.checkout, Connector: w.server, Bases: fresh{server: w.server}}
	f.acts.Sender, f.acts.Places = leader, leader
	done, err := f.acts.Connect(f.ctx, "", root, asShown(seen))
	f.must(err)
	w.commit = done.Branch.Commit
	return w
}

func (w taking) press(ctx context.Context) error {
	return w.acts.TakeBack(ctx, "", w.root, "", forge.Taken{Commit: w.commit})
}

// left holds that the branch and the folder's place on the list are as the press found them.
func (w taking) left() {
	w.Helper()
	if branches(w.T, w.root) != "refs/heads/reel/attach" || len(w.connections()) != 1 {
		w.Errorf("not left: %q %+v", branches(w.T, w.root), w.connections())
	}
}

func (w taking) gone() {
	w.Helper()
	if branches(w.T, w.root) != "" || len(w.connections()) != 0 {
		w.Errorf("not gone: %q %+v", branches(w.T, w.root), w.connections())
	}
}

// The owner's case: no origin, the branch made, the folder forgotten, and no way out of the page.
func TestAForgottenConnectionIsTakenBackWithoutAskingAForge(t *testing.T) {
	w := takingBack(t)
	w.must(w.acts.ForgetConnection(w.ctx, w.root))
	w.must(w.press(w.ctx))
	w.gone()
	if got := w.server.asked.Load(); got != 0 {
		t.Errorf("a forge was asked %d times", got)
	}
	seen, err := w.acts.Look(w.ctx, "", w.root, nil)
	w.must(err)
	if seen.Plan == nil || seen.Branch.State != attach.BranchNone {
		t.Errorf("not as before: %+v", seen)
	}
}

func TestTwoPressesTakeAConnectionBackOneAfterTheOther(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := w.press(w.ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	w.gone()
}

func TestNoOtherPressOnTheFolderRunsBesideTakingBack(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	sent := make(chan error, 1)
	w.server.at = func() error {
		// Refused at once, and not made to wait: the press holds the folder.
		var why acts.Refusal
		if _, err := w.acts.Connect(w.ctx, "", w.root, acts.Shown{}); !errors.As(err, &why) {
			t.Errorf("connected beside it: %v", err)
		}
		if err := w.acts.ForgetConnection(w.ctx, w.root); !errors.As(err, &why) {
			t.Errorf("forgotten beside it: %v", err)
		}
		// A sending of the branch waits for the press, and then finds none.
		go func() {
			_, err := w.acts.SendConnection(w.ctx, "", w.root, "", w.commit)
			sent <- err
		}()
		return nil
	}
	w.must(w.press(w.ctx))
	w.gone()
	if err := <-sent; !errors.Is(err, nodes.ErrRefused) || !errors.Is(err, nodes.ErrUntrusted) {
		t.Errorf("sent beside it: %v", err)
	}
}

func TestAListedProjectStaysAndIsTakenBackAsItsAccount(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	_, err := w.acts.AddProject(w.ctx, "", w.root)
	w.must(err)
	w.must(w.engine.KeepConnection(w.ctx, w.root, "ada"))
	w.must(w.acts.TakeBack(w.ctx, "", w.root, "somebody-else", forge.Taken{Commit: w.commit}))
	if w.server.account != "ada" || w.projects() != 2 || branches(t, w.root) != "" {
		t.Errorf("%q %d %q", w.server.account, w.projects(), branches(t, w.root))
	}
}

func TestNothingIsAskedOfAForgeForABranchThatCannotBeRemovedHere(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	gitIn(t, w.root, "checkout", "-q", attach.AttachBranch)
	if err := w.press(w.ctx); !errors.Is(err, attach.ErrRefused) {
		t.Errorf("checked out: %v", err)
	}
	gitIn(t, w.root, "checkout", "-q", "main")
	if err := w.acts.TakeBack(w.ctx, "", w.root, "", forge.Taken{Commit: gitIn(t, w.root, "rev-parse", "main")}); err == nil {
		t.Error("another commit than the one shown")
	}
	w.engine.Drain("Reel is about to switch builds")
	if err := w.press(w.ctx); !errors.Is(err, nodes.ErrShut) {
		t.Errorf("draining: %v", err)
	}
	w.left()
	if w.server.presses.Load() != 0 {
		t.Error("the forge was asked")
	}
}

// The server is clean by then: what stays here says why, and a repeat finishes.
func TestABranchThatCannotBeRemovedAfterTheServerIsCleanIsFinishedByARepeat(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	w.server.at = func() error { gitIn(t, w.root, "checkout", "-q", attach.AttachBranch); return nil }
	err := w.press(w.ctx)
	if err == nil || !strings.Contains(err.Error(), "checked out") || strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("%v", err)
	}
	w.left()
	w.server.at = nil
	gitIn(t, w.root, "checkout", "-q", "main")
	w.must(w.press(w.ctx))
	w.gone()
}

// records fails every write while broken is set.
type records struct {
	nodes.Store
	broken *atomic.Bool
}

func (r records) Write(ctx context.Context, do func(nodes.Tx) error) error {
	if r.broken.Load() {
		return errors.New("the disk is full")
	}
	return r.Store.Write(ctx, do)
}

func TestARepeatDropsTheNoteThatTheRecordsDidNotTake(t *testing.T) {
	w := takingBack(t)
	broken := &atomic.Bool{}
	w.engine.Store = records{w.engine.Store, broken}
	broken.Store(true)
	if err := w.press(w.ctx); err == nil || !strings.Contains(err.Error(), "disk is full") {
		t.Errorf("%v", err)
	}
	if branches(t, w.root) != "" || len(w.connections()) != 1 {
		t.Fatalf("%q %+v", branches(t, w.root), w.connections())
	}
	broken.Store(false)
	w.must(w.press(w.ctx))
	w.gone()
}

// A folder whose branch was removed by hand may be on a newer attempt, whose documents are kept.
func TestANewerAttemptKeepsItsDocuments(t *testing.T) {
	w := takingBack(t)
	gitIn(t, w.root, "branch", "-q", "-D", attach.AttachBranch)
	w.must(w.engine.KeepReading(w.ctx, w.root, "", []byte("{}")))
	w.must(w.press(w.ctx))
	if all := w.connections(); len(all) != 1 || !all[0].Proposed {
		t.Errorf("%+v", all)
	}
}

func TestAPageThatGoesAwayDoesNotEndTakingBack(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	ctx, leave := context.WithCancel(w.ctx)
	w.server.at = func() error { leave(); return nil }
	w.must(w.press(ctx))
	w.gone()
}

func TestARepositoryWithNoCommitIsNotAdded(t *testing.T) {
	f := newFixture(t)
	git := &folder{}
	f.acts.Folder = git
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "main")
	var why acts.Refusal
	if _, err := f.acts.AddProject(f.ctx, "", root); !errors.As(err, &why) || !strings.Contains(err.Error(), "has no commit yet") || f.projects() != 1 {
		t.Errorf("added: %v %d", err, f.projects())
	}
	seen, err := f.acts.Look(f.ctx, "", root, nil)
	f.must(err)
	if !errors.Is(seen.Why, attach.ErrNoCommit) || seen.Plan != nil {
		t.Errorf("looked at: %+v", seen)
	}
	f.must(f.engine.SetTrust(f.ctx, "", root, true))
	before := len(f.connections())
	if _, err := f.acts.Connect(f.ctx, "", root, acts.Shown{}); err == nil || !strings.Contains(err.Error(), "has no commit yet") || len(f.connections()) != before {
		t.Errorf("connected: %v", err)
	}
	// Git is not asked of a folder that is held off it.
	git.held = errors.New("git is held off the project")
	f.must(os.WriteFile(root+"/kept", nil, 0o644))
	_, err = f.acts.AddProject(f.ctx, "", root)
	f.must(err)
}

// With the branch gone here nothing says which commit was Reel's: what is on the server stays.
func TestABranchGoneHereLeavesTheOneOnTheServer(t *testing.T) {
	w := takingBack(t)
	w.checkout.origin = true
	gitIn(t, w.root, "branch", "-q", "-D", attach.AttachBranch)
	for held, words := range map[forge.Held]string{
		forge.HeldOurs:    "the one on the server is left",
		forge.HeldOther:   "the one on the server is left",
		forge.HeldUnknown: "The forge was not reached",
	} {
		w.server.remote, w.server.why = held, nil
		if held == forge.HeldUnknown {
			w.server.why = errors.New("The forge was not reached")
		}
		if err := w.press(w.ctx); err == nil || !strings.Contains(err.Error(), words) || len(w.connections()) != 1 {
			t.Errorf("%s: %v %+v", held, err, w.connections())
		}
	}
	// The forge answers, and git of the server does not.
	w.server.remote, w.server.why = forge.HeldUnknown, nil
	if err := w.press(w.ctx); err == nil || !strings.Contains(err.Error(), "did not say") {
		t.Errorf("a silent server: %v", err)
	}
	w.server.remote, w.server.why = forge.HeldNone, nil
	w.must(w.press(w.ctx))
	w.gone()
	if w.server.presses.Load() != 0 {
		t.Error("something was removed on the server")
	}
}
