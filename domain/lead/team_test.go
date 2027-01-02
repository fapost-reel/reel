package lead_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

// publisher stands for the person's repository and the forge a change of the team's file goes to.
type publisher struct {
	mu sync.Mutex
	// files is the team's file at each commit; a commit that is not there has none.
	files map[string]string
	// docs are the other files of a commit by path, blobs those git keeps by their hash.
	docs   map[string]map[string]string
	blobs  map[string]string
	origin bool
	// repository is the one origin names.
	repository forge.Repository
	// kept and pushed are the branches of the person's repository and of the forge.
	kept, pushed map[string]string
	pulls        map[string]forge.PullRequest
	// ended are the branches whose pull request is over, with whether it was merged.
	ended map[string]bool
	// merged are the commits the default branch holds; endedAt is the commit the pull request of a
	// branch ended with, any where there is none.
	merged  map[string]bool
	endedAt map[string]string
	// into is the branch the merged pull request of a branch went into, not known where unset.
	into       map[string]string
	checkedOut string
	built      []nodes.Commit
	opened     []forge.NewPullRequest
	// merge is the merge of the outbox that takes a commit with no check.
	merge func(artifacts.PullRequestContent, bool) error
	// did names each step that took effect.
	did []string
	// fails is what a step fails with before it takes effect, by its name.
	fails map[string]error
	// before runs ahead of a step's question whether it may go on, after once it took effect.
	before, after func(step string)
}

func newPublisher() *publisher {
	return &publisher{files: map[string]string{}, origin: true, repository: forge.Repository{Host: "github.com", Owner: "acme", Name: "shop"}, kept: map[string]string{}, pushed: map[string]string{},
		pulls: map[string]forge.PullRequest{}, ended: map[string]bool{}, merged: map[string]bool{}, endedAt: map[string]string{}, into: map[string]string{}, fails: map[string]error{},
		docs: map[string]map[string]string{}, blobs: map[string]string{}}
}

func (p *publisher) HasOrigin(context.Context, string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.origin, nil
}

func (p *publisher) Repository(context.Context, string) (forge.Repository, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.origin {
		return forge.Repository{}, errors.New("the project has no remote named origin")
	}
	return p.repository, nil
}

func (p *publisher) LocalDefault(context.Context, string) (string, string, error) {
	return "trunk", base, nil
}

func (p *publisher) TeamFile(_ context.Context, _, commit string) ([]byte, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	content, ok := p.files[commit]
	return []byte(content), ok, nil
}

func (p *publisher) Carried(_ context.Context, _, _ string, paths []string) (out []settings.CarryPath, err error) {
	for _, path := range paths {
		out = append(out, settings.CarryPath{Path: path, Ignored: path != "src", Present: path == "node_modules"})
	}
	return out, nil
}

func (p *publisher) Found(context.Context, string, string) ([]string, error) { return nil, nil }

// Build refuses what the real one refuses: a commit of other files, and a file that is another than
// the one given.
func (p *publisher) Build(_ context.Context, _ string, c nodes.Commit) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := c.Allowed(); err != nil {
		return "", err
	}
	said := fmt.Sprintf("%s %q %d", c.Parent, c.Message, c.At.Unix())
	for _, f := range c.Files {
		content, had := p.at(c.Parent, f.Path)
		if had != f.Had || content != string(f.Before) {
			return "", nodes.ErrFileChanged
		}
		said += fmt.Sprintf(" %s %q", f.Path, f.After)
	}
	p.built = append(p.built, c)
	sum := sha256.Sum256([]byte(said))
	return hex.EncodeToString(sum[:20]), nil
}

func (p *publisher) at(commit, path string) (string, bool) {
	all := p.docs[commit]
	if path == settings.TeamFile {
		all = map[string]string{}
		if content, ok := p.files[commit]; ok {
			all[path] = content
		}
	}
	content, ok := all[path]
	return content, ok
}

func (p *publisher) Approved(_ context.Context, _, _, hash string) ([]byte, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	content, ok := p.blobs[hash]
	return []byte(content), ok, nil
}

