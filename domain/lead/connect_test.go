package lead_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
)

const connection = "cccccccccccccccccccccccccccccccccccccccc"

// connectorFake stands for the repository and the forge of a connection, and for the folder's branch.
type connectorFake struct {
	// before runs before a push asks whether it may.
	before func()
	attach.Folder
	branch   attach.Branch
	attached bool
	// pushed are the branches of the forge, as the adapter keeps them: one that holds the commit is left.
	pushed map[string]string
	pushes []string
	// taken are the presses that reached the forge, asked how often the branch there was looked at, and
	// unreachable why the forge cannot be asked.
	taken       []string
	asked       int
	unreachable error
	sent        *forge.Sent
	// signing is what the forge says of signed commits, with signErr; silent has it never answer.
	signing forge.Signing
	signErr error
	silent  bool
}

func (c *connectorFake) Signed(ctx context.Context, _, _ string, others ...string) (forge.Signing, error) {
	if c.silent {
		<-ctx.Done()
		return forge.Signing{}, errors.New("github: it was not reached")
	}
	out := c.signing
	out.On = nil
	for _, branch := range others {
		if slices.Contains(c.signing.On, branch) {
			out.On = append(out.On, branch)
		}
	}
	return out, c.signErr
}

func (c *connectorFake) TakeBack(_ context.Context, root, account, branch string, taken forge.Taken) error {
	c.taken = append(c.taken, strings.Join([]string{root, account, branch, taken.Commit, taken.Pull}, " "))
	return nil
}

func (c *connectorFake) Reachable(ctx context.Context, _, _ string) error {
	if c.silent && c.unreachable != nil {
		<-ctx.Done()
	}
	return c.unreachable
}

func (c *connectorFake) Branch(context.Context, string) (attach.Branch, error) { return c.branch, nil }

func (c *connectorFake) Attached(context.Context, string, string) (bool, error) {
	return c.attached, nil
}

func (c *connectorFake) PushReady(_ context.Context, root, account, branch, commit, parent string, may func() error) error {
	if c.before != nil {
		c.before()
	}
	if err := may(); err != nil {
		return err
	}
	if c.pushed[root] != commit {
		c.pushed[root] = commit
		c.pushes = append(c.pushes, strings.Join([]string{root, account, branch, commit, parent}, " "))
	}
	return nil
}

func (c *connectorFake) BranchSent(_ context.Context, root, _, branch, commit string) forge.Sent {
	c.asked++
	if c.sent != nil {
		return *c.sent
	}
	held := forge.HeldNone
	if c.pushed[root] == commit {
		held = forge.HeldOurs
	}
	return forge.Sent{Branch: branch, Remote: held}
}

type connecting struct {
	*publishing
	c *connectorFake
	l *lead.Leader
}

func newConnecting(t *testing.T) *connecting {
	t.Helper()
	w := &connecting{publishing: newPublishing(t), c: &connectorFake{pushed: map[string]string{},
		branch: attach.Branch{State: attach.BranchWaits, On: "main", Commit: connection, Parent: base}}}
	w.bases = &bases{commit: base}
	w.l = w.publisherLeader()
	w.l.Folder, w.l.Connector = w.c, w.c
	return w
}

// refused sends and holds that it was refused with the words, and that nothing went out.
func (w *connecting) refused(path, words string) {
	w.t.Helper()
	_, err := w.l.SendConnection(w.ctx, path, "", connection)
	if err == nil || !strings.Contains(err.Error(), words) {
		w.t.Errorf("%q: %v", words, err)
	}
	if len(w.c.pushes) != 0 || len(w.pub.opened) != 0 {
		w.t.Errorf("%q: it went out: %v %v", words, w.c.pushes, w.pub.opened)
	}
}

func (w *connecting) level(level reach.Level) {
	w.t.Helper()
	w.must(w.engine(w.store).SetReach(w.ctx, w.project, level))
}

func TestCommitsThatWereNeverPushedDoNotGoOutWithAConnection(t *testing.T) {
	w := newConnecting(t)
	w.outbox.refuse = errors.New("the base is not known to be in main; push it")
	w.refused(root, "push it")
	if len(w.outbox.asked) == 0 || w.outbox.levels[len(w.outbox.levels)-1] != reach.PullRequest {
		t.Errorf("asked %v %v", w.outbox.asked, w.outbox.levels)
	}
}