// step carries out one step as the port says: nothing when it took effect already.
func (p *publisher) step(name string, done func() bool, may func() error, effect func()) error {
	p.mu.Lock()
	failed, there, before, after := p.fails[name], done(), p.before, p.after
	p.mu.Unlock()
	if failed != nil {
		return failed
	}
	if there {
		return nil
	}
	if before != nil {
		before(name)
	}
	if err := may(); err != nil {
		return err
	}
	p.mu.Lock()
	effect()
	p.did = append(p.did, name)
	p.mu.Unlock()
	if after != nil {
		after(name)
	}
	return nil
}

func (p *publisher) Keep(_ context.Context, _, branch string, _ nodes.Commit, sha string, may func() error) error {
	return p.step("keep", func() bool { return p.kept[branch] == sha }, may, func() { p.kept[branch] = sha })
}

func (p *publisher) Push(_ context.Context, _, _, branch string, _ nodes.Commit, sha string, may func() error) error {
	return p.step("push", func() bool { return p.pushed[branch] == sha }, may, func() { p.pushed[branch] = sha })
}

func (p *publisher) Open(_ context.Context, _, _ string, n forge.NewPullRequest, may func() error) (forge.PullRequest, error) {
	err := p.step("open", func() bool { _, ok := p.pulls[n.Head]; return ok }, may, func() {
		p.pulls[n.Head] = forge.PullRequest{URL: "https://example.invalid/pull/7", Number: 7}
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opened = append(p.opened, n)
	return p.pulls[n.Head], err
}

func (p *publisher) Ended(_ context.Context, _, _, head, commit string) (forge.PullRequest, bool, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	merged, over := p.ended[head]
	if at := p.endedAt[head]; at != "" && at != commit {
		over = false
	}
	if err := p.fails["ended"]; err != nil || !over {
		return forge.PullRequest{}, false, false, err
	}
	return forge.PullRequest{URL: "https://example.invalid/pull/7", Number: 7}, merged, true, nil
}

func (p *publisher) MergedInto(ctx context.Context, root, account, head, commit, base string) (bool, error) {
	_, merged, found, err := p.Ended(ctx, root, account, head, commit)
	p.mu.Lock()
	defer p.mu.Unlock()
	return merged && found && p.into[head] == base, err
}

func (p *publisher) MergeUnchecked(_ context.Context, _, _ string, pull artifacts.PullRequestContent) error {
	return p.merge(pull, true)
}

func (p *publisher) steps() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.did)
}

// publishing is a world with a team file at the base, its pull requests green.
type publishing struct {
	*world
	pub *publisher
	// bases, when set, is Reel's copy of the default branch.
	bases *bases
}

const teamFile = "# ours\ngit.branch_template: task/{id}\n"

func newPublishing(t *testing.T) *publishing {
	t.Helper()
	w := &publishing{world: newWorld(t), pub: newPublisher()}
	w.pub.files[base] = teamFile
	w.pub.merge = w.outbox.merge
	w.outbox.state = forge.State{Passed: 1}
	return w
}

// leader merges the change's own commit: the fake forge names it as the head of the pull request.
func (w *publishing) publisherLeader() *lead.Leader {
	l := w.leader(w.store)
	l.Publisher = w.pub
	l.Outbox = headOfTheChange{w.outbox, w}
	if w.bases != nil {
		l.Bases = w.bases
	}
	return l
}

func (w *publishing) daemon() (stop func()) { return run(w.world, w.publisherLeader()) }

type headOfTheChange struct {
	*outbox
	w *publishing
}

func (o headOfTheChange) State(ctx context.Context, root, account string, pull artifacts.PullRequestContent, required []string) (forge.State, error) {
	state, err := o.outbox.State(ctx, root, account, pull, required)
	if state.Head == "" {
		state.Head = pull.Commit
	}
	return state, err
}

var want = settings.Values{BranchTemplate: "reel/{id}"}

// merges are the commits the forge was asked to merge.
func (w *world) merges() []string {
	w.outbox.mu.Lock()
	defer w.outbox.mu.Unlock()
	return slices.Clone(w.outbox.merged)
}

// send is what a person does: looks at what would change and says yes to it.
func (w *publishing) send() (nodes.FileChange, error) {
	l := w.publisherLeader()
	shown, err := l.PreviewTeam(w.ctx, w.project, want)
	if err != nil {
		return nodes.FileChange{}, err
	}
	return l.SendTeam(w.ctx, w.project, want, shown.Base, shown.Digest)
}

func (w *publishing) change(id string) (c nodes.FileChange) {
	w.t.Helper()
	w.read(func(tx nodes.Tx) (err error) { c, err = tx.FileChange(id); return err })
	return c
}

// A change goes as far as the project's level says and no further, and only after a person's yes.
func TestATeamChangeKeepsToTheLevel(t *testing.T) {
	for _, c := range []struct {
		name   string
		level  reach.Level
		origin bool
		steps  []string
		state  nodes.ChangeState
		merged int
	}{
		{"commit", reach.Commit, true, []string{"keep"}, nodes.ChangeKept, 0},
		{"branch", reach.Branch, true, []string{"push"}, nodes.ChangePushed, 0},
		{"shown first", reach.Ask, true, []string{"push", "open"}, nodes.ChangeOpened, 0},
		{"pull request", reach.PullRequest, true, []string{"push", "open"}, nodes.ChangeOpened, 0},
		{"merge", reach.Merge, true, []string{"push", "open"}, nodes.ChangeMerged, 1},
		{"no origin", reach.Merge, false, []string{"keep"}, nodes.ChangeKept, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				w.pub.origin = c.origin
				w.reach(c.level)
				w.queue("a", 0)
				w.autopilot(nodes.Free)
				w.outbox.refuse = errors.New("no run starts here")
				stop := w.daemon()
				defer stop()
				settle()
				// The autopilot, working or not, changes no settings.
				if got := w.pub.steps(); len(got) != 0 {
					t.Fatalf("without a yes: %q", got)
				}
				sent, err := w.send()
				w.must(err)
				if !strings.HasPrefix(sent.Branch, "task/team-settings-") || len(sent.Branch) != len("task/team-settings-")+8 {
					t.Errorf("branch %q", sent.Branch)
				}
				settle()
				got := w.change(sent.ID)
				if !slices.Equal(w.pub.steps(), c.steps) || got.State != c.state || len(w.merges()) != c.merged {
					t.Errorf("did %q, %s %q, merged %q", w.pub.steps(), got.State, got.Reason, w.merges())
				}
				if got.Text != "# ours\ngit.branch_template: reel/{id}\n" || got.Base != base {
					t.Errorf("recorded %q on %s", got.Text, got.Base)
				}
			})
		})
	}
}

// What the team's file forbids is forbidden to a change of it too.
func TestATeamRuleStopsAChange(t *testing.T) {
	for _, c := range []struct {
		file, says string
		always     bool
	}{
		{"git.flow: staging\n", "git.flow", true},
		{"hooks.ship: [a.sh]\n", "hooks.ship", false},
		{"forge: none\n", "forge: none", false},
		{"git.base_branch: develop\n", "develop", false},
	} {
		for _, level := range []reach.Level{reach.Ask, reach.PullRequest, reach.Merge, reach.Commit, reach.Branch} {
			w := newPublishing(t)
			w.pub.files[base] = c.file
			w.reach(level)
			_, err := w.send()
			allowed := !c.always && (level == reach.Commit || level == reach.Branch)
			if allowed && err != nil || !allowed && (!errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("%s at %s: %v", c.says, level, err)
			}
		}
	}
}

// The person saw the whole change, so a repository with no check at all merges it. A run's work is
// not merged there.
func TestATeamChangeIsMergedWithoutChecksARunIsNot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.outbox.state = forge.State{}
		stop := w.daemon()
		defer stop()
		sent, err := w.send()
		w.must(err)
		time.Sleep(90 * time.Second)
		synctest.Wait()
		if got := w.change(sent.ID); got.State != nodes.ChangeWaiting || len(w.merges()) != 0 {
			t.Fatalf("%s before a check could be listed", got.State)
		}
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged || len(w.merges()) != 1 {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.outbox.state = forge.State{Head: w.outbox.state.Head}
		w.queue("a", 0)
		w.autopilot(nodes.Free)
		stop := w.daemon(w.store)
		defer stop()
		settle()
		if got := w.events(w.runs()[0].ID, nodes.PullLeft); len(got) != 1 || got[0].Reason != "no check ran" {
			t.Errorf("%+v", got)
		}
	})
}