// The press is a yes to the commit that was shown: one that was put in its place since stays here.
func TestOnlyTheCommitThatWasShownIsSent(t *testing.T) {
	w := newConnecting(t)
	w.c.branch.Commit = strings.Repeat("d", 40)
	w.refused(root, "another commit")
	if _, err := w.l.SendConnection(w.ctx, root, "", ""); err == nil || len(w.c.pushes) != 0 {
		t.Errorf("without a commit: %v %v", err, w.c.pushes)
	}
}

func TestAProjectConnectedOnTheForgeIsNotConnectedAgain(t *testing.T) {
	w := newConnecting(t)
	w.c.attached = true
	w.refused(root, "connected")
}

func TestAConnectionIsNeverMerged(t *testing.T) {
	w := newConnecting(t)
	w.level(reach.Merge)
	sent, err := w.l.SendConnection(w.ctx, root, "", connection)
	w.must(err)
	if sent.Number != 7 || sent.URL == "" {
		t.Errorf("%+v", sent)
	}
	if len(w.merges()) != 0 {
		t.Errorf("merged %v", w.merges())
	}
	if len(w.pub.opened) != 1 {
		t.Fatalf("opened %v", w.pub.opened)
	}
	n := w.pub.opened[0]
	if n.Head != "reel/attach" || n.Base != "main" || n.Title == "" || !strings.Contains(n.Body, "Jig") {
		t.Errorf("%+v", n)
	}
	if got := w.c.pushes; !slices.Equal(got, []string{strings.Join([]string{root, "octocat", "reel/attach", connection, base}, " ")}) {
		t.Errorf("pushed %v", got)
	}
}

func TestAConnectionGoesOutAsTheAccountThatHolds(t *testing.T) {
	w := newConnecting(t)
	_, err := w.l.SendConnection(w.ctx, root, "somebody-else", connection)
	w.must(err)
	if len(w.c.pushes) != 1 || !strings.Contains(w.c.pushes[0], " octocat ") {
		t.Errorf("a project has its own account: %v", w.c.pushes)
	}
	// A folder that is no project takes the one chosen, and keeps it for the next press.
	other := t.TempDir()
	w.must(w.engine(w.store).SetTrust(w.ctx, "", other, true))
	w.must(w.engine(w.store).KeepConnection(w.ctx, other, ""))
	_, err = w.l.SendConnection(w.ctx, other, "ada", connection)
	w.must(err)
	_, err = w.l.SendConnection(w.ctx, other, "", connection)
	w.must(err)
	var kept []nodes.Connection
	w.must(w.store.Read(w.ctx, func(tx nodes.Tx) (err error) { kept, err = tx.Connections(); return err }))
	if len(w.c.pushes) != 2 || !strings.Contains(w.c.pushes[1], " ada ") || len(kept) != 1 || kept[0].Account != "ada" {
		t.Errorf("%v %+v", w.c.pushes, kept)
	}
}

func TestAConnectionKeepsToTheLevelAndTheTeamsRules(t *testing.T) {
	w := newConnecting(t)
	for _, level := range []reach.Level{reach.Commit, reach.Branch} {
		w.level(level)
		w.refused(root, "git merge reel/attach")
	}
	w.level(reach.Merge)
	for words, team := range map[string]string{
		"forge: none":     "forge: none\n",
		"git.base_branch": "git.base_branch: other\n",
		"hooks.ship":      "hooks.ship: [\"check.sh\"]\n",
		"staging":         "git.flow: staging\n",
	} {
		w.pub.files[base] = team
		w.refused(root, words)
		w.refused(root, "git merge reel/attach")
	}
	w.pub.files[base] = teamFile
	w.pub.origin = false
	w.refused(root, "git merge reel/attach")
	w.pub.origin = true
	for _, state := range []attach.BranchState{attach.BranchNone, attach.BranchOld, attach.BranchForeign, attach.Connected} {
		w.c.branch.State = state
		w.refused(root, "reel/attach")
	}
}