// A conflict that is first met at the merge of a file is told as the refusal it is there.
func TestATeamChangeThatConflictsAtItsMergeIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.outbox.state = forge.State{Passed: 1}
		w.outbox.mergeErrs = []error{forge.ErrConflict}
		stop := w.daemon()
		defer stop()
		sent, err := w.send()
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.Reason != "GitHub refused to merge it: it conflicts with its base" {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

// A rule of the branch holds a change with no checks as it holds any other.
func TestATeamChangeIsLeftOpen(t *testing.T) {
	for name, c := range map[string]struct {
		state forge.State
		says  string
	}{
		"review":   {forge.State{Blocked: true}, "asks for a review"},
		"conflict": {forge.State{Passed: 1, Conflict: true}, "conflicts"},
		"behind":   {forge.State{Passed: 1, Behind: true}, "behind its base branch"},
		"failed":   {forge.State{Failed: 1}, "a check failed"},
		"closed":   {forge.State{Closed: true}, "closed"},
		"another":  {forge.State{Head: head, Passed: 1}, "another commit"},
		"slow":     {forge.State{Pending: 1}, "within 30 minutes"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				w.outbox.state = c.state
				stop := w.daemon()
				defer stop()
				sent, err := w.send()
				w.must(err)
				time.Sleep(time.Hour)
				synctest.Wait()
				got := w.change(sent.ID)
				if got.State != nodes.ChangeOpened || !strings.Contains(got.Reason, c.says) || len(w.merges()) != 0 || got.PullNumber != 7 {
					t.Errorf("%s: %q", got.State, got.Reason)
				}
			})
		})
	}
}

// A daemon that stops after any step outside goes on with the same branch and commit, and opens no
// second pull request.
func TestATeamChangeGoesOnAfterARestart(t *testing.T) {
	for _, at := range []string{"keep", "push", "open", "merge"} {
		t.Run(at, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				if at == "keep" {
					w.reach(reach.Commit)
				}
				sent, err := w.send()
				w.must(err)
				// The daemon dies as the step takes effect: nothing after it is written.
				dying := &mortal{Store: w.store}
				l := w.publisherLeader()
				l.Engine = w.engine(dying)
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
					t.Fatalf("%s already", got.State)
				}
				w.pub.after, w.outbox.merging = nil, nil
				stop = w.daemon()
				defer stop()
				settle()
				got := w.change(sent.ID)
				want := map[string]nodes.ChangeState{"keep": nodes.ChangeKept}
				if state, ok := want[at]; ok && got.State != state || at != "keep" && got.State != nodes.ChangeMerged {
					t.Errorf("%s: %q", got.State, got.Reason)
				}
				if got.Branch != sent.Branch || got.Commit != sent.Commit || len(w.pub.pulls) > 1 {
					t.Errorf("%+v", got)
				}
				steps := w.pub.steps()
				slices.Sort(steps)
				if len(slices.Compact(slices.Clone(steps))) != len(steps) {
					t.Errorf("a step was taken twice: %q", steps)
				}
			})
		})
	}
}

// A level lowered on the way holds from the next step on.
func TestALevelLoweredMidway(t *testing.T) {
	for name, c := range map[string]struct {
		at    string
		to    reach.Level
		state nodes.ChangeState
		steps []string
	}{
		"before the push":           {"push", reach.Commit, nodes.ChangeFailed, nil},
		"before the pull request":   {"open", reach.Branch, nodes.ChangePushed, []string{"push"}},
		"while the merge is waited": {"", reach.PullRequest, nodes.ChangeOpened, []string{"push", "open"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				w.outbox.state = forge.State{Pending: 1}
				lower := func() { w.must(w.engine(w.store).SetReach(w.ctx, w.project, c.to)) }
				w.pub.before = func(step string) {
					if step == c.at {
						lower()
					}
				}
				stop := w.daemon()
				defer stop()
				sent, err := w.send()
				w.must(err)
				time.Sleep(time.Minute)
				synctest.Wait()
				if c.at == "" {
					lower()
					w.outbox.set(func(o *outbox) { o.state = forge.State{Passed: 1} })
				}
				settle()
				got := w.change(sent.ID)
				if got.State != c.state || !strings.Contains(got.Reason, "level") || !slices.Equal(w.pub.steps(), c.steps) || len(w.merges()) != 0 {
					t.Errorf("%s %q, did %q", got.State, got.Reason, w.pub.steps())
				}
			})
		})
	}
}