func TestARepeatedSendingOpensOnePullRequest(t *testing.T) {
	w := newConnecting(t)
	w.pub.fails["open"] = errors.New("GitHub did not answer")
	if _, err := w.l.SendConnection(w.ctx, root, "", connection); err == nil {
		t.Fatal("sent")
	}
	delete(w.pub.fails, "open")
	w.c.branch.State = attach.BranchBehind
	for range 2 {
		sent, err := w.l.SendConnection(w.ctx, root, "", connection)
		w.must(err)
		if sent.Number != 7 {
			t.Errorf("%+v", sent)
		}
	}
	if steps := w.pub.steps(); len(w.c.pushes) != 1 || !slices.Equal(steps, []string{"open"}) {
		t.Errorf("%v %v", w.c.pushes, steps)
	}
	at, err := w.l.ConnectionRequest(w.ctx, root, "")
	w.must(err)
	if at.Remote != forge.HeldOurs || at.Branch != "reel/attach" {
		t.Errorf("%+v", at)
	}
}

func TestAClosedOrMergedRequestIsNotOpenedAgain(t *testing.T) {
	w := newConnecting(t)
	w.pub.ended["reel/attach"] = false
	w.refused(root, "Take it back")
	w.pub.ended["reel/attach"] = true
	w.refused(root, "merged")
}

func TestNoConnectionIsSentWhileReelDrains(t *testing.T) {
	w := newConnecting(t)
	w.l.Engine.Drain("Reel is about to switch builds")
	if _, err := w.l.SendConnection(w.ctx, root, "", connection); !errors.Is(err, nodes.ErrShut) || len(w.c.pushes) != 0 {
		t.Errorf("%v %v", err, w.c.pushes)
	}
}

// A folder that never had Jig is not told of Jig stopping.
func TestAPullRequestOfAFolderWithoutJigSaysNothingOfJig(t *testing.T) {
	w := newConnecting(t)
	w.c.branch.Bare = true
	_, err := w.l.SendConnection(w.ctx, root, "", connection)
	w.must(err)
	n := w.pub.opened[0]
	if n.Title == "" || strings.Contains(n.Title, "Jig") || strings.Contains(n.Body, "Jig will stop") || strings.Contains(n.Body, "stops working") || !strings.Contains(n.Body, "reel detach") {
		t.Errorf("%+v", n)
	}
}

// A connection is taken back at any level: the level bounds what goes out.
func TestAConnectionIsTakenBackAsTheProjectsAccount(t *testing.T) {
	w := newConnecting(t)
	w.level(reach.Commit)
	w.must(w.l.TakeBackConnection(w.ctx, root, "somebody-else", forge.Taken{Commit: connection, Pull: "u"}))
	if !slices.Equal(w.c.taken, []string{strings.Join([]string{root, "octocat", "reel/attach", connection, "u"}, " ")}) {
		t.Errorf("%v", w.c.taken)
	}
}

func TestAFolderWithNoOriginAsksNoForge(t *testing.T) {
	w := newConnecting(t)
	w.pub.origin = false
	w.c.attached = true
	w.must(w.l.TakeBackConnection(w.ctx, root, "", forge.Taken{Commit: connection}))
	at, err := w.l.ConnectionRequest(w.ctx, root, "")
	w.must(err)
	if len(w.c.taken) != 0 || w.c.asked != 0 || !at.NoOrigin || at.Remote != forge.HeldNone || at.Pull != forge.PullNone {
		t.Errorf("%v %d %+v", w.c.taken, w.c.asked, at)
	}
	// An origin that went since the look takes what was shown there out of reach: the proof here stays.
	if err := w.l.TakeBackConnection(w.ctx, root, "", forge.Taken{Commit: connection, Sent: true}); !errors.Is(err, nodes.ErrRefused) {
		t.Errorf("%v", err)
	}
}

func TestAConnectionMergedOnTheForgeIsNotTakenBack(t *testing.T) {
	w := newConnecting(t)
	w.c.attached = true
	err := w.l.TakeBackConnection(w.ctx, root, "", forge.Taken{Commit: connection})
	if !errors.Is(err, nodes.ErrRefused) || !strings.Contains(err.Error(), "git pull") || len(w.c.taken) != 0 {
		t.Errorf("%v %v", err, w.c.taken)
	}
}