// What passes by itself is tried again, what does not ends the change with its reason.
func TestAStepThatFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.pub.fails["push"] = fault{executors.Network}
		stop := w.daemon()
		defer stop()
		sent, err := w.send()
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeSending {
			t.Fatalf("%s: %q", got.State, got.Reason)
		}
		w.pub.mu.Lock()
		delete(w.pub.fails, "push")
		w.pub.mu.Unlock()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
		w.pub.mu.Lock()
		w.pub.fails["push"] = fault{executors.Authentication}
		w.pub.mu.Unlock()
		sent, err = w.send()
		w.must(err)
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeFailed || !strings.Contains(got.Reason, "authentication") {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

// A step that goes on failing does not hold the project for ever: after the time its checks are
// waited for, the change ends with what is known to have been sent, and another can be sent.
func TestATeamChangeGivesUpInTime(t *testing.T) {
	for _, c := range []struct {
		step string
		err  error
		says string
	}{
		{"ended", fault{executors.Network}, "what reached GitHub could not be asked"},
		{"push", fault{executors.Network}, "nothing is known to have been sent"},
		{"push", forge.ErrUnknown, "was pushed is not known"},
		{"open", fault{executors.Network}, "is pushed and no pull request is known to have been opened"},
		{"open", forge.ErrUnknown, "whether a pull request was opened is not known"},
	} {
		t.Run(c.step+" "+c.says, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				w.pub.fails[c.step] = c.err
				stop := w.daemon()
				defer stop()
				sent, err := w.send()
				w.must(err)
				for range 4 {
					settle()
				}
				got := w.change(sent.ID)
				if got.State != nodes.ChangeFailed || !strings.Contains(got.Reason, c.says) {
					t.Fatalf("%s: %q", got.State, got.Reason)
				}
				if _, err := w.send(); err != nil {
					t.Errorf("another cannot be sent: %v", err)
				}
			})
		})
	}
}

// The time is looked at only after a try that failed: a machine that slept past it tries once more.
func TestATeamChangeIsTriedAfterALongSleep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		sent, err := w.send()
		w.must(err)
		time.Sleep(5 * time.Hour)
		stop := w.daemon()
		defer stop()
		settle()
		if got := w.change(sent.ID); got.State != nodes.ChangeMerged {
			t.Errorf("%s: %q", got.State, got.Reason)
		}
	})
}

// A pull request that a person merged or closed while no daemon had written it down is the change's
// own: no second one is opened.
func TestATeamChangeOpensNoSecondPullRequest(t *testing.T) {
	for _, c := range []struct {
		name   string
		merged bool
		state  nodes.ChangeState
		reason string
	}{
		{"closed", false, nodes.ChangeOpened, "the pull request was closed"},
		{"merged", true, nodes.ChangeMerged, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				sent, err := w.send()
				w.must(err)
				dying := &mortal{Store: w.store}
				l := w.publisherLeader()
				l.Engine = w.engine(dying)
				w.pub.after = func(step string) {
					if step == "open" {
						dying.kill()
					}
				}
				stop := run(w.world, l)
				settle()
				stop()
				w.pub.after = nil
				w.pub.mu.Lock()
				w.pub.ended[sent.Branch] = c.merged
				clear(w.pub.pulls)
				clear(w.pub.pushed) // the forge removes a branch with its pull request
				w.pub.mu.Unlock()
				stop = w.daemon()
				defer stop()
				settle()
				got := w.change(sent.ID)
				if got.State != c.state || got.Reason != c.reason || got.PullNumber != 7 {
					t.Errorf("%s: %q, pull request %d", got.State, got.Reason, got.PullNumber)
				}
				if steps := w.pub.steps(); !slices.Equal(steps, []string{"push", "open"}) {
					t.Errorf("steps %q", steps)
				}
			})
		})
	}
}