// Where the forge did not answer, the page gets the reason or the accounts to choose from.
func TestAForgeThatCannotBeAskedSaysWhy(t *testing.T) {
	w := newConnecting(t)
	w.c.unreachable = errors.New("choose an account")
	for _, held := range []forge.Sent{
		{Remote: forge.HeldUnknown, Pull: forge.PullUnknown},
		{Remote: forge.HeldUnasked, Pull: forge.PullUnasked},
		{Remote: forge.HeldNoForge, Pull: forge.PullNoForge},
		{Remote: forge.HeldOurs, Pull: forge.PullUnknown},
	} {
		w.c.sent = &held
		at, err := w.l.ConnectionRequest(w.ctx, root, "")
		if !errors.Is(err, w.c.unreachable) || at != held {
			t.Errorf("%+v: %+v %v", held, at, err)
		}
	}
	w.c.sent = &forge.Sent{Remote: forge.HeldOurs, Pull: forge.PullNone}
	_, err := w.l.ConnectionRequest(w.ctx, root, "")
	w.must(err)
}

// AC-09: whoever reads the request learns of the board its commit adds, and of none that was there. The names are the
// tracker's: they call nobody and close nothing.
func TestAPullRequestNamesTheBoardItsCommitAdds(t *testing.T) {
	draft := section()
	draft.Columns = append(draft.Columns, "Ask @ops")
	declared, err := (&youtrack{}).Section(draft)
	if err != nil {
		t.Fatal(err)
	}
	with := func(before string) string {
		after, _, err := sections{}.WithBoard(external.BoardFile{Content: []byte(before), Had: before != "", Outside: []string{"qa"}}, declared)
		if err != nil {
			t.Fatal(err)
		}
		return string(after)
	}
	const names = "<" + tracked + ">. The columns, in their order: `Open`, `Doing`, `Review`, `Done`, `Ask @ops`."
	// The page of a board says whose cards they are, and the address of an API does not.
	paged := declared
	paged.HTTP = &external.BoardHTTP{Address: hubAddress, Page: "https://github.com/orgs/acme/projects/7", Auth: declared.HTTP.Auth, Who: declared.HTTP.Who}
	onPage, _, err := sections{}.WithBoard(external.BoardFile{Outside: []string{"qa"}}, paged)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		before, after string
		says          []string
		silent        bool
	}{
		"a new file":                    {after: with("schema: 1\n"), says: []string{names, "No file of the project is written over"}},
		"at the end of the team's file": {before: processFile, after: with(processFile), says: []string{names, "at the end of", "No other file of the project is written over"}},
		"a board with a page":           {after: string(onPage), says: []string{"are those of <https://github.com/orgs/acme/projects/7>."}},
		"a board that was there":        {before: with(processFile), after: with(processFile), silent: true},
		"no board":                      {before: processFile, after: processFile, silent: true},
		"no process file":               {silent: true},
	} {
		for _, bare := range []bool{true, false} {
			w := newConnecting(t)
			w.l.BoardSource, w.c.branch.Bare = sections{w.pub}, bare
			for commit, content := range map[string]string{base: c.before, connection: c.after} {
				if w.pub.docs[commit] = map[string]string{}; content != "" {
					w.pub.docs[commit][process.ProjectPath] = content
				}
			}
			_, err := w.l.SendConnection(w.ctx, root, "", connection)
			w.must(err)
			body := w.pub.opened[0].Body
			for _, says := range c.says {
				if (bare || says != "No file of the project is written over" && !strings.Contains(says, "No other file")) && !strings.Contains(body, says) {
					t.Errorf("%s, bare %t, says no %q: %s", name, bare, says, body)
				}
			}
			if c.silent == strings.Contains(body, "board") || c.silent == strings.Contains(body, "moves no card until") {
				t.Errorf("%s, bare %t: %s", name, bare, body)
			}
			if c.before != "" && !c.silent && strings.Contains(body, "No file of the project is written over") {
				t.Errorf("%s, bare %t, promises too much: %s", name, bare, body)
			}
		}
	}
}

// The yes comes first: with no origin even the first look at git would have something to say.
func TestTheForgeIsAskedNothingOfAFolderWithoutAYes(t *testing.T) {
	w := newConnecting(t)
	w.pub.origin = false
	w.must(w.l.Engine.SetTrust(w.ctx, "", root, false))
	for name, path := range map[string]string{"a no": root, "no answer": t.TempDir()} {
		if got, err := w.l.ConnectionLimits(w.ctx, path, "", true); !errors.Is(err, nodes.ErrUntrusted) || got != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

// A folder gets its level when it is added, and a project has one. After a yes in its settings nobody is connecting it.
func TestAProjectOfTheListIsToldOfNoOtherLevelAndNoConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newConnecting(t)
		w.c.branch.Tip, w.pub.files[base] = base, "git.branch_template: reel/{id}\n"
		folder := t.TempDir()
		w.must(w.l.Engine.SetTrust(w.ctx, "", folder, true))
		w.pub.origin = false
		for path, ends := range map[string][2]string{
			folder: {"above Commit, and it is Merge until you choose another. At Commit a run goes up to its commit, and nothing leaves this Mac.", "to the level Commit once it is added."},
			root:   {"above Commit. At Commit a run goes up to its commit, and nothing leaves this Mac.", "to the level Commit."},
		} {
			got, err := w.l.ConnectionLimits(w.ctx, path, "", false)
			w.must(err)
			if len(got) != 1 || !strings.HasSuffix(got[0].Why, ends[0]) || !strings.HasSuffix(got[0].Way, ends[1]) {
				t.Errorf("%s: %+v", path, got)
			}
		}
		w.pub.origin = true
		w.c.signing = forge.Signing{Base: "main", Into: true, On: []string{attach.AttachBranch}}
		got, err := w.l.ConnectionLimits(w.ctx, root, "", false)
		w.must(err)
		if len(got) == 0 || got[0].What != "Merging" || strings.Contains(got[0].Why, "connection") {
			t.Errorf("signed: %+v", got)
		}
	})
}