// A project has one change under way at a time, whoever sends.
func TestOneTeamChangeAtATime(t *testing.T) {
	w := newPublishing(t)
	l := w.publisherLeader()
	shown, err := l.PreviewTeam(w.ctx, w.project, want)
	w.must(err)
	var both sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		both.Go(func() { _, errs[i] = l.SendTeam(w.ctx, w.project, want, shown.Base, shown.Digest) })
	}
	both.Wait()
	refused := errs[0]
	if refused == nil {
		refused = errs[1]
	}
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(refused, nodes.ErrRefused) || !strings.Contains(refused.Error(), "still under way") {
		t.Errorf("%v / %v", errs[0], errs[1])
	}
	var all []nodes.FileChange
	w.read(func(tx nodes.Tx) (err error) { all, err = tx.FileChanges(w.project, nodes.TeamSettings); return err })
	if len(all) != 1 {
		t.Errorf("%d changes", len(all))
	}
}

// Only the file itself holds a yes back: the default branch may move for any other reason.
func TestTheFileMovedOrAnotherOne(t *testing.T) {
	w := newPublishing(t)
	w.bases = &bases{commit: base}
	l := w.publisherLeader()
	shown, err := l.PreviewTeam(w.ctx, w.project, want)
	w.must(err)

	// The file changed on the default branch.
	w.pub.files[freshTip] = "forge: auto\n"
	w.bases.commit = freshTip
	if _, err := l.SendTeam(w.ctx, w.project, want, shown.Base, shown.Digest); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("the file moved: %v", err)
	}
	// Other values than those shown were never seen either.
	w.pub.files[freshTip] = teamFile
	if _, err := l.SendTeam(w.ctx, w.project, settings.Values{BranchTemplate: "x/{id}"}, shown.Base, shown.Digest); !errors.Is(err, nodes.ErrFileChanged) {
		t.Errorf("other values: %v", err)
	}
	sent, err := l.SendTeam(w.ctx, w.project, want, shown.Base, shown.Digest)
	w.must(err)
	if sent.Base != freshTip {
		t.Errorf("built on %s", sent.Base)
	}
}

// The preview refuses at the field what could not be sent or would not work.
func TestAChangeIsRefusedAtItsField(t *testing.T) {
	for name, c := range map[string]struct {
		file   string
		values settings.Values
		field  string
	}{
		"nothing":       {teamFile, settings.Values{}, settings.FieldFile},
		"no id":         {teamFile, settings.Values{BranchTemplate: "next"}, settings.FieldTemplate},
		"not ignored":   {teamFile, settings.Values{Carry: []string{"src"}}, settings.FieldCarry},
		"absolute":      {teamFile, settings.Values{Carry: []string{"/etc"}}, settings.FieldCarry},
		"escaping":      {teamFile, settings.Values{Carry: []string{"a/../.."}}, settings.FieldCarry},
		"newer format":  {"git:\n  flow: direct\n", want, settings.FieldFile},
		"a .git folder": {teamFile, settings.Values{Carry: []string{".git/x"}}, settings.FieldCarry},
	} {
		w := newPublishing(t)
		w.pub.files[base] = c.file
		_, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, c.values)
		var refused *settings.FieldError
		if !errors.As(err, &refused) || refused.Field != c.field || refused.Reason == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	w := newPublishing(t)
	w.source.BranchErr = fmt.Errorf("%w: git takes no such name", settings.ErrInvalid)
	_, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, want)
	var refused *settings.FieldError
	if !errors.As(err, &refused) || refused.Field != settings.FieldTemplate || !strings.Contains(refused.Reason, "such as "+settings.DefaultBranchTemplate) {
		t.Errorf("a name git refuses: %v", err)
	}
}

// A base branch git takes for no name is refused at its own key, at the preview and at the yes, and nothing is recorded.
func TestABaseBranchIsANameGitTakes(t *testing.T) {
	for given, git := range map[string]error{
		"a..b":        fmt.Errorf("%w: git takes no such name", settings.ErrInvalid),
		"origin/main": nil,
	} {
		w := newPublishing(t)
		w.source.BranchErr = git
		l := w.publisherLeader()
		values := settings.Values{Keys: map[string][]string{"git.base_branch": {given}}}
		_, shown := l.PreviewTeam(w.ctx, w.project, values)
		_, sent := l.SendTeam(w.ctx, w.project, values, base, "any")
		for when, err := range map[string]error{"preview": shown, "yes": sent} {
			var refused *settings.FieldError
			if !errors.As(err, &refused) || refused.Field != "git.base_branch" || strings.Contains(refused.Reason, "template") || !strings.Contains(refused.Reason, "such as main") {
				t.Errorf("%s at the %s: %v", given, when, err)
			}
		}
		var all []nodes.FileChange
		w.read(func(tx nodes.Tx) (err error) { all, err = tx.FileChanges(w.project, nodes.TeamSettings); return err })
		if len(all) != 0 {
			t.Errorf("%s: %+v", given, all)
		}
	}
	// A fault of git itself is no fault of the name.
	w := newPublishing(t)
	w.source.BranchErr = errors.New("git did not answer")
	_, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, settings.Values{Keys: map[string][]string{"git.base_branch": {"trunk"}}})
	var refused *settings.FieldError
	if err == nil || errors.As(err, &refused) {
		t.Errorf("a fault of git: %v", err)
	}
}

// Before the yes a person is told what will not go on once the change is in the file, and no more than that: the
// project's scripts stop the changes that pass no gate, and a run only where one of them is not there or fails.
func TestAChangeSaysWhatItStops(t *testing.T) {
	const runs, changes = "starts no run", "opens no pull request"
	for name, c := range map[string]struct {
		keys map[string][]string
		says []string
		not  string
	}{
		"no forge":       {map[string][]string{"forge": {"none"}}, []string{runs, "forge: none"}, changes},
		"another branch": {map[string][]string{"git.base_branch": {"develop"}}, []string{runs, `"develop"`, `"main"`, "GitHub"}, changes},
		"the same one":   {map[string][]string{"git.base_branch": {"main"}}, nil, ""},
		"a script":       {map[string][]string{"hooks.ready": {"a.sh"}}, []string{changes, "hooks.ready", "Runs go on while each script is there and passes."}, runs},
		"both":           {map[string][]string{"forge": {"none"}, "hooks.ship": {"a.sh"}}, []string{runs, "forge: none"}, "Runs go on"},
		"a limit":        {map[string][]string{"hooks.timeout": {"1m"}}, nil, ""},
	} {
		for _, level := range []reach.Level{reach.Ask, reach.PullRequest, reach.Merge, reach.Commit, reach.Branch} {
			w := newPublishing(t)
			w.reach(level)
			got, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, settings.Values{Keys: c.keys})
			w.must(err)
			if len(c.says) == 0 || level == reach.Commit || level == reach.Branch {
				if got.Holds != "" {
					t.Errorf("%s at %s: %q", name, level, got.Holds)
				}
				continue
			}
			for _, part := range append(c.says, "Commit or Branch") {
				if !strings.Contains(got.Holds, part) {
					t.Errorf("%s at %s does not say %q: %q", name, level, part, got.Holds)
				}
			}
			if c.not != "" && strings.Contains(got.Holds, c.not) {
				t.Errorf("%s at %s says %q: %q", name, level, c.not, got.Holds)
			}
		}
	}
}