// What the forge does not allow is said as it is, and what it did not say is not known: never that all is well. An origin
// that is no forge is told from a forge that says nothing.
func TestWhatTheForgeDoesNotAllowIsSaidOrNotKnown(t *testing.T) {
	runs := forge.ChecksRun{Seen: true, Looked: 1}
	for name, c := range map[string]struct {
		change func(*connecting)
		says   []string
	}{
		"nothing stands in the way": {},
		"no origin":                 {change: func(w *connecting) { w.pub.origin = false }, says: []string{"Sending the work: The folder has no remote named origin. No run starts while the project's level is above Commit. At Commit"}},
		"no forge": {change: func(w *connecting) {
			w.c.unreachable = fmt.Errorf("ship: %w: point origin elsewhere", forge.ErrNoRepository)
		},
			says: []string{"Sending the work: Reel sends nothing to this origin: origin is no repository of the forge: point origin elsewhere. No run starts while the project's level is above Commit"}},
		"no account": {change: func(w *connecting) { w.c.unreachable = errors.New("ship: several accounts are known") },
			says: []string{"Sending the work?: Whether the server takes it is not known: several accounts are known."}},
		"signed everywhere": {change: func(w *connecting) {
			w.c.signing = forge.Signing{Base: "main", Into: true, On: []string{"reel/task", attach.AttachBranch}}
		}, says: []string{"Sending this connection: GitHub takes only signed commits on reel/attach", "Sending the work: GitHub takes only signed commits on the branches of runs"}},
		"signed on the branches of runs": {change: func(w *connecting) { w.c.signing = forge.Signing{Base: "main", On: []string{"reel/task"}} },
			says: []string{"Sending the work: GitHub takes only signed commits on the branches of runs"}},
		"signed on every other branch": {change: func(w *connecting) {
			w.c.signing = forge.Signing{Base: "main", Into: true, On: []string{attach.AttachBranch}}
		}, says: []string{"Sending this connection: GitHub takes only signed commits on reel/attach", "Merging: Commits into main have to be signed"}},
		"signed into the default branch": {change: func(w *connecting) { w.c.signing = forge.Signing{Base: "trunk", Into: true} },
			says: []string{"Merging: Commits into trunk have to be signed, and Reel signs none, that of this connection included."}},
		"connected and signed": {change: func(w *connecting) {
			w.c.branch.State, w.c.signing = attach.Connected, forge.Signing{Base: "trunk", Into: true, On: []string{attach.AttachBranch}}
		}, says: []string{"Merging: Commits into trunk have to be signed, and Reel signs none. GitHub may refuse"}},
		// What is merged on origin is read there: the folder's own tip may name the branches otherwise.
		"connected on origin and signed": {change: func(w *connecting) {
			w.c.branch.State, w.c.branch.Origin, w.pub.files[connection] = attach.Pull, connection, "git.branch_template: run/{id}\n"
			w.c.signing = forge.Signing{Base: "main", On: []string{"run/task", attach.AttachBranch}}
		}, says: []string{"Sending the work: GitHub takes only signed commits on the branches of runs"}},
		// The names of the branches are not known, and the rest is asked all the same.
		"a team's file that cannot be read": {change: func(w *connecting) {
			w.pub.files[base], w.c.signing = "git.branch_template: reel\n", forge.Signing{Base: "trunk", Into: true}
		}, says: []string{"Merging: Commits into trunk have to be signed", "Signed commits?: Whether each branch Reel works with takes its commits is not known: "}},
		"no default branch of its own": {change: func(w *connecting) {
			w.c.branch.Tip, w.c.signing = "", forge.Signing{Base: "trunk", Into: true}
		}, says: []string{"Merging: Commits into trunk have to be signed", "Signed commits?: Whether each branch Reel works with takes its commits is not known: the folder has no default branch of its own"}},
		"no answer about the server in time": {change: func(w *connecting) { w.c.silent, w.c.unreachable = true, forge.ErrNoRepository },
			says: []string{"Sending the work?: Whether the server takes it is not known: GitHub did not answer in time."}},
		"signed, as far as it was told": {change: func(w *connecting) {
			w.c.signing, w.c.signErr = forge.Signing{Base: "trunk", Into: true}, errors.New("github: it failed")
		}, says: []string{"Merging: Commits into trunk have to be signed", "Signed commits?: Whether each branch Reel works with takes its commits is not known: github: it failed."}},
		"signatures not told": {change: func(w *connecting) { w.c.signErr = errors.New("ship: github: ada may not read the rules.") },
			says: []string{"Signed commits?: Whether each branch Reel works with takes its commits is not known: github: ada may not read the rules."}},
		"no check ran": {change: func(w *connecting) { w.outbox.checksRun = forge.ChecksRun{Looked: 3} },
			says: []string{"Merging by itself: No check ran on the newest pull requests, of which Reel looked at 3."}},
		"no pull request yet": {change: func(w *connecting) { w.outbox.checksRun = forge.ChecksRun{} },
			says: []string{"Merging by itself?: Whether checks run on a pull request is not known: it found no recent pull request"}},
		"a silent forge": {change: func(w *connecting) { w.c.silent = true },
			says: []string{"Signed commits?: Whether each branch Reel works with takes its commits is not known: GitHub did not answer in time.", "Merging by itself?: Whether checks run on a pull request is not known: GitHub did not answer in time."}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newConnecting(t)
				w.outbox.checksRun, w.outbox.ciHangs = runs, name == "a silent forge"
				w.c.branch.Tip, w.pub.files[base] = base, "git.branch_template: reel/{id}\n"
				if c.change != nil {
					c.change(w)
				}
				began := time.Now()
				got, err := w.l.ConnectionLimits(w.ctx, root, "", true)
				w.must(err)
				if took := time.Since(began); took > 20*time.Second {
					t.Errorf("it took %s", took)
				}
				if len(got) != len(c.says) {
					t.Fatalf("%+v", got)
				}
				if name == "no forge" && !strings.HasPrefix(got[0].Way, "Point origin at a repository on GitHub or on a GitLab you are signed in to, or set") {
					t.Errorf("the way out: %s", got[0].Way)
				}
				for i, l := range got {
					if text := l.What + map[bool]string{true: "?"}[l.Unknown] + ": " + l.Why; !strings.HasPrefix(text, c.says[i]) || strings.Contains(text, "..") || l.Unknown != (l.Way == "") {
						t.Errorf("%s (%s)", text, l.Way)
					}
				}
			})
		})
	}
}