// Without a file one is made, with the default branch of the forge, and a folder that is not there
// is told and allowed.
func TestAProjectWithoutATeamFile(t *testing.T) {
	w := newPublishing(t)
	delete(w.pub.files, base)
	l := w.publisherLeader()
	got, err := l.PreviewTeam(w.ctx, w.project, settings.Values{Carry: []string{"node_modules", "vendor"}})
	w.must(err)
	if !got.Created || got.Old != "" || got.New != "git.base_branch: main\nworktree.carry: [node_modules, vendor]\n" {
		t.Errorf("%+v", got)
	}
	if !slices.Equal(got.Paths, []settings.CarryPath{{Path: "node_modules", Ignored: true, Present: true}, {Path: "vendor", Ignored: true}}) {
		t.Errorf("%+v", got.Paths)
	}
	w.pub.origin = false
	got, err = l.PreviewTeam(w.ctx, w.project, settings.Values{})
	w.must(err)
	if got.New != "git.base_branch: trunk\n" || got.Level != reach.Commit {
		t.Errorf("without origin: %+v", got)
	}
}

// The checkout the page shows may be behind the file: what a colleague set there stays where the person changed
// something else, and the preview says nothing of paths nobody changed.
func TestAChangeLeavesTheLinesNobodyChanged(t *testing.T) {
	w := newPublishing(t)
	w.pub.files[base] = "git.branch_template: team/{id}\nworktree.carry: [node_modules, cache]\n"
	got, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, settings.Values{Keys: map[string][]string{"hooks.timeout": {"1m"}}})
	w.must(err)
	if got.New != got.Old+"hooks.timeout: 1m\n" || !slices.Equal(got.Keys, []string{"hooks.timeout"}) || len(got.Paths) != 0 {
		t.Errorf("%+v", got)
	}
}

// A change that leaves the full set to CI says before the yes whether there is one. What cannot be told
// is not known, and never "none", and it keeps nobody from seeing the change.
func TestAChangeToCISaysWhetherThereIsOne(t *testing.T) {
	ci := settings.Values{FullRun: "ci"}
	for name, c := range map[string]struct {
		want   settings.Values
		level  reach.Level
		alone  bool
		found  forge.ChecksRun
		err    error
		hangs  bool
		state  lead.CISeen
		looked int
		why    string
		looks  int
	}{
		"checks run":         {want: ci, level: reach.Merge, found: forge.ChecksRun{Seen: true, Looked: 1}, state: lead.CIRuns, looked: 1, looks: 1},
		"none ran":           {want: ci, level: reach.Branch, found: forge.ChecksRun{Looked: 2}, state: lead.CINone, looked: 2, looks: 1},
		"no pull request":    {want: ci, level: reach.PullRequest, state: lead.CIUnknown, why: "found no recent pull request from the repository's own branches", looks: 1},
		"a forge that fails": {want: ci, level: reach.Merge, err: errors.New("ship: github: it failed"), state: lead.CIUnknown, why: "github: it failed", looks: 1},
		"one that is silent": {want: ci, level: reach.Merge, hangs: true, state: lead.CIUnknown, why: "GitHub did not answer in time", looks: 1},
		"level commit":       {want: ci, level: reach.Commit, state: lead.CIUnknown, why: "stays on this Mac"},
		"no origin":          {want: ci, level: reach.Merge, alone: true, state: lead.CIUnknown, why: "stays on this Mac"},
		"another key":        {want: want, level: reach.Merge},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newPublishing(t)
				w.pub.origin = !c.alone
				w.reach(c.level)
				w.outbox.checksRun, w.outbox.ciErr, w.outbox.ciHangs = c.found, c.err, c.hangs
				got, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, c.want)
				w.must(err)
				if w.outbox.ciLooks != c.looks || (got.CI == nil) != (c.state == "") {
					t.Fatalf("%+v after %d looks", got.CI, w.outbox.ciLooks)
				}
				if got.CI != nil && (got.CI.Seen != c.state || got.CI.Looked != c.looked || !strings.Contains(got.CI.Why, c.why) || (c.why == "") != (got.CI.Why == "")) {
					t.Errorf("%+v", *got.CI)
				}
			})
		})
	}
	// Back to this Mac leaves nothing to CI.
	synctest.Test(t, func(t *testing.T) {
		w := newPublishing(t)
		w.pub.files[base] = "verify.full_run: ci\n"
		if got, err := w.publisherLeader().PreviewTeam(w.ctx, w.project, settings.Values{FullRun: "local"}); err != nil || got.CI != nil || w.outbox.ciLooks != 0 {
			t.Errorf("%+v %v", got.CI, err)
		}
	})
}
